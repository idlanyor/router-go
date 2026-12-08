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

	"irengrouter/gateway/database"
)

func TestPlainClientsCanUseCodexResponses(t *testing.T) {
	var sent, identity string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sent, identity = string(body), r.Header.Get("User-Agent")+"|"+r.Header.Get("X-App")
		if r.URL.Path == "/claude/messages" {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{}`)
			return
		}
		// No Content-Type, as Responses Lite sometimes replies.
		w.Header()["Content-Type"] = nil
		fmt.Fprint(w, "event: response.output_item.done\ndata: {\"type\":\"response.output_item.done\",\"item\":{\"type\":\"message\",\"content\":[{\"type\":\"output_text\",\"text\":\"OK\"}]}}\n\n")
		fmt.Fprint(w, "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_1\",\"output\":[],\"usage\":{\"input_tokens\":3,\"output_tokens\":1}}}\n\n")
	}))
	t.Cleanup(upstream.Close)
	app := testApp(t, map[string]string{
		"IR_CODEX_OAUTH_BASE_URL": upstream.URL + "/codex", "IR_CODEX_OAUTH_TOKEN_URL": upstream.URL + "/token",
		"IR_CODEX_OAUTH_CLIENT_ID": "dummy", "IR_CLAUDE_OAUTH_BASE_URL": upstream.URL + "/claude",
		"IR_CLAUDE_OAUTH_TOKEN_URL": upstream.URL + "/token", "IR_CLAUDE_OAUTH_CLIENT_ID": "dummy",
	})
	ctx := app.Context(t.Context())
	for _, provider := range []string{"codex", "claude"} {
		if err := database.SaveOAuthAccount(ctx, database.OAuthAccountInput{
			ID: provider, Provider: provider, ExpiresAt: time.Now().Add(time.Hour),
			OAuthCredentials: database.OAuthCredentials{AccessToken: "access", RefreshToken: "refresh"},
		}); err != nil {
			t.Fatal(err)
		}
	}
	name := "client"
	key, err := database.CreateKey(ctx, database.KeyInput{Name: &name})
	if err != nil {
		t.Fatal(err)
	}
	call := func(path, body string) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(http.MethodPost, "http://router.test"+path, strings.NewReader(body))
		request.Header.Set("Authorization", "Bearer "+key.Key)
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("User-Agent", "my-client/1.0")
		request.Header.Set("X-App", "mine")
		recorder := httptest.NewRecorder()
		app.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", body, recorder.Code, recorder.Body)
		}
		return recorder
	}

	whole := call("/v1/responses", `{"model":"cx/gpt-5.6-terra-review","input":"hi","max_output_tokens":5,"temperature":1}`)
	var upstreamRequest struct {
		Model        string
		Input        []map[string]any
		Stream       bool
		Store        *bool
		Instructions string
	}
	if json.Unmarshal([]byte(sent), &upstreamRequest) != nil || upstreamRequest.Model != "gpt-5.6-terra" || len(upstreamRequest.Input) != 1 ||
		!upstreamRequest.Stream || upstreamRequest.Store == nil || *upstreamRequest.Store || upstreamRequest.Instructions == "" ||
		strings.Contains(sent, "max_output_tokens") || strings.Contains(sent, "temperature") {
		t.Fatalf("normalized request: %s", sent)
	}
	var result struct {
		ID     string
		Output []struct{ Type string }
	}
	if json.Unmarshal(whole.Body.Bytes(), &result) != nil || result.ID != "resp_1" || len(result.Output) != 1 {
		t.Fatalf("collected response: %s", whole.Body)
	}

	stream := call("/v1/responses", `{"model":"cx/gpt-6.2-sol","stream":true,"input":[{"type":"item_reference","id":"rs_1"},{"role":"system","id":"msg_1","content":"s"}]}`)
	if stream.Header().Get("Content-Type") != "text/event-stream" || !strings.Contains(stream.Body.String(), "response.completed") {
		t.Fatalf("stream: %s %s", stream.Header().Get("Content-Type"), stream.Body)
	}
	if !strings.Contains(sent, "additional_tools") || strings.Contains(sent, "item_reference") || strings.Contains(sent, "msg_1") || strings.Contains(sent, `"role":"system"`) {
		t.Fatalf("lite request: %s", sent)
	}

	// Codex passes on the client's own identity; Claude OAuth presents the Claude Code fingerprint.
	if identity != "my-client/1.0|mine" {
		t.Fatalf("codex client identity: %q", identity)
	}
	call("/v1/messages", `{"model":"cc/claude-model","messages":[{"role":"user","content":"hi"}],"max_tokens":5}`)
	if !strings.HasPrefix(identity, "claude-cli/") || !strings.HasSuffix(identity, "|cli") {
		t.Fatalf("claude oauth identity: %q", identity)
	}
}
