package bootstrap

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"go.laravel.com/db"

	"irengrouter/gateway/database"
)

func TestNativeComboRouting(t *testing.T) {
	var calls []string
	var mu sync.Mutex
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct{ Model string }
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		mu.Lock()
		calls = append(calls, payload.Model)
		mu.Unlock()
		switch payload.Model {
		case "unavailable":
			w.WriteHeader(http.StatusServiceUnavailable)
		case "invalid":
			w.WriteHeader(http.StatusBadRequest)
		default:
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(payload)
		}
	}))
	t.Cleanup(upstream.Close)
	app := testApp(t, map[string]string{})
	ctx := app.Context(t.Context())
	_, err := db.Unprepared(ctx, `
		INSERT INTO imported_provider_nodes (id, prefix, protocol) VALUES ('native', 'custom', 'chat/completions');
		INSERT INTO gateway_combos (id, name, models, created_at, updated_at) VALUES ('round', 'round', '["custom/alpha","custom/beta"]', '', '');
		INSERT INTO gateway_combos (id, name, models, created_at, updated_at) VALUES ('failover', 'failover', '["custom/unavailable","custom/beta"]', '', '');
		INSERT INTO gateway_combos (id, name, models, created_at, updated_at) VALUES ('bad-request', 'bad-request', '["custom/invalid","custom/beta"]', '', '');
		INSERT INTO gateway_combos (id, name, models, created_at, updated_at) VALUES ('mixed', 'mixed', '["custom/alpha","cc/claude"]', '', '');
		INSERT INTO gateway_combos (id, name, models, created_at, updated_at) VALUES ('panel', 'panel', '["custom/alpha","custom/beta"]', '', '');
		INSERT INTO gateway_settings VALUES ('comboStickyRoundRobinLimit', '2');
		INSERT INTO gateway_settings VALUES ('comboStrategies', '{"round":{"fallbackStrategy":"round-robin"},"panel":{"fallbackStrategy":"fusion"}}');
	`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(ctx, `INSERT INTO imported_provider_accounts (id, provider_id, name, base_url, api_key, priority, enabled_models) VALUES ('account', 'native', 'Native account', ?, 'upstream-key', 1, '[]')`, upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	name := "combo scopes"
	key, err := database.CreateKey(ctx, database.KeyInput{
		Name: &name, Models: json.RawMessage(`["round","failover","bad-request","mixed","panel"]`),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, probe := range []struct {
		model  string
		status int
	}{
		{"custom/alpha", http.StatusForbidden},
		{"round", http.StatusOK},
		{"round", http.StatusOK},
		{"round", http.StatusOK},
		{"round", http.StatusOK},
		{"failover", http.StatusOK},
		{"bad-request", http.StatusBadRequest},
		{"mixed", http.StatusServiceUnavailable},
		{"panel", http.StatusServiceUnavailable},
	} {
		request := httptest.NewRequest(http.MethodPost, "http://router.test/v1/chat/completions",
			strings.NewReader(`{"model":"`+probe.model+`"}`))
		request.Header.Set("Authorization", "Bearer "+key.Key)
		request.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		app.ServeHTTP(recorder, request)
		if recorder.Code != probe.status {
			t.Fatalf("%s: expected %d, got %d %s", probe.model, probe.status, recorder.Code, recorder.Body)
		}
	}
	embeddings := httptest.NewRequest(http.MethodPost, "http://router.test/v1/embeddings",
		strings.NewReader(`{"model":"custom/vector","input":"x"}`))
	open := "embeddings"
	unrestricted, err := database.CreateKey(ctx, database.KeyInput{Name: &open})
	if err != nil {
		t.Fatal(err)
	}
	embeddings.Header.Set("Authorization", "Bearer "+unrestricted.Key)
	embeddings.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	app.ServeHTTP(recorder, embeddings)
	if recorder.Code != http.StatusOK {
		t.Fatalf("embeddings on an OpenAI-compatible provider: %d %s", recorder.Code, recorder.Body)
	}
	mu.Lock()
	defer mu.Unlock()
	expected := []string{"alpha", "alpha", "beta", "beta", "unavailable", "beta", "invalid", "vector"}
	if !slices.Equal(calls, expected) {
		t.Fatalf("upstream model order %v, want %v", calls, expected)
	}
}
