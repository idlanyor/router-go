package bootstrap

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"

	"irengrouter/gateway/database"
)

func TestComboManagementAPI(t *testing.T) {
	app := testApp(t, map[string]string{"IR_DASHBOARD_PASSWORD": "dashboard-secret"})
	var cookie *http.Cookie
	serve := func(method, path, body string, status int) string {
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
			t.Fatalf("%s %s %s: expected %d, got %d %s", method, path, body, status, recorder.Code, recorder.Body)
		}
		if cookie == nil && len(recorder.Result().Cookies()) == 1 {
			cookie = recorder.Result().Cookies()[0]
		}
		return recorder.Body.String()
	}
	serve(http.MethodGet, "/api/combos", "", http.StatusUnauthorized)
	serve(http.MethodPost, "/api/combos", `{"name":"anon"}`, http.StatusUnauthorized)
	serve(http.MethodPatch, "/api/settings", `{"comboStrategy":"round-robin"}`, http.StatusUnauthorized)
	serve(http.MethodPost, "/api/auth/login", `{"password":"dashboard-secret"}`, http.StatusOK)

	var combo database.Combo
	created := serve(http.MethodPost, "/api/combos", `{"name":"main","models":["a/one","b/two"]}`, http.StatusCreated)
	if json.Unmarshal([]byte(created), &combo) != nil || combo.ID == "" || len(combo.Models) != 2 || !strings.Contains(created, `"kind":null`) {
		t.Fatalf("created combo: %s", created)
	}
	for _, invalid := range []string{`{}`, `{"name":"has space"}`, `{"name":"main"}`, `{"name":"other","models":"a/one"}`} {
		serve(http.MethodPost, "/api/combos", invalid, http.StatusBadRequest)
	}
	renamed := serve(http.MethodPut, "/api/combos/"+combo.ID, `{"name":"renamed"}`, http.StatusOK)
	if !strings.Contains(renamed, `"models":["a/one","b/two"]`) {
		t.Fatalf("partial update dropped models: %s", renamed)
	}
	if got := serve(http.MethodGet, "/api/combos/"+combo.ID, "", http.StatusOK); !strings.Contains(got, `"name":"renamed"`) {
		t.Fatalf("read combo: %s", got)
	}

	saved := serve(http.MethodPatch, "/api/settings",
		`{"comboStickyRoundRobinLimit":"3","comboStrategies":{"renamed":{"fallbackStrategy":"round-robin"}}}`, http.StatusOK)
	if !strings.Contains(saved, `"comboStickyRoundRobinLimit":3`) {
		t.Fatalf("saved settings: %s", saved)
	}
	route, err := database.ComboByName(app.Context(t.Context()), "renamed")
	if err != nil || route == nil || route.Strategy != "round-robin" || route.StickyLimit != 3 {
		t.Fatalf("routing did not pick up the settings: %+v %v", route, err)
	}
	serve(http.MethodPatch, "/api/settings", `{"headroomEnabled":true}`, http.StatusBadRequest)
	serve(http.MethodPatch, "/api/settings", `{"comboStrategy":"fusion","comboStickyRoundRobinLimit":0}`, http.StatusBadRequest)
	if got := serve(http.MethodGet, "/api/settings", "", http.StatusOK); !strings.Contains(got, `"comboStrategy":"fallback"`) {
		t.Fatalf("rejected update was partly saved: %s", got)
	}

	serve(http.MethodDelete, "/api/combos/"+combo.ID, "", http.StatusOK)
	serve(http.MethodDelete, "/api/combos/"+combo.ID, "", http.StatusNotFound)
	serve(http.MethodPut, "/api/combos/"+combo.ID, `{"name":"gone"}`, http.StatusNotFound)
	if got := serve(http.MethodGet, "/api/combos", "", http.StatusOK); got != `{"combos":[]}` {
		t.Fatalf("list after delete: %s", got)
	}
}

func TestManagedComboUpgradeKeepsImportedCombos(t *testing.T) {
	options, err := Options(config.NewEnv(map[string]string{"APP_ENV": "testing", "IR_DATABASE_URL": "sqlite::memory:"}))
	if err != nil {
		t.Fatal(err)
	}
	app, err := laravel.New(options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close() })
	ctx := app.Context(t.Context())
	before := slices.IndexFunc(options.Migrations, func(m db.Migration) bool { return m.Name == "0007_create_managed_combos" })
	if _, err := (db.Migrator{DB: db.From(ctx), Migrations: options.Migrations[:before]}).Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Unprepared(ctx, `INSERT INTO imported_combo_names VALUES ('kept', '["a/one"]', 'round-robin', 4)`); err != nil {
		t.Fatal(err)
	}
	if _, err := (db.Migrator{DB: db.From(ctx), Migrations: options.Migrations}).Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	route, err := database.ComboByName(ctx, "kept")
	if err != nil || route == nil || route.Strategy != "round-robin" || route.StickyLimit != 4 || route.Models != `["a/one"]` {
		t.Fatalf("upgraded combo: %+v %v", route, err)
	}
}
