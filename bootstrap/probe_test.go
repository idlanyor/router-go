package bootstrap

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"

	"irengrouter/gateway/database"
)

func TestProviderPageActions(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/v1/models" && r.Header.Get("Authorization") == "Bearer good":
			fmt.Fprint(w, `{"data":[]}`)
		case r.URL.Path == "/v1/models":
			w.WriteHeader(http.StatusUnauthorized)
		case r.URL.Path == "/wham/usage":
			fmt.Fprint(w, `{}`)
		case strings.Contains(string(body), "broken"):
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":{"message":"no such model"}}`)
		default:
			fmt.Fprint(w, `{"choices":[{"message":{"content":"hi"}}]}`)
		}
	}))
	t.Cleanup(upstream.Close)
	app := testApp(t, map[string]string{
		"IR_DASHBOARD_PASSWORD": "dashboard-secret", "IR_CODEX_OAUTH_BASE_URL": upstream.URL + "/codex",
		"IR_CODEX_OAUTH_TOKEN_URL": upstream.URL + "/token", "IR_CODEX_OAUTH_CLIENT_ID": "dummy",
	})
	ctx := app.Context(t.Context())
	if _, err := db.Unprepared(ctx, `INSERT INTO imported_provider_nodes (id, prefix, protocol) VALUES ('n', 'custom', 'chat/completions')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO imported_provider_accounts (id, provider_id, name, base_url, api_key, priority, enabled_models) VALUES
		('good-account', 'n', 'good', ?, 'good', 1, '[]'), ('bad-account', 'n', 'bad', ?, 'bad', 2, '[]')`,
		upstream.URL+"/v1", upstream.URL+"/v1"); err != nil {
		t.Fatal(err)
	}
	if err := database.SaveOAuthAccount(ctx, database.OAuthAccountInput{
		ID: "codex-account", Provider: "codex", ExpiresAt: time.Now().Add(time.Hour),
		OAuthCredentials: database.OAuthCredentials{AccessToken: "access", RefreshToken: "refresh"},
	}); err != nil {
		t.Fatal(err)
	}
	var cookie *http.Cookie
	call := func(method, path, body string, status int, wants ...string) {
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
			t.Fatalf("%s %s %s: %d %s", method, path, body, recorder.Code, recorder.Body)
		}
		for _, want := range wants {
			if !strings.Contains(recorder.Body.String(), want) {
				t.Fatalf("%s %s: missing %s in %s", method, path, want, recorder.Body)
			}
		}
		if cookie == nil && len(recorder.Result().Cookies()) == 1 {
			cookie = recorder.Result().Cookies()[0]
		}
	}
	call(http.MethodPost, "/api/models/test", `{"model":"custom/m"}`, http.StatusUnauthorized)
	// The public API still requires a key: the dashboard marker cannot be sent from outside.
	call(http.MethodPost, "/v1/chat/completions", `{"model":"custom/m"}`, http.StatusUnauthorized)
	call(http.MethodPost, "/api/auth/login", `{"password":"dashboard-secret"}`, http.StatusOK)
	call(http.MethodPost, "/v1/chat/completions", `{"model":"custom/m"}`, http.StatusUnauthorized)

	call(http.MethodPost, "/api/models/test", `{"model":"custom/m"}`, http.StatusOK, `"ok":true`)
	call(http.MethodPost, "/api/models/test", `{"model":"custom/broken"}`, http.StatusOK, `"ok":false`, "no such model")
	call(http.MethodPost, "/api/providers/good-account/test", "", http.StatusOK, `"valid":true`)
	call(http.MethodPost, "/api/providers/bad-account/test", "", http.StatusOK, `"valid":false`, "401")
	call(http.MethodPost, "/api/providers/codex-account/test", "", http.StatusOK, `"valid":true`)
	call(http.MethodPost, "/api/providers/missing/test", "", http.StatusNotFound)
	call(http.MethodPost, "/api/providers/test-batch", `{"mode":"all"}`, http.StatusOK, `"total":3`, `"passed":2`)

	call(http.MethodPut, "/api/models/alias", `{"alias":"short","model":"custom/m"}`, http.StatusOK)
	call(http.MethodGet, "/api/models/alias", "", http.StatusOK, `"short":"custom/m"`)
	call(http.MethodDelete, "/api/models/alias?alias=short", "", http.StatusOK)
	call(http.MethodPost, "/api/models/custom", `{"providerAlias":"custom","id":"x","name":"X","caps":{"vision":true}}`, http.StatusOK, `"added":true`)
	call(http.MethodPost, "/api/models/custom", `{"providerAlias":"custom","id":"x"}`, http.StatusOK, `"added":false`)
	call(http.MethodGet, "/api/models/custom", "", http.StatusOK, `"name":"X"`, `"vision":true`)
	call(http.MethodDelete, "/api/models/custom?providerAlias=custom&id=x", "", http.StatusOK)
	call(http.MethodGet, "/api/models/custom", "", http.StatusOK, `{"models":[]}`)
	call(http.MethodPost, "/api/models/disabled", `{"providerAlias":"custom","ids":["a","b","a"]}`, http.StatusOK)
	call(http.MethodDelete, "/api/models/disabled?providerAlias=custom&id=a", "", http.StatusOK)
	call(http.MethodGet, "/api/models/disabled?providerAlias=custom", "", http.StatusOK, `{"ids":["b"]}`)
}
