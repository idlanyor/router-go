package bootstrap

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"irengrouter/gateway/database"
)

func TestQuotaPage(t *testing.T) {
	var reads atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		switch r.URL.Path {
		case "/wham/usage":
			reads.Add(1)
			fmt.Fprint(w, `{"plan_type":"team","rate_limit":{"limit_reached":true,"primary_window":{"used_percent":100,"reset_at":1796717936},"secondary_window":{"used_percent":40}},"code_review_rate_limit":{"primary_window":{"used_percent":5}}}`)
		case "/wham/rate-limit-reset-credits":
			fmt.Fprint(w, `{"available_count":1,"credits":[{"status":"available","expires_at":"2026-12-30T00:00:00Z"}]}`)
		case "/api/oauth/usage":
			fmt.Fprint(w, `{"five_hour":{"utilization":25,"resets_at":"2026-12-08T15:00:00Z"},"seven_day":{"utilization":60},"seven_day_sonnet":{"utilization":10}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(upstream.Close)
	app := testApp(t, map[string]string{
		"IR_DASHBOARD_PASSWORD":   "dashboard-secret",
		"IR_CODEX_OAUTH_BASE_URL": upstream.URL + "/codex", "IR_CODEX_OAUTH_TOKEN_URL": upstream.URL + "/token",
		"IR_CODEX_OAUTH_CLIENT_ID": "dummy", "IR_CLAUDE_OAUTH_BASE_URL": upstream.URL + "/v1",
		"IR_CLAUDE_OAUTH_TOKEN_URL": upstream.URL + "/token", "IR_CLAUDE_OAUTH_CLIENT_ID": "dummy",
	})
	ctx := app.Context(t.Context())
	for priority, provider := range []string{"codex", "claude"} {
		if err := database.SaveOAuthAccount(ctx, database.OAuthAccountInput{
			ID: provider + "-id", Provider: provider, Priority: priority, ExpiresAt: time.Now().Add(time.Hour),
			OAuthCredentials: database.OAuthCredentials{AccessToken: "access", RefreshToken: "refresh"},
		}); err != nil {
			t.Fatal(err)
		}
	}
	var cookie *http.Cookie
	call := func(method, path, body string, status int) string {
		t.Helper()
		request := httptest.NewRequest(method, "http://router.test"+path, strings.NewReader(body))
		if body != "" {
			request.Header.Set("Content-Type", "application/json")
		}
		if cookie != nil {
			request.AddCookie(cookie)
		}
		recorder := httptest.NewRecorder()
		app.ServeHTTP(recorder, request)
		if recorder.Code != status {
			t.Fatalf("%s %s: %d %s", method, path, recorder.Code, recorder.Body)
		}
		if cookie == nil && len(recorder.Result().Cookies()) == 1 {
			cookie = recorder.Result().Cookies()[0]
		}
		return recorder.Body.String()
	}
	call(http.MethodGet, "/api/usage/codex-id", "", http.StatusUnauthorized)
	call(http.MethodPost, "/api/auth/login", `{"password":"dashboard-secret"}`, http.StatusOK)

	var page struct {
		Connections []database.Connection
		Options     []string `json:"providerOptions"`
		Pagination  struct{ Total, TotalPages int }
		Totals      struct{ EligibleConnections int }
	}
	list := call(http.MethodGet, "/api/providers/client?page=1&pageSize=1&accountStatus=all&sort=priority", "", http.StatusOK)
	if json.Unmarshal([]byte(list), &page) != nil || len(page.Connections) != 1 || page.Connections[0].ID != "codex-id" ||
		page.Pagination.Total != 2 || page.Pagination.TotalPages != 2 || page.Totals.EligibleConnections != 2 || len(page.Options) != 2 {
		t.Fatalf("connections: %s", list)
	}
	if strings.Contains(list, "access") || strings.Contains(list, "refresh") {
		t.Fatalf("connections expose credentials: %s", list)
	}

	var quota struct {
		Plan         string
		LimitReached bool
		Quotas       map[string]struct {
			Used, Remaining float64
			ResetAt         *string
		}
	}
	codex := call(http.MethodGet, "/api/usage/codex-id", "", http.StatusOK)
	if json.Unmarshal([]byte(codex), &quota) != nil || quota.Plan != "team" || !quota.LimitReached || quota.Quotas["session"].Used != 100 ||
		quota.Quotas["session"].ResetAt == nil || quota.Quotas["weekly"].Remaining != 60 || quota.Quotas["review_session"].Used != 5 {
		t.Fatalf("codex quota: %s", codex)
	}
	call(http.MethodGet, "/api/usage/codex-id", "", http.StatusOK)
	call(http.MethodGet, "/api/usage/codex-id?force=1", "", http.StatusOK)
	if reads.Load() != 2 {
		t.Fatalf("expected a cached read and a forced one, got %d upstream reads", reads.Load())
	}
	claude := call(http.MethodGet, "/api/usage/claude-id", "", http.StatusOK)
	for _, want := range []string{`"session (5h)"`, `"weekly (7d)"`, `"weekly sonnet (7d)"`, `"weekly fable (7d)"`} {
		if !strings.Contains(claude, want) {
			t.Fatalf("claude quota misses %s: %s", want, claude)
		}
	}
	if got := call(http.MethodGet, "/api/usage/codex-id/codex-reset-credits", "", http.StatusOK); !strings.Contains(got, `"availableCount":1`) {
		t.Fatalf("reset credits: %s", got)
	}
	call(http.MethodGet, "/api/usage/missing", "", http.StatusNotFound)
	// Literal usage routes still win over the account route.
	call(http.MethodGet, "/api/usage/stats", "", http.StatusOK)

	call(http.MethodPatch, "/api/settings", `{"quotaVisibility":{"claude":{"hidden":["weekly"]}}}`, http.StatusOK)
	if got := call(http.MethodGet, "/api/settings", "", http.StatusOK); !strings.Contains(got, `"quotaVisibility":{"claude":{"hidden":["weekly"]}}`) {
		t.Fatalf("quota visibility: %s", got)
	}
	call(http.MethodPatch, "/api/settings", `{"quotaVisibility":"x"}`, http.StatusBadRequest)
}

func TestPublicQuota(t *testing.T) {
	var reads atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reads.Add(1)
		if r.URL.Path != "/wham/usage" {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		fmt.Fprint(w, `{"plan_type":"team","rate_limit":{"primary_window":{"used_percent":30,"reset_at":1796717936},"secondary_window":{"used_percent":40}}}`)
	}))
	t.Cleanup(upstream.Close)
	app := testApp(t, map[string]string{
		"IR_DASHBOARD_PASSWORD":   "dashboard-secret",
		"IR_CODEX_OAUTH_BASE_URL": upstream.URL + "/codex", "IR_CODEX_OAUTH_TOKEN_URL": upstream.URL + "/token",
		"IR_CODEX_OAUTH_CLIENT_ID": "dummy", "IR_CLAUDE_OAUTH_BASE_URL": upstream.URL + "/v1",
		"IR_CLAUDE_OAUTH_TOKEN_URL": upstream.URL + "/token", "IR_CLAUDE_OAUTH_CLIENT_ID": "dummy",
	})
	ctx := app.Context(t.Context())
	for priority, id := range []string{"codex-secret-id", "claude-secret-id", "codex-paused-id"} {
		provider, _, _ := strings.Cut(id, "-")
		if err := database.SaveOAuthAccount(ctx, database.OAuthAccountInput{
			ID: id, Provider: provider, Name: "owner@example.com", Priority: priority, ExpiresAt: time.Now().Add(time.Hour),
			OAuthCredentials: database.OAuthCredentials{AccessToken: "access", RefreshToken: "refresh"},
		}); err != nil {
			t.Fatal(err)
		}
	}
	paused := false
	if _, err := database.UpdateOAuthConnection(ctx, "codex-paused-id", database.OAuthAccountUpdate{IsActive: &paused}); err != nil {
		t.Fatal(err)
	}
	if err := database.UpdateSettings(ctx, map[string]json.RawMessage{
		"quotaVisibility": json.RawMessage(`{"codex":{"hidden":["Weekly"]}}`),
	}); err != nil {
		t.Fatal(err)
	}
	// The second visit, even a forced one, must not reach upstream, including for the failed account.
	for range 2 {
		recorder := httptest.NewRecorder()
		app.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "http://router.test/api/public/quota?force=1", nil))
		body := recorder.Body.String()
		var page struct {
			Accounts []struct {
				Provider, Label string
				CheckedAt       *string
				Limits          []struct {
					Name      string
					Remaining float64
				}
			}
		}
		if recorder.Code != http.StatusOK || json.Unmarshal([]byte(body), &page) != nil || len(page.Accounts) != 2 {
			t.Fatalf("public quota: %d %s", recorder.Code, body)
		}
		codex, claude := page.Accounts[0], page.Accounts[1]
		if codex.Label != "Codex 1" || codex.CheckedAt == nil || len(codex.Limits) != 1 || codex.Limits[0].Name != "5h" || codex.Limits[0].Remaining != 70 {
			t.Fatalf("codex: %s", body)
		}
		if claude.Label != "Claude 1" || claude.CheckedAt != nil || len(claude.Limits) != 0 {
			t.Fatalf("claude: %s", body)
		}
		for _, private := range []string{"example.com", "secret", "access", "team"} {
			if strings.Contains(body, private) {
				t.Fatalf("public quota exposes %q: %s", private, body)
			}
		}
	}
	if reads.Load() != 2 {
		t.Fatalf("expected one upstream read per account, got %d", reads.Load())
	}
}
