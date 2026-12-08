package bootstrap

import (
	"bufio"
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

func TestCodexChatTranslation(t *testing.T) {
	var requests atomic.Int32
	release := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count := requests.Add(1)
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		var translated struct {
			Model         string
			Stream, Store bool
			Input         []struct {
				Type, Role, Name string
				CallID           string `json:"call_id"`
			}
			ToolChoice map[string]string `json:"tool_choice"`
			Reasoning  map[string]string
		}
		if err := json.Unmarshal(body, &translated); err != nil ||
			r.URL.Path != "/codex/responses" || r.Header.Get("Authorization") != "Bearer codex-chat-access" ||
			r.Header.Get("Accept") != "text/event-stream" || r.Header.Get("X-OpenAI-Internal-Codex-Responses-Lite") != "true" ||
			translated.Model != "gpt-6.2-sol" || translated.Reasoning["effort"] != "high" ||
			!translated.Stream || translated.Store || len(translated.Input) != 6 ||
			translated.Input[0].Type != "additional_tools" || translated.Input[2].Role != "developer" ||
			translated.Input[4].Type != "function_call" || translated.Input[4].CallID != "previous-call" ||
			translated.Input[5].Type != "function_call_output" || translated.Input[5].CallID != "previous-call" ||
			translated.ToolChoice["name"] != "inspect" {
			t.Error("Codex did not receive the expected Responses Lite request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		if count == 2 {
			w.Header()["Content-Type"] = nil
		}
		if count == 3 {
			fmt.Fprint(w, "data: {\"type\":\"response.failed\"}\n\n")
			return
		}
		fmt.Fprint(w, "data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_demo\",\"created_at\":1760000000}}\n\n")
		w.(http.Flusher).Flush()
		if count == 2 {
			// The downstream must receive the initial chunk before upstream finishes.
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		}
		for _, event := range []string{
			`{"type":"response.output_text.delta","delta":"Done"}`,
			`{"type":"response.output_item.added","output_index":1,"item":{"type":"function_call","call_id":"new-call","name":"inspect","arguments":""}}`,
			`{"type":"response.function_call_arguments.delta","output_index":1,"delta":"{\"path\":"}`,
			`{"type":"response.function_call_arguments.delta","output_index":1,"delta":"\"main.go\"}"}`,
			`{"type":"response.output_item.done","output_index":1,"item":{"type":"function_call","call_id":"new-call","name":"inspect","arguments":"{\"path\":\"main.go\"}"}}`,
			`{"type":"response.completed","response":{"id":"resp_demo","status":"completed","usage":{"input_tokens":9,"output_tokens":4,"input_tokens_details":{"cached_tokens":2}},"output":[{"type":"message","content":[{"type":"output_text","text":"Done"}]},{"type":"function_call","call_id":"new-call","name":"inspect","arguments":"{\"path\":\"main.go\"}"}]}}`,
		} {
			fmt.Fprintf(w, "data: %s\n\n", event)
		}
	}))
	t.Cleanup(upstream.Close)
	app := testApp(t, map[string]string{
		"IR_CODEX_OAUTH_BASE_URL":  upstream.URL + "/codex",
		"IR_CODEX_OAUTH_TOKEN_URL": upstream.URL + "/token",
		"IR_CODEX_OAUTH_CLIENT_ID": "codex-test",
	})
	ctx := app.Context(t.Context())
	if err := database.SaveOAuthAccount(ctx, database.OAuthAccountInput{
		ID: "codex-chat", Provider: "codex", ExpiresAt: time.Now().Add(time.Hour),
		OAuthCredentials: database.OAuthCredentials{AccessToken: "codex-chat-access", RefreshToken: "unused-refresh"},
	}); err != nil {
		t.Fatal(err)
	}
	name := "Chat test"
	key, err := database.CreateKey(ctx, database.KeyInput{Name: &name})
	if err != nil {
		t.Fatal(err)
	}
	front := httptest.NewServer(app)
	t.Cleanup(front.Close)
	client := &http.Client{Timeout: 3 * time.Second}
	send := func(stream bool, choices int) *http.Response {
		t.Helper()
		payload := fmt.Sprintf(`{
			"model":"cx/gpt-6.2-sol(high)",
			"stream":%t,"stream_options":{"include_usage":true},"n":%d,"max_tokens":16,
			"messages":[{"role":"system","content":"Inspect safely."},{"role":"user","content":"Continue."},
			{"role":"assistant","content":null,"tool_calls":[{"id":"previous-call","type":"function","function":{"name":"inspect","arguments":"{}"}}]},
			{"role":"tool","tool_call_id":"previous-call","content":"previous result"}],
			"tools":[{"type":"function","function":{"name":"inspect","parameters":{"type":"object"}}}],
			"tool_choice":{"type":"function","function":{"name":"inspect"}}
		}`, stream, choices)
		r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, front.URL+"/v1/chat/completions", strings.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Authorization", "Bearer "+key.Key)
		r.Header.Set("Content-Type", "application/json")
		res, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	buffered := send(false, 1)
	body, err := io.ReadAll(buffered.Body)
	buffered.Body.Close()
	var result struct {
		ID      string
		Object  string
		Choices []struct {
			Finish  string `json:"finish_reason"`
			Message struct {
				Content   string
				ToolCalls []struct {
					ID       string
					Function struct{ Arguments string }
				} `json:"tool_calls"`
			}
		}
		Usage struct {
			Total int `json:"total_tokens"`
		}
	}
	if err != nil || json.Unmarshal(body, &result) != nil || buffered.StatusCode != http.StatusOK ||
		result.Object != "chat.completion" || result.ID != "chatcmpl-demo" || result.Usage.Total != 13 ||
		len(result.Choices) != 1 || result.Choices[0].Finish != "tool_calls" || result.Choices[0].Message.Content != "Done" ||
		len(result.Choices[0].Message.ToolCalls) != 1 || result.Choices[0].Message.ToolCalls[0].ID != "new-call" ||
		result.Choices[0].Message.ToolCalls[0].Function.Arguments != `{"path":"main.go"}` {
		t.Fatalf("translated completion: %d %s", buffered.StatusCode, body)
	}
	stream := send(true, 1)
	reader := bufio.NewReader(stream.Body)
	first, err := reader.ReadString('\n')
	close(release)
	if err != nil || stream.StatusCode != http.StatusOK || !strings.Contains(first, `"role":"assistant"`) {
		stream.Body.Close()
		t.Fatalf("initial SSE chunk: %d %q %v", stream.StatusCode, first, err)
	}
	remaining, err := io.ReadAll(reader)
	stream.Body.Close()
	if err != nil || !strings.Contains(string(remaining), `"finish_reason":"tool_calls"`) ||
		!strings.Contains(string(remaining), `"total_tokens":13`) || !strings.HasSuffix(string(remaining), "data: [DONE]\n\n") {
		t.Fatalf("translated SSE: %s %v", remaining, err)
	}
	failed := send(false, 1)
	failed.Body.Close()
	if failed.StatusCode != http.StatusBadGateway {
		t.Fatalf("upstream failure status: %d", failed.StatusCode)
	}
	invalid := send(false, 2)
	invalid.Body.Close()
	if invalid.StatusCode != http.StatusBadRequest || requests.Load() != 3 {
		t.Fatalf("invalid choices status: %d, upstream requests: %d", invalid.StatusCode, requests.Load())
	}
}
