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

func TestFormatBridges(t *testing.T) {
	var sent string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sent = r.URL.RequestURI() + " " + string(body)
		var request struct {
			Model  string
			Stream bool
		}
		_ = json.Unmarshal(body, &request)
		if r.URL.Path == "/codex/responses" {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, `data: {"type":"response.output_text.delta","delta":"from codex"}`+"\n\n")
			fmt.Fprint(w, `data: {"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":7,"output_tokens":2}}}`+"\n\n")
			return
		}
		switch {
		case request.Model == "limited":
			w.WriteHeader(http.StatusTooManyRequests)
			fmt.Fprint(w, `{"error":{"message":"slow down"}}`)
		case request.Model == "cut" && request.Stream:
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"partial"}}]}`+"\n\n")
		case request.Stream:
			w.Header().Set("Content-Type", "text/event-stream")
			for _, chunk := range []string{
				`{"choices":[{"delta":{"content":"hello"}}]}`,
				`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","function":{"name":"read","arguments":"{\"path\":"}}]}}]}`,
				`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"a\"}"}}]},"finish_reason":"tool_calls"}]}`,
				`{"choices":[],"usage":{"prompt_tokens":11,"completion_tokens":5,"prompt_tokens_details":{"cached_tokens":4}}}`,
				`[DONE]`,
			} {
				fmt.Fprintf(w, "data: %s\n\n", chunk)
			}
		default:
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"choices":[{"message":{"content":"done","tool_calls":[{"id":"call_2","function":{"name":"patch","arguments":"{\"input\":\"*** diff\"}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":9,"completion_tokens":3}}`)
		}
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
	call := func(path, body string, status int) string {
		t.Helper()
		request := httptest.NewRequest(http.MethodPost, "http://router.test"+path, strings.NewReader(body))
		request.Header.Set("Authorization", "Bearer "+key.Key)
		request.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		app.ServeHTTP(recorder, request)
		if recorder.Code != status {
			t.Fatalf("%s %s: %d %s", path, body, recorder.Code, recorder.Body)
		}
		return recorder.Body.String()
	}
	expect := func(label, got string, wants ...string) {
		t.Helper()
		at := 0
		for _, want := range wants {
			index := strings.Index(got[at:], want)
			if index < 0 {
				t.Fatalf("%s: missing %q (in order) from %s", label, want, got)
			}
			at += index + len(want)
		}
	}

	stream := call("/v1/messages?beta=true", `{"model":"custom/m","stream":true,"max_tokens":50,"system":[{"type":"text","text":"be brief"}],
		"tools":[{"name":"read","input_schema":{"type":"object"}},{"type":"web_search_20250305","name":"web_search"}],
		"messages":[{"role":"user","content":"hi"},
			{"role":"assistant","content":[{"type":"thinking","thinking":"x"},{"type":"tool_use","id":"t1","name":"read","input":{"path":"b"}}]},
			{"role":"user","content":[{"type":"text","text":"continue"},{"type":"tool_result","tool_use_id":"t1","content":"file body"}]}]}`, http.StatusOK)
	expect("messages request", sent, "/v1/chat/completions {", `"role":"system"`, `"tool_calls"`, `"role":"tool"`, `"continue"`, `"include_usage":true`)
	if strings.Contains(sent, "beta=true") || strings.Contains(sent, "web_search") || strings.Contains(sent, "thinking") {
		t.Fatalf("Anthropic-only fields reached the provider: %s", sent)
	}
	expect("messages stream", stream, "event: message_start", "event: content_block_start", `"text":"hello"`, "event: content_block_stop",
		`"type":"tool_use"`, `"partial_json":"{\"path\":\"a\"}"`, `"stop_reason":"tool_use"`, `"cache_read_input_tokens":4`, "event: message_stop")

	whole := call("/v1/responses", `{"model":"custom/m","instructions":"be brief","tools":[{"type":"custom","name":"patch"},{"type":"web_search"}],
		"input":[{"type":"message","role":"developer","content":[{"type":"input_text","text":"be kind"}]},
			{"role":"user","content":[{"type":"input_text","text":"hi"}]},
			{"type":"function_call","call_id":"c0","name":"read","arguments":"{}"},{"type":"function_call_output","call_id":"c0","output":"ok"}]}`, http.StatusOK)
	expect("responses request", sent, `"role":"system"`, `"content":"be kind","role":"system"`, `"tool_calls"`, `"role":"tool"`, `"name":"patch"`)
	var result struct {
		Status string
		Output []struct{ Type, Input, Name string }
		Usage  struct {
			Total int `json:"total_tokens"`
		}
	}
	if json.Unmarshal([]byte(whole), &result) != nil || result.Status != "completed" || len(result.Output) != 2 ||
		result.Output[1].Type != "custom_tool_call" || result.Output[1].Input != "*** diff" || result.Usage.Total != 12 {
		t.Fatalf("responses result: %s", whole)
	}

	events := call("/v1/responses", `{"model":"custom/m","stream":true,"input":"hi"}`, http.StatusOK)
	expect("responses stream", events, "response.created", "response.output_item.added", "response.output_text.delta",
		"response.output_text.done", "response.function_call_arguments.delta", "response.output_item.done", "response.completed")

	codex := call("/v1/messages", `{"model":"cx/gpt-5.6-sol","stream":true,"messages":[{"role":"user","content":"hi"}]}`, http.StatusOK)
	expect("codex request", sent, "/codex/responses {", `"input"`)
	expect("codex stream", codex, "event: message_start", `"text":"from codex"`, `"stop_reason":"end_turn"`, `"output_tokens":2`, "event: message_stop")
	expect("codex result", call("/v1/messages", `{"model":"cx/gpt-5.6-sol","messages":[{"role":"user","content":"hi"}]}`, http.StatusOK),
		`"text":"from codex"`)

	expect("upstream error", call("/v1/messages", `{"model":"custom/limited","messages":[{"role":"user","content":"hi"}]}`, http.StatusTooManyRequests),
		"slow down")
	cut := call("/v1/messages", `{"model":"custom/cut","stream":true,"messages":[{"role":"user","content":"hi"}]}`, http.StatusOK)
	expect("truncated stream", cut, `"text":"partial"`, "event: error")
	if strings.Contains(cut, "message_stop") {
		t.Fatal("truncated stream was reported as complete")
	}
	call("/v1/responses", `{"model":"custom/m","input":"hi","previous_response_id":"resp_1"}`, http.StatusBadRequest)

	groups, err := database.UsageGroups(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	var prompt int64
	for _, group := range groups {
		prompt += group.PromptTokens
	}
	// messages stream 11 + responses 9 + responses stream 11 + two Codex calls 14
	if prompt != 45 {
		t.Fatalf("recorded prompt tokens %d: %+v", prompt, groups)
	}
}
