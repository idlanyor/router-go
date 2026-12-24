package bootstrap

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"

	"irengrouter/gateway/database"
)

func TestGatewayUsage(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/embeddings":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"data":[],"usage":{"prompt_tokens":9,"prompt_tokens_details":{"cached_tokens":2}}}`)
		case "/v1/responses":
			w.Header().Set("Content-Type", "text/event-stream")
			for _, fragment := range []string{
				"event: response.completed\r\ndata: {\"type\":\"response.completed\",\r\n",
				"data: \"response\":{\"usage\":{\"input_tokens\":11,\"output_tokens\":3,\"input_tokens_details\":{\"cached_tokens\":4}}}}\r\n\r\n",
			} {
				fmt.Fprint(w, fragment)
				w.(http.Flusher).Flush()
			}
		case "/v1/chat/completions":
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"error\":{\"message\":\"upstream failure\"}}\n\n")
		default:
			t.Errorf("unexpected upstream path: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(upstream.Close)
	app := testApp(t, map[string]string{
		"IR_OPENAI_BASE_URL":    upstream.URL + "/v1",
		"IR_DASHBOARD_PASSWORD": "dashboard-secret",
		"IR_TRUSTED_PROXIES":    "127.0.0.1/32,::1/128",
	})
	request := func(method, path, body, peer string, headers map[string]string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "http://irengrouter.test"+path, strings.NewReader(body))
		r.RemoteAddr = peer
		r.Header.Set("Content-Type", "application/json")
		for name, value := range headers {
			r.Header.Set(name, value)
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w
	}
	const peer = "192.0.2.10:34567"
	login := request(http.MethodPost, "/api/auth/login", `{"password":"dashboard-secret"}`, peer, nil)
	cookies := login.Result().Cookies()
	if login.Code != http.StatusOK || len(cookies) != 1 {
		t.Fatalf("login: %d %s", login.Code, login.Body)
	}
	session := map[string]string{"Cookie": cookies[0].Name + "=" + cookies[0].Value}
	created := request(http.MethodPost, "/api/keys", `{"name":"Usage Key"}`, peer, session)
	var key database.Key
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &key) != nil || key.Key == "" {
		t.Fatalf("key: %d %s", created.Code, created.Body)
	}
	cases := []struct{ endpoint, remote, cf, forwarded, expected string }{
		{"/v1/embeddings", peer, "203.0.113.1", "203.0.113.2", `"prompt_tokens":9`},
		{"/v1/responses", "[::1]:34567", "203.0.113.3", "203.0.113.4", `"output_tokens":3`},
		{"/v1/chat/completions", "127.0.0.1:34567", "invalid", "198.51.100.5, 127.0.0.1", "upstream failure"},
	}
	for _, tc := range cases {
		got := request(http.MethodPost, tc.endpoint, `{"model":"demo","input":"private-prompt"}`, tc.remote, map[string]string{
			"Authorization": "Bearer " + key.Key, "CF-Connecting-IP": tc.cf, "X-Forwarded-For": tc.forwarded,
		})
		if got.Code != http.StatusOK || !strings.Contains(got.Body.String(), tc.expected) {
			t.Fatalf("%s: %d %s", tc.endpoint, got.Code, got.Body)
		}
	}
	path := "/api/usage/stats?period=today"
	if res := request(http.MethodGet, path, "", peer, nil); res.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated stats: %d %s", res.Code, res.Body)
	}
	stats := request(http.MethodGet, path, "", peer, session)
	var got struct {
		Requests int                   `json:"totalRequests"`
		Prompt   int                   `json:"totalPromptTokens"`
		Output   int                   `json:"totalCompletionTokens"`
		Cached   int                   `json:"totalCachedTokens"`
		Recent   []database.UsageEntry `json:"recentRequests"`
	}
	if stats.Code != http.StatusOK || json.Unmarshal(stats.Body.Bytes(), &got) != nil ||
		got.Requests != 3 || got.Prompt != 20 || got.Output != 3 || got.Cached != 6 || len(got.Recent) != 3 {
		t.Fatalf("stats: %d %s", stats.Code, stats.Body)
	}
	if got.Recent[0].ClientIP != "198.51.100.5" || got.Recent[0].Status != "failed" ||
		got.Recent[1].ClientIP != "203.0.113.3" || got.Recent[2].ClientIP != "192.0.2.10" {
		t.Fatalf("source IPs and status: %+v", got.Recent)
	}
	for _, forbidden := range []string{key.Key, "private-prompt", "203.0.113.1", "203.0.113.4", "upstream failure"} {
		if strings.Contains(stats.Body.String(), forbidden) {
			t.Fatalf("unexpected value in usage stats: %q", forbidden)
		}
	}
	chart := request(http.MethodGet, "/api/usage/chart?period=today", "", peer, session)
	var points []struct{ Tokens int }
	if chart.Code != http.StatusOK || json.Unmarshal(chart.Body.Bytes(), &points) != nil || len(points) != 24 {
		t.Fatalf("chart: %d %s", chart.Code, chart.Body)
	}
	total := 0
	for _, point := range points {
		total += point.Tokens
	}
	if total != 23 {
		t.Fatalf("chart tokens: %d", total)
	}
	logs := request(http.MethodGet, "/api/usage/request-logs?limit=1", "", peer, session)
	var lines []string
	if logs.Code != http.StatusOK || json.Unmarshal(logs.Body.Bytes(), &lines) != nil || len(lines) != 1 ||
		!strings.HasSuffix(lines[0], " | FAILED | Usage Key") {
		t.Fatalf("logs: %d %s", logs.Code, logs.Body)
	}
	details := request(http.MethodGet, "/api/usage/request-details?status=success&provider=openai-compatible&pageSize=1", "", peer, session)
	if details.Code != http.StatusOK || !strings.Contains(details.Body.String(), `"totalItems":2`) ||
		!strings.Contains(details.Body.String(), `"prompt_tokens":11`) {
		t.Fatalf("details: %d %s", details.Code, details.Body)
	}
	detail := request(http.MethodGet, fmt.Sprintf("/api/usage/request-details/%d", got.Recent[1].ID), "", peer, session)
	if detail.Code != http.StatusOK || !strings.Contains(detail.Body.String(), `"status":"success"`) ||
		!strings.Contains(detail.Body.String(), `"clientIp":"203.0.113.3"`) ||
		!strings.Contains(detail.Body.String(), `"apiKeyName":"Usage Key"`) {
		t.Fatalf("detail: %d %s", detail.Code, detail.Body)
	}
	providers := request(http.MethodGet, "/api/usage/providers", "", peer, session)
	if providers.Code != http.StatusOK || !strings.Contains(providers.Body.String(), `"name":"OpenAI-compatible"`) {
		t.Fatalf("usage providers: %d %s", providers.Code, providers.Body)
	}
	checkUsageStream(t, app, session["Cookie"])
}

func checkUsageStream(t *testing.T, app http.Handler, cookie string) {
	t.Helper()
	front := httptest.NewServer(app)
	defer front.Close()
	r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, front.URL+"/api/usage/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Cookie", cookie)
	client := &http.Client{Timeout: 3 * time.Second}
	response, err := client.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	reader := bufio.NewReader(response.Body)
	event, _ := reader.ReadString('\n')
	data, _ := reader.ReadString('\n')
	if response.StatusCode != http.StatusOK || event != "event: message\n" ||
		!strings.HasPrefix(data, "data: ") || !strings.Contains(data, "198.51.100.5") {
		t.Fatalf("usage stream: %d %q %q", response.StatusCode, event, data)
	}
}

func TestUsageMigrationPreservesAPIKeys(t *testing.T) {
	url := "sqlite://" + filepath.Join(t.TempDir(), "gateway.sqlite")
	options, err := Options(config.NewEnv(map[string]string{"IR_DATABASE_URL": url, "APP_ENV": "testing"}))
	if err != nil {
		t.Fatal(err)
	}
	app, err := laravel.New(options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close() })
	ctx := app.Context(t.Context())
	migrator := db.Migrator{DB: db.From(ctx), Migrations: options.Migrations[:1]}
	if count, err := migrator.Migrate(ctx); err != nil || count != 1 {
		t.Fatalf("initial migration count %d: %v", count, err)
	}
	name := "existing key"
	key, err := database.CreateKey(ctx, database.KeyInput{Name: &name})
	if err != nil {
		t.Fatal(err)
	}
	migrator.Migrations = options.Migrations
	if count, err := migrator.Migrate(ctx); err != nil || count != len(options.Migrations)-1 {
		t.Fatalf("usage migration count %d: %v", count, err)
	}
	preserved, err := database.KeyByToken(ctx, key.Key)
	if err != nil || preserved.ID != key.ID || !preserved.IsActive {
		t.Fatalf("existing key lost after upgrade: %v", err)
	}
	if rows, err := database.RecentUsage(ctx, 20); err != nil || len(rows) != 0 {
		t.Fatalf("new usage table: %d rows, %v", len(rows), err)
	}
}
