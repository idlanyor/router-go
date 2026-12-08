package bootstrap

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"irengrouter/gateway/database"
)

func TestClaudePlatformOAuthForHTTPClients(t *testing.T) {
	var platformCalls, fallbackCalls atomic.Int32
	platform := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := platformCalls.Add(1)
		var input struct {
			Model  string `json:"model"`
			Stream bool   `json:"stream"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil || input.Model != "claude-sonnet-5" ||
			r.URL.Path != "/v1/messages" || r.URL.Query().Has("beta") ||
			r.UserAgent() != "Ordinary HTTP test client" || r.Header.Get("X-Api-Key") != "" ||
			r.Header.Get("Anthropic-Version") != "2023-06-01" || r.Header.Get("Anthropic-Beta") != "test-beta" ||
			r.Header.Get("X-App") != "" || r.Header.Get("X-Claude-Code-Session-Id") != "" {
			t.Error("platform upstream did not receive the expected HTTP request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		expected := "Bearer first-platform-token"
		if call > 1 {
			expected = "Bearer rotated-platform-token"
		}
		if r.Header.Get("Authorization") != expected {
			t.Error("platform upstream did not receive the current OAuth access token")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if call == 3 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			fmt.Fprint(w, `{"type":"error","error":{"type":"rate_limit_error","message":"Try later"}}`)
			return
		}
		if !input.Stream {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"id":"msg_platform","content":[{"type":"text","text":"OK"}],"stop_reason":"end_turn","usage":{"input_tokens":2,"output_tokens":1}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, event := range []string{
			`{"type":"message_start","message":{"id":"msg_platform","usage":{"input_tokens":2}}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"OK"}}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}`,
			`{"type":"message_stop"}`,
		} {
			fmt.Fprintf(w, "data: %s\n\n", event)
			w.(http.Flusher).Flush()
		}
	}))
	t.Cleanup(platform.Close)
	fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fallbackCalls.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(fallback.Close)
	file := filepath.Join(t.TempDir(), "platform-token")
	if err := os.WriteFile(file, []byte("first-platform-token\n"), 0600); err != nil {
		t.Fatal(err)
	}
	app := testApp(t, map[string]string{
		"IR_CLAUDE_PLATFORM_ACCESS_TOKEN_FILE": file, "IR_CLAUDE_PLATFORM_BASE_URL": platform.URL + "/v1",
		"IR_CLAUDE_BASE_URL": fallback.URL + "/v1", "IR_CLAUDE_API_KEY": "test-fallback-key",
		"IR_CLAUDE_OAUTH_BASE_URL": fallback.URL + "/v1", "IR_CLAUDE_OAUTH_TOKEN_URL": fallback.URL + "/token",
		"IR_CLAUDE_OAUTH_CLIENT_ID": "test-legacy-client-id",
	})
	ctx := app.Context(t.Context())
	if err := database.SaveOAuthAccount(ctx, database.OAuthAccountInput{
		ID: "legacy-claude", Provider: "claude", ExpiresAt: time.Now().Add(time.Hour),
		OAuthCredentials: database.OAuthCredentials{AccessToken: "test-legacy-access", RefreshToken: "test-legacy-refresh"},
	}); err != nil {
		t.Fatal(err)
	}
	name := "ordinary client"
	key, err := database.CreateKey(ctx, database.KeyInput{Name: &name})
	if err != nil {
		t.Fatal(err)
	}
	serve := func(path string, stream bool) *httptest.ResponseRecorder {
		payload := fmt.Sprintf(`{"model":"cc/claude-sonnet-5","max_tokens":16,"stream":%t,"messages":[{"role":"user","content":"hello"}]}`, stream)
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(payload))
		r.Header.Set("Authorization", "Bearer "+key.Key)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("User-Agent", "Ordinary HTTP test client")
		r.Header.Set("Anthropic-Beta", "test-beta")
		got := httptest.NewRecorder()
		app.ServeHTTP(got, r)
		return got
	}
	if got := serve("/v1/messages", false); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), `"text":"OK"`) {
		t.Fatalf("Messages request returned %d %s", got.Code, got.Body)
	}
	next := file + ".new"
	if err := os.WriteFile(next, []byte("rotated-platform-token"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(next, file); err != nil {
		t.Fatal(err)
	}
	if got := serve("/v1/chat/completions", true); got.Code != http.StatusOK || !got.Flushed ||
		!strings.Contains(got.Body.String(), `"content":"OK"`) || !strings.Contains(got.Body.String(), "data: [DONE]") {
		t.Fatalf("streaming Chat Completions returned %d %s", got.Code, got.Body)
	}
	if got := serve("/v1/chat/completions", false); got.Code != http.StatusTooManyRequests || fallbackCalls.Load() != 0 {
		t.Fatalf("throttled Platform grant returned %d after %d fallback calls", got.Code, fallbackCalls.Load())
	}
	if err := os.WriteFile(file, []byte("one\ntwo"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := serve("/v1/chat/completions", false); got.Code != http.StatusServiceUnavailable ||
		!strings.Contains(got.Body.String(), "upstream_credentials_unavailable") || platformCalls.Load() != 3 || fallbackCalls.Load() != 0 {
		t.Fatalf("invalid token file returned %d %s", got.Code, got.Body)
	}
}
