package bootstrap

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/db"

	"irengrouter/gateway/database"
)

func TestNativeOAuthRoutesAndRotatedTokens(t *testing.T) {
	var codexRefreshes, claudeRefreshes atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/codex/token", "/claude/token":
			var grant struct {
				ClientID     string `json:"client_id"`
				GrantType    string `json:"grant_type"`
				RefreshToken string `json:"refresh_token"`
			}
			var err error
			if r.URL.Path == "/codex/token" {
				err = r.ParseForm()
				grant.ClientID = r.PostForm.Get("client_id")
				grant.GrantType = r.PostForm.Get("grant_type")
				grant.RefreshToken = r.PostForm.Get("refresh_token")
				if r.PostForm.Get("scope") != "openid profile email offline_access" {
					t.Error("incorrect Codex refresh scope")
				}
			} else {
				err = json.NewDecoder(r.Body).Decode(&grant)
			}
			if err != nil || grant.GrantType != "refresh_token" {
				t.Error("invalid token exchange payload")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if r.URL.Path == "/codex/token" {
				codexRefreshes.Add(1)
				if grant.ClientID != "codex-client" || grant.RefreshToken != "original-codex-refresh-token" {
					t.Error("incorrect Codex grant")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				time.Sleep(100 * time.Millisecond)
				fmt.Fprint(w, `{"access_token":"new-codex-access-token","refresh_token":"rotated-codex-refresh-token","expires_in":3600}`)
			} else {
				claudeRefreshes.Add(1)
				if grant.ClientID != "claude-client" {
					t.Error("incorrect Claude client")
				}
				if grant.RefreshToken == "revoked-claude-refresh-token" {
					w.WriteHeader(http.StatusBadRequest)
					fmt.Fprint(w, `{"error":"invalid_grant"}`)
					return
				}
				fmt.Fprint(w, `{"access_token":"new-claude-access-token","expires_in":3600}`)
			}
		case "/codex/responses":
			if r.Header.Get("Authorization") != "Bearer new-codex-access-token" || r.Header.Get("ChatGPT-Account-ID") != "codex-account-id" {
				t.Error("Codex received incorrect native authorization")
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			body, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(body), `"model":"codex-demo"`) {
				t.Error("Codex received incorrect model")
			}
			fmt.Fprint(w, `{"object":"response"}`)
		case "/v1/messages":
			if r.Header.Get("Authorization") != "Bearer new-claude-access-token" ||
				r.Header.Get("X-API-Key") != "" || !strings.Contains(strings.Join(r.Header.Values("Anthropic-Beta"), ","), "oauth-2025-04-20") ||
				r.URL.Query().Get("beta") != "true" {
				t.Error("Claude received incorrect native authorization")
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			fmt.Fprint(w, `{"type":"message"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(provider.Close)
	app := testApp(t, map[string]string{
		"IR_CODEX_OAUTH_BASE_URL": provider.URL + "/codex", "IR_CODEX_OAUTH_TOKEN_URL": provider.URL + "/codex/token",
		"IR_CODEX_OAUTH_CLIENT_ID": "codex-client",
		"IR_CLAUDE_OAUTH_BASE_URL": provider.URL + "/v1", "IR_CLAUDE_OAUTH_TOKEN_URL": provider.URL + "/claude/token",
		"IR_CLAUDE_OAUTH_CLIENT_ID": "claude-client",
	})
	ctx := app.Context(t.Context())
	for _, input := range []database.OAuthAccountInput{
		{ID: "codex-local", Provider: "codex", ExpiresAt: time.Now().Add(-time.Hour), OAuthCredentials: database.OAuthCredentials{
			AccessToken: "old-codex-access-token", RefreshToken: "original-codex-refresh-token", AccountID: "codex-account-id",
		}},
		{ID: "claude-invalid", Provider: "claude", ExpiresAt: time.Now().Add(-time.Hour), OAuthCredentials: database.OAuthCredentials{
			AccessToken: "old-invalid-access-token", RefreshToken: "revoked-claude-refresh-token",
		}},
		{ID: "claude-local", Provider: "claude", Priority: 1, ExpiresAt: time.Now().Add(-time.Hour), OAuthCredentials: database.OAuthCredentials{
			AccessToken: "old-claude-access-token", RefreshToken: "original-claude-refresh-token",
		}},
	} {
		if err := database.SaveOAuthAccount(ctx, input); err != nil {
			t.Fatal(err)
		}
	}
	name := "OAuth test"
	key, err := database.CreateKey(ctx, database.KeyInput{Name: &name})
	if err != nil {
		t.Fatal(err)
	}
	call := func(path, model string) int {
		req := httptest.NewRequest(http.MethodPost, "http://router.test"+path, strings.NewReader(`{"model":"`+model+`"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+key.Key)
		recorder := httptest.NewRecorder()
		app.ServeHTTP(recorder, req)
		return recorder.Code
	}
	var wait sync.WaitGroup
	for range 8 {
		wait.Go(func() {
			if status := call("/v1/responses", "cx/codex-demo"); status != http.StatusOK {
				t.Errorf("Codex response status: %d", status)
			}
		})
	}
	wait.Wait()
	if n := codexRefreshes.Load(); n != 1 {
		t.Fatalf("concurrent Codex refreshes: %d", n)
	}
	state, err := database.LoadOAuthState(ctx, "codex-local")
	if err != nil || strings.Contains(state.Credentials, "rotated-codex-refresh-token") {
		t.Fatal("rotated credentials were not stored encrypted")
	}
	tokens, err := crypt.Decrypt[database.OAuthCredentials](ctx, state.Credentials)
	if err != nil || tokens.RefreshToken != "rotated-codex-refresh-token" {
		t.Fatal("rotated refresh token was not preserved")
	}
	for range 2 {
		if status := call("/v1/messages", "cc/claude-demo"); status != http.StatusOK {
			t.Fatalf("Claude response status: %d", status)
		}
	}
	invalid, err := database.LoadOAuthState(ctx, "claude-invalid")
	if err != nil || !invalid.NeedsLogin || claudeRefreshes.Load() != 2 {
		t.Fatal("invalid_grant did not disable the expired account and select the next account")
	}
}

func TestClaudeOAuthRetriesRejectedTokenOnlyWhenOwned(t *testing.T) {
	for _, ownsRefresh := range []bool{false, true} {
		t.Run(fmt.Sprintf("refresh_enabled=%t", ownsRefresh), func(t *testing.T) {
			var refreshes, messages atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/token":
					refreshes.Add(1)
					fmt.Fprint(w, `{"access_token":"renewed-access","refresh_token":"rotated-refresh","expires_in":3600}`)
				case "/v1/messages":
					attempt := messages.Add(1)
					betas := r.Header.Get("Anthropic-Beta")
					if !strings.HasPrefix(r.Header.Get("User-Agent"), "claude-cli/") ||
						r.Header.Get("X-App") != "cli" ||
						r.Header.Get("X-Claude-Code-Session-Id") == "" ||
						r.Header.Get("X-Stainless-Package-Version") == "" || r.Header.Get("Cookie") != "" ||
						!strings.Contains(betas, "claude-code-20250219") ||
						!strings.Contains(betas, "oauth-2025-04-20") ||
						!strings.Contains(betas, "context-management-2025-06-27") ||
						!strings.Contains(betas, "interleaved-thinking-2025-05-14") ||
						!strings.Contains(betas, "client-beta") {
						t.Error("upstream did not receive the expected Claude Code identity and beta headers")
					}
					if attempt == 1 && r.Header.Get("Authorization") == "Bearer rejected-access" {
						w.WriteHeader(http.StatusUnauthorized)
						fmt.Fprint(w, `{"type":"error","error":{"type":"authentication_error","message":"Token revoked"}}`)
						return
					}
					if attempt != 2 || r.Header.Get("Authorization") != "Bearer renewed-access" {
						t.Error("unexpected request after token rejection")
						w.WriteHeader(http.StatusUnauthorized)
						return
					}
					fmt.Fprint(w, `{"type":"message","id":"msg_retried"}`)
				default:
					http.NotFound(w, r)
				}
			}))
			t.Cleanup(upstream.Close)
			app := testApp(t, map[string]string{
				"IR_CLAUDE_OAUTH_BASE_URL": upstream.URL + "/v1", "IR_CLAUDE_OAUTH_TOKEN_URL": upstream.URL + "/token",
				"IR_CLAUDE_OAUTH_CLIENT_ID": "test-client",
			})
			ctx := app.Context(t.Context())
			if err := database.SaveOAuthAccount(ctx, database.OAuthAccountInput{
				ID: "claude-retry", Provider: "claude", ExpiresAt: time.Now().Add(time.Hour),
				OAuthCredentials: database.OAuthCredentials{AccessToken: "rejected-access", RefreshToken: "original-refresh"},
			}); err != nil {
				t.Fatal(err)
			}
			if !ownsRefresh {
				if _, err := db.Exec(ctx, `UPDATE native_oauth_accounts SET refresh_enabled = 0 WHERE id = ?`, "claude-retry"); err != nil {
					t.Fatal(err)
				}
			}
			name := "Claude client"
			key, err := database.CreateKey(ctx, database.KeyInput{Name: &name})
			if err != nil {
				t.Fatal(err)
			}
			r := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(`{
				"model":"cc/claude-demo","max_tokens":2048,"messages":[{"role":"user","content":"hello"}],
				"context_management":{"edits":[{"type":"clear_tool_uses_20250919"}]},"thinking":{"type":"enabled","budget_tokens":1024}}`))
			r.Header.Set("Authorization", "Bearer "+key.Key)
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("User-Agent", "Test Claude client")
			r.Header.Set("X-Claude-Code-Session-Id", "test-client-session")
			r.Header.Set("X-Stainless-Os", "Linux")
			r.Header.Set("Cookie", "client-cookie=local-only")
			r.Header.Add("Anthropic-Beta", "client-beta, oauth-2025-04-20")
			r.Header.Add("Anthropic-Beta", "context-management-2025-06-27")
			got := httptest.NewRecorder()
			app.ServeHTTP(got, r)
			if !ownsRefresh {
				if got.Code != http.StatusUnauthorized || refreshes.Load() != 0 || messages.Load() != 1 {
					t.Fatalf("expected original 401 without refresh, got %d %s", got.Code, got.Body)
				}
				return
			}
			if got.Code != http.StatusOK || refreshes.Load() != 1 || messages.Load() != 2 ||
				!strings.Contains(got.Body.String(), `"id":"msg_retried"`) {
				t.Fatalf("expected retry after one refresh, got %d %s", got.Code, got.Body)
			}
		})
	}
}
