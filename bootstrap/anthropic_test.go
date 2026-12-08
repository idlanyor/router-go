package bootstrap

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"irengrouter/gateway/database"
)

func TestAnthropicMessages(t *testing.T) {
	const stream = "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":7,\"cache_read_input_tokens\":3}}}\n\n" +
		"event: message_delta\ndata: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":5}}\n\n"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" || r.Header.Get("X-API-Key") != "provider-key" ||
			r.Header.Get("Authorization") != "" || r.Header.Get("Anthropic-Version") != "2023-06-01" ||
			r.Header.Get("Anthropic-Beta") != "context-1m" {
			t.Error("unexpected upstream request headers or path")
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil || !strings.Contains(string(body), `"model":"demo"`) {
			t.Error("gateway did not forward the normalized model")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, stream)
	}))
	t.Cleanup(upstream.Close)
	app := testApp(t, map[string]string{"IR_ANTHROPIC_BASE_URL": upstream.URL + "/v1", "IR_ANTHROPIC_API_KEY": "provider-key"})
	ctx := app.Context(t.Context())
	name := "messages"
	anthropicScope, openAIScope := "anthropic", "openai"
	anthropicKey, err := database.CreateKey(ctx, database.KeyInput{
		Name: &name, EndpointScope: &anthropicScope, Models: json.RawMessage(`["demo"]`),
	})
	if err != nil {
		t.Fatal(err)
	}
	openAIKey, err := database.CreateKey(ctx, database.KeyInput{Name: &name, EndpointScope: &openAIScope})
	if err != nil {
		t.Fatal(err)
	}
	send := func(path, token, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "http://irengrouter.test"+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-API-Key", token)
		r.Header.Set("Anthropic-Beta", "context-1m")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w
	}
	for _, tc := range []struct{ path, token, model string }{
		{"/v1/messages", openAIKey.Key, "demo"},
		{"/v1/messages", anthropicKey.Key, "outside-allowlist"},
		{"/v1/chat/completions", anthropicKey.Key, "demo"},
	} {
		got := send(tc.path, tc.token, `{"model":"`+tc.model+`"}`)
		if got.Code != http.StatusForbidden || !strings.Contains(got.Body.String(), `"type":"permission_error"`) {
			t.Fatalf("key scope: %d %s", got.Code, got.Body)
		}
	}
	got := send("/v1/messages", anthropicKey.Key, `{"model":"demo[1m]","stream":true,"messages":[]}`)
	if got.Code != http.StatusOK || got.Body.String() != stream || !got.Flushed {
		t.Fatalf("messages stream: %d %s", got.Code, got.Body)
	}
	rows, err := database.RecentUsage(ctx, 10)
	if err != nil || len(rows) != 1 || rows[0].Provider != "anthropic-compatible" ||
		rows[0].PromptTokens != 10 || rows[0].CachedTokens != 3 || rows[0].CompletionTokens != 5 {
		t.Fatalf("messages usage: %+v %v", rows, err)
	}
}
