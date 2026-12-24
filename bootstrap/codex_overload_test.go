package bootstrap

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"irengrouter/gateway/database"
)

func TestCodexFailuresUseNextAccount(t *testing.T) {
	var tokens []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := r.Header.Get("Authorization")
		tokens = append(tokens, token)
		if token == "Bearer unpaid" {
			w.WriteHeader(http.StatusPaymentRequired)
			fmt.Fprint(w, `{"error":{"code":"deactivated_workspace"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_1\"}}\n\n")
		if token == "Bearer first" {
			fmt.Fprint(w, "data: {\"type\":\"response.failed\",\"response\":{\"error\":{\"code\":\"server_is_overloaded\"}}}\n\n")
			return
		}
		fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"second answered\"}\n\n")
		fmt.Fprint(w, "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_1\",\"status\":\"completed\",\"output\":[]}}\n\n")
	}))
	t.Cleanup(upstream.Close)
	app := testApp(t, map[string]string{
		"IR_CODEX_OAUTH_BASE_URL": upstream.URL + "/codex", "IR_CODEX_OAUTH_TOKEN_URL": upstream.URL + "/token",
		"IR_CODEX_OAUTH_CLIENT_ID": "dummy",
	})
	ctx := app.Context(t.Context())
	for i, token := range []string{"unpaid", "first", "second"} {
		if err := database.SaveOAuthAccount(ctx, database.OAuthAccountInput{
			ID: token, Provider: "codex", Priority: i + 1, ExpiresAt: time.Now().Add(time.Hour),
			OAuthCredentials: database.OAuthCredentials{AccessToken: token, RefreshToken: "refresh"},
		}); err != nil {
			t.Fatal(err)
		}
	}
	name := "client"
	key, err := database.CreateKey(ctx, database.KeyInput{Name: &name})
	if err != nil {
		t.Fatal(err)
	}
	for path, input := range map[string]string{
		"/v1/responses":        `"input":"hi"`,
		"/v1/chat/completions": `"messages":[{"role":"user","content":"hi"}]`,
	} {
		tokens = nil
		request := httptest.NewRequest(http.MethodPost, "http://router.test"+path, strings.NewReader(`{"model":"cx/gpt-6.3-astra","stream":true,`+input+`}`))
		request.Header.Set("Authorization", "Bearer "+key.Key)
		request.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		app.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), "second answered") ||
			strings.Contains(recorder.Body.String(), "overloaded") || strings.Join(tokens, ",") != "Bearer unpaid,Bearer first,Bearer second" {
			t.Fatalf("%s: %d %s %v", path, recorder.Code, recorder.Body, tokens)
		}
	}
}
