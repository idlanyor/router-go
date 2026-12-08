package bootstrap

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"irengrouter/gateway/database"
)

func TestClaudeChatTranslation(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/oauth/profile" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err == nil && strings.Contains(string(body), "rate-limit-case") {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Retry-After", "20")
			w.Header().Set("Request-Id", "req_test")
			w.Header().Set("X-Should-Retry", "true")
			w.Header().Set("Anthropic-Ratelimit-Requests-Remaining", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			fmt.Fprint(w, `{"type":"error","error":{"type":"rate_limit_error","message":"Try later","details":{"error_code":"ramp_limit_exceeded"}}}`)
			return
		}
		var translated struct {
			Stream    bool
			Model     string
			MaxTokens int `json:"max_tokens"`
			System    []map[string]string
			Messages  []struct {
				Role    string
				Content []map[string]any
			}
			ToolChoice map[string]any `json:"tool_choice"`
		}
		if err != nil || json.Unmarshal(body, &translated) != nil ||
			r.URL.Path != "/v1/messages" || r.URL.Query().Get("beta") != "true" ||
			r.Header.Get("Authorization") != "Bearer claude-chat-token" || r.Header.Get("X-API-Key") != "" ||
			r.Header.Get("X-App") != "cli" || !strings.HasPrefix(r.Header.Get("User-Agent"), "claude-cli/") ||
			!strings.Contains(r.Header.Get("Anthropic-Beta"), "claude-code-20250219") ||
			translated.Model != "claude-chat-demo" || translated.MaxTokens != 24 ||
			len(translated.System) != 3 ||
			!strings.HasPrefix(translated.System[0]["text"], "x-anthropic-billing-header:") ||
			translated.System[1]["text"] != "You are Claude Code, Anthropic's official CLI for Claude." ||
			translated.System[2]["text"] != "Follow the task." ||
			len(translated.Messages) != 3 || translated.Messages[1].Role != "assistant" ||
			len(translated.Messages[1].Content) != 1 || translated.Messages[1].Content[0]["type"] != "tool_use" ||
			len(translated.Messages[2].Content) != 2 || translated.Messages[2].Content[0]["tool_use_id"] != "previous" ||
			translated.ToolChoice["type"] != "tool" || translated.ToolChoice["name"] != "lookup" ||
			translated.ToolChoice["disable_parallel_tool_use"] != true {
			t.Error("Claude did not receive the expected Messages request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if !translated.Stream {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"id":"msg_test","type":"message","content":[{"type":"text","text":"OK"},{"type":"tool_use","id":"next","name":"lookup","input":{"query":"demo"}}],"stop_reason":"tool_use","usage":{"input_tokens":7,"cache_creation_input_tokens":1,"cache_read_input_tokens":2,"output_tokens":4}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, event := range []string{
			`{"type":"message_start","message":{"id":"msg_test","usage":{"input_tokens":7,"cache_creation_input_tokens":1,"cache_read_input_tokens":2}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"OK"}}`,
			`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"next","name":"lookup","input":{}}}`,
			`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"query\":"}}`,
			`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"\"demo\"}"}}`,
			`{"type":"content_block_stop","index":1}`,
			`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":4}}`,
			`{"type":"message_stop"}`,
		} {
			fmt.Fprintf(w, "data: %s\n\n", event)
			w.(http.Flusher).Flush()
		}
	}))
	t.Cleanup(upstream.Close)
	app := testApp(t, map[string]string{
		"IR_CLAUDE_OAUTH_BASE_URL":  upstream.URL + "/v1",
		"IR_CLAUDE_OAUTH_TOKEN_URL": upstream.URL + "/token",
		"IR_CLAUDE_OAUTH_CLIENT_ID": "claude-test",
	})
	ctx := app.Context(t.Context())
	if err := database.SaveOAuthAccount(ctx, database.OAuthAccountInput{
		ID: "claude-chat", Provider: "claude", ExpiresAt: time.Now().Add(time.Hour),
		OAuthCredentials: database.OAuthCredentials{AccessToken: "claude-chat-token", RefreshToken: "unused-refresh"},
	}); err != nil {
		t.Fatal(err)
	}
	name, scope := "OpenAI clients", "openai"
	key, err := database.CreateKey(ctx, database.KeyInput{Name: &name, EndpointScope: &scope, Models: json.RawMessage(`["cc/claude-chat-demo"]`)})
	if err != nil {
		t.Fatal(err)
	}
	for _, stream := range []bool{false, true} {
		payload := fmt.Sprintf(`{
			"model":"cc/claude-chat-demo","stream":%t,"stream_options":{"include_usage":true},"max_completion_tokens":24,
			"messages":[{"role":"system","content":"Follow the task."},{"role":"user","content":"Start."},
			{"role":"assistant","content":null,"tool_calls":[{"id":"previous","type":"function","function":{"name":"lookup","arguments":"{}"}}]},
			{"role":"tool","tool_call_id":"previous","content":"found"},{"role":"user","content":"Continue."}],
			"tools":[{"type":"function","function":{"name":"lookup","parameters":{"type":"object"}}}],
			"tool_choice":{"type":"function","function":{"name":"lookup"}},"parallel_tool_calls":false
		}`, stream)
		r := httptest.NewRequest(http.MethodPost, "http://router.test/v1/chat/completions", strings.NewReader(payload))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+key.Key)
		got := httptest.NewRecorder()
		app.ServeHTTP(got, r)
		body := got.Body.String()
		if got.Code != http.StatusOK || !strings.Contains(body, `"id":"chatcmpl-test"`) ||
			!strings.Contains(body, `"content":"OK"`) || !strings.Contains(body, `"finish_reason":"tool_calls"`) ||
			!strings.Contains(body, `"total_tokens":14`) || !strings.Contains(body, `"cached_tokens":2`) {
			t.Fatalf("response stream=%v: %d %s", stream, got.Code, body)
		}
		if stream {
			if !got.Flushed || !strings.HasSuffix(body, "data: [DONE]\n\n") ||
				!strings.Contains(body, `"arguments":"{\"query\":"`) || strings.Contains(body, `"arguments":"{}"`) {
				t.Fatalf("incorrect function call deltas: %s", body)
			}
		} else if !strings.Contains(body, `"arguments":"{\"query\":\"demo\"}"`) {
			t.Fatalf("incorrect function call: %s", body)
		}
	}
	rows, err := database.RecentUsage(ctx, 10)
	if err != nil || len(rows) != 2 || rows[0].Endpoint != "/v1/chat/completions" || rows[0].Provider != "claude" ||
		rows[0].PromptTokens != 10 || rows[0].CompletionTokens != 4 || rows[0].CachedTokens != 2 {
		t.Fatalf("incorrect Claude Chat Completions usage: %+v %v", rows, err)
	}
	throttled := httptest.NewRequest(http.MethodPost, "http://router.test/v1/chat/completions",
		strings.NewReader(`{"model":"cc/claude-chat-demo","messages":[{"role":"user","content":"rate-limit-case"}]}`))
	throttled.Header.Set("Content-Type", "application/json")
	throttled.Header.Set("Authorization", "Bearer "+key.Key)
	got := httptest.NewRecorder()
	app.ServeHTTP(got, throttled)
	if got.Code != http.StatusTooManyRequests || got.Header().Get("Retry-After") != "20" ||
		got.Header().Get("Request-Id") != "req_test" || got.Header().Get("X-Should-Retry") != "true" ||
		got.Header().Get("Anthropic-Ratelimit-Requests-Remaining") != "0" ||
		!strings.Contains(got.Body.String(), `"type":"rate_limit_error"`) ||
		!strings.Contains(got.Body.String(), `"code":"ramp_limit_exceeded"`) {
		t.Fatalf("translated rate limit: %d %s", got.Code, got.Body)
	}
}

func TestClaudeAPIKeyRouting(t *testing.T) {
	var oauthAttempts atomic.Int32
	oauth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/oauth/profile" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.URL.Path != "/v1/messages" || r.Header.Get("Authorization") != "Bearer test-access-token" {
			t.Error("OAuth upstream did not receive the expected request")
		}
		oauthAttempts.Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	t.Cleanup(oauth.Close)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" || r.URL.Query().Has("beta") ||
			r.Header.Get("X-API-Key") != "test-platform-key" || r.Header.Get("Authorization") != "" ||
			r.Header.Get("Anthropic-Beta") != "" || r.Header.Get("Anthropic-Version") != "2023-06-01" {
			t.Error("API-key upstream did not receive the expected request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var body struct {
			Model  string
			Stream bool
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Model != "claude-sonnet-5" || !body.Stream {
			t.Error("API-key upstream did not receive a streaming Messages request for the selected model")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, event := range []string{
			`{"type":"message_start","message":{"id":"msg_api","usage":{"input_tokens":3}}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"OK"}}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}`,
			`{"type":"message_stop"}`,
		} {
			fmt.Fprintf(w, "data: %s\n\n", event)
			w.(http.Flusher).Flush()
		}
	}))
	t.Cleanup(api.Close)
	for _, mode := range []string{"api-key-only", "oauth-fallback"} {
		t.Run(mode, func(t *testing.T) {
			vars := map[string]string{"IR_CLAUDE_BASE_URL": api.URL + "/v1", "IR_CLAUDE_API_KEY": "test-platform-key"}
			if mode == "oauth-fallback" {
				vars["IR_CLAUDE_OAUTH_BASE_URL"] = oauth.URL + "/v1"
				vars["IR_CLAUDE_OAUTH_TOKEN_URL"] = oauth.URL + "/token"
				vars["IR_CLAUDE_OAUTH_CLIENT_ID"] = "test-client"
			}
			app := testApp(t, vars)
			ctx := app.Context(t.Context())
			if mode == "oauth-fallback" {
				if err := database.SaveOAuthAccount(ctx, database.OAuthAccountInput{
					ID: "claude-test-account", Provider: "claude", ExpiresAt: time.Now().Add(time.Hour),
					OAuthCredentials: database.OAuthCredentials{AccessToken: "test-access-token", RefreshToken: "test-refresh-token"},
				}); err != nil {
					t.Fatal(err)
				}
			}
			name := "test client"
			key, err := database.CreateKey(ctx, database.KeyInput{Name: &name, Models: json.RawMessage(`["cc/claude-sonnet-5"]`)})
			if err != nil {
				t.Fatal(err)
			}
			serve := func(method, path, body string) *httptest.ResponseRecorder {
				r := httptest.NewRequest(method, path, strings.NewReader(body))
				r.Header.Set("Authorization", "Bearer "+key.Key)
				r.Header.Set("Content-Type", "application/json")
				got := httptest.NewRecorder()
				app.ServeHTTP(got, r)
				return got
			}
			if models := serve(http.MethodGet, "/v1/models", ""); models.Code != http.StatusOK ||
				!strings.Contains(models.Body.String(), `"id":"cc/claude-sonnet-5"`) {
				t.Fatalf("Claude API-key model missing: %d %s", models.Code, models.Body)
			}
			before := oauthAttempts.Load()
			for _, tc := range []struct{ path, delta, terminal string }{
				{"/v1/messages", `"text":"OK"`, `"type":"message_stop"`},
				{"/v1/chat/completions", `"content":"OK"`, "data: [DONE]"},
			} {
				got := serve(http.MethodPost, tc.path, `{"model":"cc/claude-sonnet-5","stream":true,"max_tokens":16,"messages":[{"role":"user","content":"hello"}]}`)
				if got.Code != http.StatusOK || !got.Flushed || !strings.Contains(got.Body.String(), tc.delta) ||
					!strings.Contains(got.Body.String(), tc.terminal) {
					t.Fatalf("%s returned %d %s", tc.path, got.Code, got.Body)
				}
			}
			if mode == "oauth-fallback" && oauthAttempts.Load()-before != 2 {
				t.Fatal("the gateway must try OAuth first for both endpoints")
			}
			rows, err := database.RecentUsage(ctx, 3)
			if err != nil || len(rows) != 2 {
				t.Fatalf("expected a usage entry per request, got %d: %v", len(rows), err)
			}
			for _, row := range rows {
				if row.Provider != "claude" || row.PromptTokens != 3 || row.CompletionTokens != 1 {
					t.Fatalf("unexpected usage: %+v", row)
				}
			}
		})
	}
}
