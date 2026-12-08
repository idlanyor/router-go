package bootstrap

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/db"

	"irengrouter/gateway/database"
)

func TestModelListFollowsRoutableProviders(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "Bearer upstream-key" {
			t.Error("unexpected model fetch", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"data":[{"id":"fetched"},{"id":"hidden"},{"id":"text-embed-1"}]}`)
	}))
	t.Cleanup(upstream.Close)
	app := testApp(t, map[string]string{})
	ctx := app.Context(t.Context())
	_, err := db.Unprepared(ctx, `
		INSERT INTO imported_provider_nodes (id, prefix, protocol) VALUES
			('live', 'live', 'chat/completions'), ('fixed', 'fixed', 'messages'), ('empty', 'empty', 'chat/completions');
		INSERT INTO imported_model_catalog VALUES ('disabledModels', 'live', '["hidden"]');
		INSERT INTO imported_model_catalog VALUES ('customModels', 'live|mine|llm', '{"providerAlias":"live","id":"mine","type":"llm"}');
		INSERT INTO gateway_combos (id, name, models, created_at, updated_at) VALUES ('c', 'my-combo', '[]', '', '');
	`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO imported_provider_accounts (id, provider_id, name, base_url, api_key, priority, enabled_models) VALUES
		('one', 'live', 'one', ?, 'upstream-key', 1, '[]'), ('two', 'fixed', 'two', ?, 'upstream-key', 1, '["chosen"]')`,
		upstream.URL+"/v1", upstream.URL+"/v1"); err != nil {
		t.Fatal(err)
	}
	list := func(models string) []string {
		t.Helper()
		name := "lister"
		key, err := database.CreateKey(ctx, database.KeyInput{Name: &name, Models: json.RawMessage(models)})
		if err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(http.MethodGet, "http://router.test/v1/models", strings.NewReader(""))
		request.Header.Set("Authorization", "Bearer "+key.Key)
		recorder := httptest.NewRecorder()
		app.ServeHTTP(recorder, request)
		var body struct{ Data []struct{ ID string } }
		if recorder.Code != http.StatusOK || json.Unmarshal(recorder.Body.Bytes(), &body) != nil {
			t.Fatalf("list: %d %s", recorder.Code, recorder.Body)
		}
		var ids []string
		for _, model := range body.Data {
			ids = append(ids, model.ID)
		}
		return ids
	}
	want := []string{"my-combo", "fixed/chosen", "live/fetched", "live/mine"}
	if got := list(`null`); !slices.Equal(got, want) {
		t.Fatalf("models %v, want %v", got, want)
	}
	if got := list(`["fixed/chosen"]`); !slices.Equal(got, []string{"fixed/chosen"}) {
		t.Fatalf("restricted key sees %v", got)
	}
}
