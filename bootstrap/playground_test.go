package bootstrap

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"

	"irengrouter/gateway/database"
)

func TestPlayground(t *testing.T) {
	release := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			fmt.Fprint(w, `{"data":[{"id":"chatty"}]}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: first\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(upstream.Close)
	app := testApp(t, map[string]string{"IR_DASHBOARD_PASSWORD": "dashboard-secret"})
	ctx := app.Context(t.Context())
	if _, err := db.Unprepared(ctx, `INSERT INTO imported_provider_nodes (id, prefix, protocol) VALUES ('n', 'custom', 'chat/completions')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO imported_provider_accounts (id, provider_id, name, base_url, api_key, priority, enabled_models) VALUES ('a', 'n', 'a', ?, 'upstream-key', 1, '[]')`, upstream.URL+"/v1"); err != nil {
		t.Fatal(err)
	}
	front := httptest.NewServer(app)
	t.Cleanup(front.Close)
	client := &http.Client{Timeout: 5 * time.Second}
	send := func(method, path, body, origin string, cookie *http.Cookie) *http.Response {
		t.Helper()
		request, err := http.NewRequestWithContext(t.Context(), method, front.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Content-Type", "application/json")
		if origin != "" {
			request.Header.Set("Origin", origin)
		}
		if cookie != nil {
			request.AddCookie(cookie)
		}
		response, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { response.Body.Close() })
		return response
	}
	chat := `{"model":"custom/chatty","stream":true,"messages":[{"role":"user","content":"hi"}]}`
	if got := send(http.MethodPost, "/api/dashboard/chat/completions", chat, "", nil); got.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous chat: %d", got.StatusCode)
	}
	login := send(http.MethodPost, "/api/auth/login", `{"password":"dashboard-secret"}`, "", nil)
	if len(login.Cookies()) != 1 {
		t.Fatal("login failed")
	}
	cookie := login.Cookies()[0]
	if got := send(http.MethodPost, "/api/dashboard/chat/completions", chat, "https://evil.example", cookie); got.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin chat: %d", got.StatusCode)
	}
	models := send(http.MethodGet, "/api/dashboard/models", "", "", cookie)
	if body, _ := io.ReadAll(models.Body); models.StatusCode != http.StatusOK || !strings.Contains(string(body), `"custom/chatty"`) {
		t.Fatalf("models: %d %s", models.StatusCode, body)
	}
	stream := send(http.MethodPost, "/api/dashboard/chat/completions", chat, "", cookie)
	// The upstream has not finished yet, so receiving this line proves the reply streams.
	line, err := bufio.NewReader(stream.Body).ReadString('\n')
	close(release)
	if err != nil || stream.StatusCode != http.StatusOK || line != "data: first\n" {
		t.Fatalf("stream: %d %q %v", stream.StatusCode, line, err)
	}
	_, _ = io.ReadAll(stream.Body)
	groups, err := database.UsageGroups(ctx, "")
	if err != nil || len(groups) != 1 || groups[0].APIKeyName != "Playground" {
		t.Fatalf("usage: %+v %v", groups, err)
	}
}
