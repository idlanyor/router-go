package bootstrap

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"irengrouter/gateway/database"
)

func TestCustomProviderManagement(t *testing.T) {
	var key string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		w.Header().Set("Content-Type", "application/json")
		switch {
		case !strings.HasPrefix(key, "good"):
			w.WriteHeader(http.StatusUnauthorized)
		case r.URL.Path == "/v1/models":
			fmt.Fprint(w, `{"data":[{"id":"alpha"},{"id":"beta"}]}`)
		default:
			fmt.Fprint(w, `{"choices":[{}]}`)
		}
	}))
	t.Cleanup(upstream.Close)
	app := testApp(t, map[string]string{"IR_DASHBOARD_PASSWORD": "dashboard-secret"})
	ctx := app.Context(t.Context())
	var cookie *http.Cookie
	var apiKey string
	call := func(method, path, body string, status int, wants ...string) string {
		t.Helper()
		request := httptest.NewRequest(method, "http://router.test"+path, strings.NewReader(body))
		if body != "" {
			request.Header.Set("Content-Type", "application/json")
		}
		if strings.HasPrefix(path, "/v1/") {
			request.Header.Set("Authorization", "Bearer "+apiKey)
		} else if cookie != nil {
			request.AddCookie(cookie)
		}
		recorder := httptest.NewRecorder()
		app.ServeHTTP(recorder, request)
		got := recorder.Body.String()
		if recorder.Code != status {
			t.Fatalf("%s %s %s: %d %s", method, path, body, recorder.Code, got)
		}
		for _, want := range wants {
			if !strings.Contains(got, want) {
				t.Fatalf("%s %s: missing %s in %s", method, path, want, got)
			}
		}
		if !strings.HasPrefix(path, "/v1/") && (strings.Contains(got, "good-key") || strings.Contains(got, "good-second")) {
			t.Fatalf("%s %s exposes an API key: %s", method, path, got)
		}
		if cookie == nil && len(recorder.Result().Cookies()) == 1 {
			cookie = recorder.Result().Cookies()[0]
		}
		return got
	}
	node := `{"name":"Mine","prefix":"mine","apiType":"chat","type":"openai-compatible","baseUrl":"` + upstream.URL + `/v1/"}`
	call(http.MethodPost, "/api/provider-nodes", node, http.StatusUnauthorized)
	call(http.MethodPost, "/api/auth/login", `{"password":"dashboard-secret"}`, http.StatusOK)
	for _, invalid := range []string{
		`{"name":"","prefix":"p","apiType":"chat"}`, `{"name":"n","prefix":"cc","apiType":"chat"}`, `{"name":"n","prefix":"a/b","apiType":"chat"}`,
		`{"name":"n","prefix":"p","apiType":"nope"}`, `{"name":"n","prefix":"p","apiType":"chat","baseUrl":"file:///etc/passwd"}`,
		`{"name":"n","prefix":"p","apiType":"chat","baseUrl":"https://user:pass@example.com"}`,
	} {
		call(http.MethodPost, "/api/provider-nodes", invalid, http.StatusBadRequest)
	}
	var created struct{ Node database.Node }
	body := call(http.MethodPost, "/api/provider-nodes", node, http.StatusCreated, `"prefix":"mine"`)
	if json.Unmarshal([]byte(body), &created) != nil || !strings.HasPrefix(created.Node.ID, "openai-compatible-chat-") || created.Node.BaseURL != upstream.URL+"/v1" {
		t.Fatalf("created node: %s", body)
	}
	id := created.Node.ID
	call(http.MethodPost, "/api/provider-nodes", node, http.StatusBadRequest, "already used")
	call(http.MethodPost, "/api/provider-nodes/validate", `{"baseUrl":"`+upstream.URL+`/v1","apiKey":"good-key"}`, http.StatusOK, `"valid":true`)
	call(http.MethodPost, "/api/providers/validate", `{"provider":"`+id+`","apiKey":"wrong"}`, http.StatusOK, `"valid":false`, "unauthorized")

	call(http.MethodPost, "/api/providers", `{"provider":"deepseek","name":"n","apiKey":"k"}`, http.StatusBadRequest, "custom providers")
	call(http.MethodPost, "/api/providers", `{"provider":"`+id+`","name":"n","apiKey":""}`, http.StatusBadRequest)
	var account database.Connection
	body = call(http.MethodPost, "/api/providers", `{"provider":"`+id+`","name":"first","apiKey":"good-key","testStatus":"active","proxyPoolId":null}`, http.StatusCreated, `"isActive":true`)
	if json.Unmarshal([]byte(body), &account) != nil || account.ID == "" {
		t.Fatalf("created account: %s", body)
	}
	call(http.MethodGet, "/api/providers/"+account.ID+"/models", "", http.StatusOK, `"alpha"`, `"beta"`)

	name := "client"
	clientKey, err := database.CreateKey(ctx, database.KeyInput{Name: &name})
	if err != nil {
		t.Fatal(err)
	}
	apiKey = clientKey.Key
	chat := `{"model":"mine/alpha","messages":[{"role":"user","content":"hi"}]}`
	call(http.MethodPost, "/v1/chat/completions", chat, http.StatusOK)

	call(http.MethodPut, "/api/providers/"+account.ID, `{"apiKey":"good-second","priority":3}`, http.StatusOK, `"priority":3`)
	call(http.MethodPost, "/v1/chat/completions", chat, http.StatusOK)
	if key != "good-second" {
		t.Fatalf("replaced key was not used: %q", key)
	}
	call(http.MethodPut, "/api/providers/"+account.ID, `{"isActive":false}`, http.StatusOK, `"isActive":false`)
	call(http.MethodPost, "/v1/chat/completions", chat, http.StatusServiceUnavailable)
	call(http.MethodPost, "/api/providers/"+account.ID+"/test", "", http.StatusOK, `"valid":true`)
	call(http.MethodPut, "/api/providers/"+account.ID, `{"isActive":true}`, http.StatusOK)
	call(http.MethodPut, "/api/provider-nodes/"+id, `{"name":"Renamed","prefix":"new","baseUrl":"`+upstream.URL+`/v1"}`, http.StatusOK, `"prefix":"new"`)
	call(http.MethodPost, "/v1/chat/completions", `{"model":"new/alpha","messages":[]}`, http.StatusOK)

	// A later snapshot import must not remove providers made on the gateway.
	path := filepath.Join(t.TempDir(), "legacy.sqlite")
	source, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = source.Close() })
	if _, err := source.ExecContext(ctx, `
		CREATE TABLE apiKeys(id TEXT, key TEXT, name TEXT, isActive INTEGER, createdAt TEXT, models TEXT, endpointScope TEXT);
		CREATE TABLE settings(id INTEGER, data TEXT);
		CREATE TABLE providerConnections(id TEXT, name TEXT, email TEXT, provider TEXT, authType TEXT, isActive INTEGER, priority INTEGER, data TEXT);
		CREATE TABLE providerNodes(id TEXT, type TEXT, name TEXT, data TEXT);
		CREATE TABLE kv(scope TEXT, key TEXT, value TEXT);
		CREATE TABLE combos(id TEXT, name TEXT, kind TEXT, models TEXT, createdAt TEXT, updatedAt TEXT);
		CREATE TABLE usageHistory(id INTEGER, timestamp TEXT, provider TEXT, model TEXT, connectionId TEXT,
			apiKey TEXT, endpoint TEXT, promptTokens INTEGER, completionTokens INTEGER, cost REAL, status TEXT, tokens TEXT);
	`); err != nil {
		t.Fatal(err)
	}
	if _, err := database.ImportLegacy(ctx, path); err != nil {
		t.Fatal(err)
	}
	call(http.MethodGet, "/api/providers/"+account.ID, "", http.StatusOK, `"name":"first"`)
	call(http.MethodGet, "/api/provider-nodes", "", http.StatusOK, `"name":"Renamed"`)

	call(http.MethodDelete, "/api/providers/"+account.ID, "", http.StatusOK)
	call(http.MethodGet, "/api/providers/"+account.ID, "", http.StatusNotFound)
	call(http.MethodDelete, "/api/provider-nodes/"+id, "", http.StatusOK)
	call(http.MethodDelete, "/api/provider-nodes/"+id, "", http.StatusNotFound)
}
