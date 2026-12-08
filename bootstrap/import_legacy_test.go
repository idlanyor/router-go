package bootstrap

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"irengrouter/gateway/database"
)

func TestLegacyImportIsRepeatableAndRevokesRemovedKeys(t *testing.T) {
	app := testApp(t, map[string]string{})
	ctx := app.Context(t.Context())
	var attempted atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempted.Add(1)
		body, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/v1/chat/completions" || !strings.Contains(string(body), `"model":"native-demo"`) {
			t.Error("provider request used incorrect path or model")
		}
		switch r.Header.Get("Authorization") {
		case "Bearer first-account":
			w.WriteHeader(http.StatusTooManyRequests)
		case "Bearer second-account":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"choices":[],"usage":{"prompt_tokens":3,"completion_tokens":1}}`)
		default:
			t.Error("an excluded account received traffic")
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	t.Cleanup(upstream.Close)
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
		INSERT INTO apiKeys VALUES ('old-key-id', 'old-key-value', 'Existing', 1, '2025-03-01T00:00:00.000Z', '["demo"]', 'anthropic');
		INSERT INTO providerConnections(id, name) VALUES ('a1', 'Existing account');
		INSERT INTO providerNodes VALUES ('provider-id', 'openai-compatible', 'My provider', '{"prefix":"custom","apiType":"chat"}');
		INSERT INTO kv VALUES ('modelAliases','workhorse','"custom/native-demo"');
		INSERT INTO kv VALUES ('customModels','provider-id|extra|llm','{"providerAlias":"provider-id","id":"extra","type":"llm"}');
		INSERT INTO kv VALUES ('disabledModels','provider-id','["hidden"]');
		INSERT INTO combos VALUES('combo-id', 'a-combo', NULL, '["cc/claude"]', '2026-01-01T00:00:00.000Z', '2026-01-01T00:00:00.000Z');
		INSERT INTO usageHistory VALUES (100, '2025-03-01T00:00:00.000Z', 'claude', 'demo', 'a1', 'old-key-value', '/v1/messages',
			0, 0, 0.25, 'success', '{"input_tokens":10,"output_tokens":3,"cache_read_input_tokens":2}');
	`)
	if err != nil {
		t.Fatal(err)
	}
	for _, account := range []struct {
		id, token, auth, models string
		priority                int
		proxy                   bool
	}{
		{"skip-model", "skip-model", "apikey", "other-model", 1, false},
		{"mislabeled", "key-only", "oauth", "other-model", 1, false},
		{"oauth-account", "skip-oauth", "oauth", "native-demo", 2, false},
		{"proxied-account", "skip-proxy", "apikey", "native-demo", 3, true},
		{"first", "first-account", "apikey", "native-demo", 4, false},
		{"second", "second-account", "apikey", "native-demo", 5, false},
	} {
		fields := map[string]any{
			"apiKey": account.token, "providerSpecificData": map[string]any{
				"baseUrl": upstream.URL + "/v1", "enabledModels": []string{account.models}, "connectionProxyEnabled": account.proxy,
			},
		}
		if account.id == "oauth-account" {
			fields["refreshToken"] = "dummy-refresh-token"
		}
		data, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := source.ExecContext(ctx, `INSERT INTO providerConnections
			VALUES (?, ?, NULL, 'provider-id', ?, 1, ?, ?)`,
			account.id, account.id, account.auth, account.priority, string(data)); err != nil {
			t.Fatal(err)
		}
	}
	hash, err := bcrypt.GenerateFromPassword([]byte("legacy-dashboard-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	settings, err := json.Marshal(map[string]any{
		"password": string(hash), "comboStrategy": "round-robin", "comboStickyRoundRobinLimit": "2",
		"comboStrategies": map[string]any{"a-combo": map[string]string{"fallbackStrategy": "fallback"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := source.ExecContext(ctx, "INSERT INTO settings VALUES (1, ?)", string(settings)); err != nil {
		t.Fatal(err)
	}
	name := "native key"
	native, err := database.CreateKey(ctx, database.KeyInput{Name: &name})
	if err != nil {
		t.Fatal(err)
	}
	nativeCombo, err := database.CreateCombo(ctx, database.ComboInput{Name: json.RawMessage(`"native-combo"`)})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.UpdateComboSettings(ctx, map[string]json.RawMessage{
		"comboStrategies": json.RawMessage(`{"native-combo":{"fallbackStrategy":"fallback"},"removed":{"fallbackStrategy":"fusion"}}`),
	}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		counts, err := database.ImportLegacy(ctx, path)
		if err != nil || counts.Keys != 1 || counts.Usage != 1 || counts.ProviderAccounts != 4 || counts.Combos != 1 {
			t.Fatalf("import: %+v %v", counts, err)
		}
	}
	combo, err := database.ComboByName(ctx, "a-combo")
	if err != nil || combo == nil || combo.Strategy != "fallback" || combo.StickyLimit != 2 {
		t.Fatalf("combo import did not preserve per-combo override and sticky limit: %v", err)
	}
	combos, err := database.ListCombos(ctx)
	stored, settingsErr := database.ReadComboSettings(ctx)
	if err != nil || settingsErr != nil || len(combos) != 2 || stored.Strategies["removed"] != nil ||
		string(stored.Strategies[nativeCombo.Name]) != `{"fallbackStrategy":"fallback"}` {
		t.Fatalf("re-import: combos %+v, settings %+v, %v %v", combos, stored, err, settingsErr)
	}
	imported, err := database.KeyByToken(ctx, "old-key-value")
	if err != nil || !imported.IsActive || imported.EndpointScope != "anthropic" || imported.AllowsModel("other") {
		t.Fatalf("imported key restrictions: %v", err)
	}
	login := httptest.NewRequest(http.MethodPost, "http://irengrouter.test/api/auth/login",
		strings.NewReader(`{"password":"legacy-dashboard-password"}`))
	login.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	app.ServeHTTP(response, login)
	if response.Code != http.StatusOK || len(response.Result().Cookies()) != 1 {
		t.Fatalf("imported dashboard login: %d %s", response.Code, response.Body)
	}
	for path, want := range map[string]string{
		"/api/providers":                          `"enabledModels":["native-demo"]`,
		"/api/provider-nodes":                     `{"id":"provider-id","type":"openai-compatible","name":"My provider","prefix":"custom","apiType":"chat","baseUrl":""}`,
		"/api/models/alias":                       `{"aliases":{"workhorse":"custom/native-demo"}}`,
		"/api/models/custom":                      `"id":"extra"`,
		"/api/models/disabled":                    `{"disabled":{"provider-id":["hidden"]}}`,
		"/api/models/disabled?providerAlias=none": `{"ids":[]}`,
	} {
		request := httptest.NewRequest(http.MethodGet, "http://irengrouter.test"+path, nil)
		anonymous := httptest.NewRecorder()
		app.ServeHTTP(anonymous, request.Clone(ctx))
		request.AddCookie(response.Result().Cookies()[0])
		signedIn := httptest.NewRecorder()
		app.ServeHTTP(signedIn, request)
		body := signedIn.Body.String()
		if anonymous.Code != http.StatusUnauthorized || signedIn.Code != http.StatusOK || !strings.Contains(body, want) {
			t.Fatalf("%s: %d/%d %s", path, anonymous.Code, signedIn.Code, body)
		}
		for _, secret := range []string{"first-account", "second-account", upstream.URL} {
			if strings.Contains(body, secret) {
				t.Fatalf("%s exposes provider credentials or URLs", path)
			}
		}
	}
	groups, err := database.UsageGroups(ctx, "")
	if err != nil || len(groups) != 1 || groups[0].Requests != 1 || groups[0].PromptTokens != 10 ||
		groups[0].Cost != 0.25 || groups[0].AccountName != "Existing account" {
		t.Fatalf("imported history: %+v %v", groups, err)
	}
	for _, probe := range []struct {
		path, model string
		status      int
	}{
		{"/v1/chat/completions", "workhorse", http.StatusOK},
		{"/v1/chat/completions", "custom/unlisted", http.StatusServiceUnavailable},
		{"/v1/chat/completions", "a-combo", http.StatusServiceUnavailable},
		// Translated to Chat, so a request without input is rejected before reaching the provider.
		{"/v1/responses", "workhorse", http.StatusBadRequest},
	} {
		request := httptest.NewRequest(http.MethodPost, "http://localhost"+probe.path, strings.NewReader(`{"model":"`+probe.model+`"}`))
		request.Header.Set("Authorization", "Bearer "+native.Key)
		request.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		app.ServeHTTP(recorder, request)
		if recorder.Code != probe.status {
			t.Fatalf("model %s status: %d %s", probe.model, recorder.Code, recorder.Body)
		}
	}
	if attempted.Load() != 2 {
		t.Fatalf("upstream request count: %d", attempted.Load())
	}
	groups, err = database.UsageGroups(ctx, "")
	if err != nil || len(groups) != 3 || groups[1].AccountID != "second" || groups[1].PromptTokens != 3 {
		t.Fatalf("provider usage should identify the successful fallback account: %+v %v", groups, err)
	}
	if _, err := source.ExecContext(ctx, "DELETE FROM apiKeys"); err != nil {
		t.Fatal(err)
	}
	if _, err := database.ImportLegacy(ctx, path); err != nil {
		t.Fatal(err)
	}
	revoked, err := database.KeyByToken(ctx, "old-key-value")
	if err != nil || revoked.IsActive {
		t.Fatalf("removed key was not revoked: %v", err)
	}
	preserved, err := database.KeyByToken(ctx, native.Key)
	if err != nil || !preserved.IsActive {
		t.Fatalf("native key was changed by import: %v", err)
	}
}
