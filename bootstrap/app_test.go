package bootstrap

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"

	"irengrouter/gateway/database"
)

func TestDashboardKeyAndGateway(t *testing.T) {
	received := make(chan string, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer upstream-secret" ||
			r.Header.Get("Cookie") != "" || r.Header.Get("X-API-Key") != "" {
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		body, _ := io.ReadAll(r.Body)
		received <- string(body)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: first\n\n")
		w.(http.Flusher).Flush()
		timer := time.NewTimer(3 * time.Second)
		defer timer.Stop()
		select {
		case <-r.Context().Done():
		case <-timer.C:
			fmt.Fprint(w, "data: [DONE]\n\n")
		}
	}))
	t.Cleanup(upstream.Close)
	dist := t.TempDir()
	if err := os.WriteFile(filepath.Join(dist, "index.html"), []byte("<!doctype html><title>IrengRouter</title>"), 0600); err != nil {
		t.Fatal(err)
	}
	app := testApp(t, map[string]string{
		"IR_WEB_DIST":           dist,
		"IR_OPENAI_BASE_URL":    upstream.URL + "/v1",
		"IR_OPENAI_API_KEY":     "upstream-secret",
		"IR_OPENAI_MODELS":      "allowed,denied",
		"IR_DASHBOARD_PASSWORD": "dashboard-secret",
	})
	serve := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(method, "http://irengrouter.test"+path, strings.NewReader(body))
		if body != "" {
			request.Header.Set("Content-Type", "application/json")
		}
		if cookie != nil {
			request.AddCookie(cookie)
		}
		recorder := httptest.NewRecorder()
		app.ServeHTTP(recorder, request)
		return recorder
	}
	if got := serve(http.MethodGet, "/api/keys", "", nil); got.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous keys: %d %s", got.Code, got.Body)
	}
	if got := serve(http.MethodGet, "/dashboard/endpoint", "", nil); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), "<title>IrengRouter</title>") {
		t.Fatalf("dashboard: %d %s", got.Code, got.Body)
	}
	if got := serve(http.MethodGet, "/api/unknown", "", nil); got.Code != http.StatusNotFound || !strings.Contains(got.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("unknown API route: %d %s", got.Code, got.Body)
	}
	if got := serve(http.MethodPost, "/v1/messages/count_tokens", `{"messages":[{"content":[{"type":"text","text":"😀😀a"}]}]}`, nil); got.Code != http.StatusOK || got.Body.String() != `{"input_tokens":2}` {
		t.Fatalf("token estimate: %d %s", got.Code, got.Body)
	}
	login := serve(http.MethodPost, "/api/auth/login", `{"password":"dashboard-secret"}`, nil)
	if login.Code != http.StatusOK || len(login.Result().Cookies()) != 1 {
		t.Fatalf("login: %d %s", login.Code, login.Body)
	}
	cookie := login.Result().Cookies()[0]
	if !cookie.HttpOnly || cookie.Name == "auth_token" {
		t.Fatalf("unexpected dashboard cookie: %s", cookie.Name)
	}
	created := serve(http.MethodPost, "/api/keys", `{"name":"Limited","models":["allowed[1m]"],"endpointScope":"openai"}`, cookie)
	var key database.Key
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &key) != nil || key.Key == "" {
		t.Fatalf("key creation: %d %s", created.Code, created.Body)
	}
	list := serve(http.MethodGet, "/api/keys", "", cookie)
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), key.ID) {
		t.Fatalf("key list: %d %s", list.Code, list.Body)
	}
	front := httptest.NewServer(app)
	t.Cleanup(front.Close)
	client := &http.Client{Timeout: 2 * time.Second}
	gateway := func(method, path, body string) *http.Response {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, front.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+key.Key)
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(cookie)
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { res.Body.Close() })
		return res
	}
	models := gateway(http.MethodGet, "/v1/models", "")
	data, _ := io.ReadAll(models.Body)
	if models.StatusCode != http.StatusOK || !strings.Contains(string(data), `"allowed"`) || strings.Contains(string(data), `"denied"`) {
		t.Fatalf("model list: %d %s", models.StatusCode, data)
	}
	if denied := gateway(http.MethodPost, "/v1/chat/completions", `{"model":"denied"}`); denied.StatusCode != http.StatusForbidden {
		t.Fatalf("denied model status: %d", denied.StatusCode)
	}
	if ambiguous := gateway(http.MethodPost, "/v1/chat/completions", `{"model":"denied","model":"allowed"}`); ambiguous.StatusCode != http.StatusBadRequest {
		t.Fatalf("duplicate model status: %d", ambiguous.StatusCode)
	}
	stream := gateway(http.MethodPost, "/v1/chat/completions", `{"model":"allowed[1m]","stream":true}`)
	line, err := bufio.NewReader(stream.Body).ReadString('\n')
	if err != nil || stream.StatusCode != http.StatusOK || line != "data: first\n" {
		t.Fatalf("stream: %d %q %v", stream.StatusCode, line, err)
	}
	_ = stream.Body.Close()
	if body := <-received; !strings.Contains(body, `"model":"allowed"`) {
		t.Fatalf("unexpected upstream body: %s", body)
	}
	paused := serve(http.MethodPut, "/api/keys/"+key.ID, `{"isActive":false}`, cookie)
	if paused.Code != http.StatusOK || !strings.Contains(paused.Body.String(), `"isActive":false`) {
		t.Fatalf("pause key: %d %s", paused.Code, paused.Body)
	}
	if inactive := gateway(http.MethodGet, "/v1/models", ""); inactive.StatusCode != http.StatusUnauthorized {
		t.Fatalf("inactive key status: %d", inactive.StatusCode)
	}
	if deleted := serve(http.MethodDelete, "/api/keys/"+key.ID, "", cookie); deleted.Code != http.StatusOK {
		t.Fatalf("delete key: %d %s", deleted.Code, deleted.Body)
	}
}

func testApp(t *testing.T, vars map[string]string) *laravel.App {
	t.Helper()
	vars["APP_KEY"] = "base64:" + base64.StdEncoding.EncodeToString(make([]byte, 32))
	vars["APP_ENV"] = "testing"
	vars["IR_DATABASE_URL"] = "sqlite::memory:"
	options, err := Options(config.NewEnv(vars))
	if err != nil {
		t.Fatal(err)
	}
	app, err := laravel.New(options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close() })
	ctx := app.Context(t.Context())
	if _, err := (db.Migrator{DB: db.From(ctx), Migrations: options.Migrations}).Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	return app
}
