package bootstrap

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"irengrouter/gateway/database"
)

func TestTokenSaversRewriteUpstreamRequests(t *testing.T) {
	var received string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		received = string(body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{}`)
	}))
	t.Cleanup(upstream.Close)
	app := testApp(t, map[string]string{"IR_OPENAI_BASE_URL": upstream.URL})
	ctx := app.Context(t.Context())
	name := "client"
	key, err := database.CreateKey(ctx, database.KeyInput{Name: &name})
	if err != nil {
		t.Fatal(err)
	}
	long, _ := json.Marshal(strings.Repeat("same line of tool output\n", 40))
	body := `{"model":"demo","messages":[{"role":"tool","content":` + string(long) + `}]}`
	send := func(header string) string {
		t.Helper()
		request := httptest.NewRequest(http.MethodPost, "http://router.test/v1/chat/completions", strings.NewReader(body))
		request.Header.Set("Authorization", "Bearer "+key.Key)
		request.Header.Set("Content-Type", "application/json")
		if header != "" {
			request.Header.Set("X-9router-Token-Saver", header)
		}
		recorder := httptest.NewRecorder()
		app.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusOK {
			t.Fatalf("gateway: %d %s", recorder.Code, recorder.Body)
		}
		return received
	}
	// RTK is on by default, as in Bun.
	if got := send(""); !strings.Contains(got, "duplicate lines") || strings.Contains(got, "caveman") {
		t.Fatalf("default savers: %s", got)
	}
	if err := database.UpdateSettings(ctx, map[string]json.RawMessage{
		"rtkEnabled": json.RawMessage(`false`), "cavemanEnabled": json.RawMessage(`true`), "ponytailEnabled": json.RawMessage(`true`),
	}); err != nil {
		t.Fatal(err)
	}
	if got := send(""); strings.Contains(got, "duplicate lines") || !strings.Contains(got, "caveman") || !strings.Contains(got, "lazy senior developer") {
		t.Fatalf("configured savers: %s", got)
	}
	if got := send("off"); got != body {
		t.Fatalf("opt-out header: %s", got)
	}
	if err := database.UpdateSettings(ctx, map[string]json.RawMessage{
		"cavemanEnabled": json.RawMessage(`false`), "ponytailLevel": json.RawMessage(`"huge"`),
	}); err == nil {
		t.Fatal("invalid level was accepted")
	}
	if saved, err := database.ReadSaverSettings(ctx); err != nil || !saved.CavemanEnabled {
		t.Fatalf("rejected update was partly saved: %+v %v", saved, err)
	}
}
