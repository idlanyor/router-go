package bootstrap

import (
	"encoding/json"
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

func TestResponsesCompact(t *testing.T) {
	var path, sent string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		path, sent = r.URL.Path, string(body)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/chat/completions" {
			fmt.Fprint(w, `{"choices":[{"message":{"content":"summary"},"finish_reason":"stop"}]}`)
			return
		}
		fmt.Fprint(w, `{"output":[{"type":"compaction","encrypted_content":"opaque"}],"usage":{"input_tokens":6,"output_tokens":2}}`)
	}))
	t.Cleanup(upstream.Close)
	app := testApp(t, map[string]string{
		"IR_CODEX_OAUTH_BASE_URL": upstream.URL + "/codex", "IR_CODEX_OAUTH_TOKEN_URL": upstream.URL + "/token",
		"IR_CODEX_OAUTH_CLIENT_ID": "dummy",
	})
	ctx := app.Context(t.Context())
	if _, err := db.Unprepared(ctx, `INSERT INTO imported_provider_nodes (id, prefix, protocol) VALUES ('n', 'custom', 'chat/completions')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO imported_provider_accounts (id, provider_id, name, base_url, api_key, priority, enabled_models) VALUES ('a', 'n', 'a', ?, 'upstream-key', 1, '[]')`, upstream.URL+"/v1"); err != nil {
		t.Fatal(err)
	}
	if err := database.SaveOAuthAccount(ctx, database.OAuthAccountInput{
		ID: "codex", Provider: "codex", ExpiresAt: time.Now().Add(time.Hour),
		OAuthCredentials: database.OAuthCredentials{AccessToken: "access", RefreshToken: "refresh"},
	}); err != nil {
		t.Fatal(err)
	}
	name := "client"
	key, err := database.CreateKey(ctx, database.KeyInput{Name: &name})
	if err != nil {
		t.Fatal(err)
	}
	call := func(model string) string {
		t.Helper()
		request := httptest.NewRequest(http.MethodPost, "http://router.test/v1/responses/compact",
			strings.NewReader(`{"model":"`+model+`","instructions":"keep","input":[{"role":"user","content":"hi"}]}`))
		request.Header.Set("Authorization", "Bearer "+key.Key)
		request.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		app.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", model, recorder.Code, recorder.Body)
		}
		return recorder.Body.String()
	}
	if got := call("cx/gpt-5.6-sol"); path != "/codex/responses/compact" || !strings.Contains(got, `"compaction"`) {
		t.Fatalf("codex compact: %s %s", path, got)
	}
	var request map[string]json.RawMessage
	if json.Unmarshal([]byte(sent), &request) != nil || request["stream"] != nil || request["store"] != nil || request["input"] == nil {
		t.Fatalf("codex compact request: %s", sent)
	}
	if got := call("custom/m"); path != "/v1/chat/completions" || !strings.Contains(got, `"summary"`) {
		t.Fatalf("chat provider compact: %s %s", path, got)
	}
	groups, err := database.UsageGroups(ctx, "")
	if err != nil || len(groups) != 2 || groups[0].Endpoint != "/v1/responses/compact" {
		t.Fatalf("usage: %+v %v", groups, err)
	}
}
