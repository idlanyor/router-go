package bootstrap

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.laravel.com/db"

	"irengrouter/gateway/database"
)

func TestProviderStatusFollowsUpstreamRejections(t *testing.T) {
	status := http.StatusOK
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(upstream.Close)
	app := testApp(t, map[string]string{})
	ctx := app.Context(t.Context())
	if _, err := db.Unprepared(ctx, `INSERT INTO imported_provider_nodes (id, prefix, protocol) VALUES ('n', 'custom', 'chat/completions')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO imported_provider_accounts (id, provider_id, name, base_url, api_key, priority, enabled_models) VALUES ('a', 'n', 'a', ?, 'upstream-key', 1, '[]')`, upstream.URL); err != nil {
		t.Fatal(err)
	}
	name := "client"
	key, err := database.CreateKey(ctx, database.KeyInput{Name: &name})
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		upstream, code int
		want           string
	}{
		{http.StatusOK, 0, "active"},
		{http.StatusUnauthorized, http.StatusUnauthorized, "error"},
		{http.StatusTooManyRequests, http.StatusUnauthorized, "error"},
		{http.StatusOK, 0, "active"},
		{http.StatusBadRequest, 0, "active"},
	} {
		status = step.upstream
		request := httptest.NewRequest(http.MethodPost, "http://router.test/v1/chat/completions", strings.NewReader(`{"model":"custom/m"}`))
		request.Header.Set("Authorization", "Bearer "+key.Key)
		request.Header.Set("Content-Type", "application/json")
		app.ServeHTTP(httptest.NewRecorder(), request)
		connections, err := database.ListConnections(ctx, nil)
		if err != nil || len(connections) != 1 || connections[0].TestStatus != step.want || connections[0].ErrorCode != step.code {
			t.Fatalf("after upstream %d: %+v %v", step.upstream, connections, err)
		}
	}
}
