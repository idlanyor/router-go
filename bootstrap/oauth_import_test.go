package bootstrap

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"irengrouter/gateway/database"
)

func TestImportedOAuthRefreshWaitsForTakeOver(t *testing.T) {
	var refreshes atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/token" {
			refreshes.Add(1)
			fmt.Fprint(w, `{"access_token":"rotated-access","refresh_token":"rotated-refresh","expires_in":3600}`)
			return
		}
		body, _ := io.ReadAll(r.Body)
		fmt.Fprintf(w, `{"auth":%q,"account":%q,"length":%d}`, r.Header.Get("Authorization"), r.Header.Get("ChatGPT-Account-ID"), len(body))
	}))
	t.Cleanup(upstream.Close)
	app := testApp(t, map[string]string{
		"IR_CODEX_OAUTH_BASE_URL": upstream.URL, "IR_CODEX_OAUTH_TOKEN_URL": upstream.URL + "/token",
		"IR_CODEX_OAUTH_CLIENT_ID": "dummy-client",
	})
	ctx := app.Context(t.Context())
	path := filepath.Join(t.TempDir(), "legacy.sqlite")
	source, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = source.Close() })
	_, err = source.ExecContext(ctx, `
		CREATE TABLE apiKeys(id TEXT, key TEXT, name TEXT, isActive INTEGER, createdAt TEXT, models TEXT, endpointScope TEXT);
		CREATE TABLE settings(id INTEGER, data TEXT);
		CREATE TABLE providerConnections(id TEXT, name TEXT, email TEXT, provider TEXT, authType TEXT, isActive INTEGER, priority INTEGER, data TEXT);
		CREATE TABLE providerNodes(id TEXT, type TEXT, name TEXT, data TEXT);
		CREATE TABLE kv(scope TEXT, key TEXT, value TEXT);
		CREATE TABLE combos(id TEXT, name TEXT, kind TEXT, models TEXT, createdAt TEXT, updatedAt TEXT);
		CREATE TABLE usageHistory(id INTEGER, timestamp TEXT, provider TEXT, model TEXT, connectionId TEXT,
			apiKey TEXT, endpoint TEXT, promptTokens INTEGER, completionTokens INTEGER, cost REAL, status TEXT, tokens TEXT);
	`)
	if err != nil {
		t.Fatal(err)
	}
	account := func(expires time.Time) {
		t.Helper()
		data := fmt.Sprintf(`{"accessToken":"snapshot-access","refreshToken":"snapshot-refresh","expiresAt":%q,"providerSpecificData":{"chatgptAccountId":"dummy-account"}}`,
			expires.UTC().Format(time.RFC3339))
		if _, err := source.ExecContext(ctx, `DELETE FROM providerConnections;
			INSERT INTO providerConnections VALUES ('codex-one', 'Codex', NULL, 'codex', 'oauth', 1, 1, ?)`, data); err != nil {
			t.Fatal(err)
		}
	}
	name := "client"
	key, err := database.CreateKey(ctx, database.KeyInput{Name: &name})
	if err != nil {
		t.Fatal(err)
	}
	call := func() (int, string) {
		t.Helper()
		request := httptest.NewRequest(http.MethodPost, "http://router.test/v1/responses", strings.NewReader(`{"model":"cx/model","input":"x"}`))
		request.Header.Set("Authorization", "Bearer "+key.Key)
		request.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		app.ServeHTTP(recorder, request)
		return recorder.Code, recorder.Body.String()
	}
	importSnapshot := func(want int) {
		t.Helper()
		counts, err := database.ImportLegacy(ctx, path)
		if err != nil || counts.OAuthAccounts != want {
			t.Fatalf("import: %+v %v", counts, err)
		}
	}

	account(time.Now().Add(time.Minute))
	importSnapshot(1)
	if err := database.DeleteOAuthConnection(ctx, "codex-one"); !errors.Is(err, database.ErrOAuthAccountUnavailable) {
		t.Fatalf("account managed by Bun should reject delete: %v", err)
	}
	if status, body := call(); status != http.StatusOK || !strings.Contains(body, "snapshot-access") || !strings.Contains(body, "dummy-account") {
		t.Fatalf("valid imported token: %d %s", status, body)
	}
	account(time.Now().Add(-time.Minute))
	importSnapshot(1)
	if status, _ := call(); status == http.StatusOK || refreshes.Load() != 0 {
		t.Fatalf("expired token before take-over: status %d, %d refreshes", status, refreshes.Load())
	}
	if count, err := database.TakeOverOAuthRefresh(ctx); err != nil || count != 1 {
		t.Fatalf("take over: %d %v", count, err)
	}
	if status, body := call(); status != http.StatusOK || !strings.Contains(body, "rotated-access") || refreshes.Load() != 1 {
		t.Fatalf("after take-over: %d %s", status, body)
	}
	importSnapshot(0)
	if status, body := call(); status != http.StatusOK || !strings.Contains(body, "rotated-access") {
		t.Fatalf("re-import replaced a gateway-owned token: %d %s", status, body)
	}
	if err := database.DeleteOAuthConnection(ctx, "codex-one"); err != nil {
		t.Fatal(err)
	}
	importSnapshot(0)
	if count, err := database.TakeOverOAuthRefresh(ctx); err != nil || count != 0 {
		t.Fatalf("take-over revived the removed account: %d %v", count, err)
	}
	if accounts, err := database.OAuthAccounts(ctx, "codex"); err != nil || len(accounts) != 0 {
		t.Fatal("snapshot revived the removed account")
	}
}
