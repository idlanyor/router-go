package bootstrap

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"go.laravel.com/crypt"

	"irengrouter/gateway/database"
)

func TestDashboardOAuthConnectsAndProtectsPKCE(t *testing.T) {
	for _, name := range []string{"claude", "codex"} {
		t.Run(name, func(t *testing.T) {
			var exchanges atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				exchanges.Add(1)
				var grant map[string]string
				if name == "codex" {
					if err := r.ParseForm(); err != nil {
						t.Error("invalid Codex grant encoding")
					}
					grant = make(map[string]string)
					for key := range r.PostForm {
						grant[key] = r.PostForm.Get(key)
					}
				} else if err := json.NewDecoder(r.Body).Decode(&grant); err != nil {
					t.Error("invalid Claude grant encoding")
				}
				if r.URL.Path != "/token" || grant["grant_type"] != "authorization_code" || grant["code"] != "test-code" ||
					grant["client_id"] != "test-client" || len(grant["code_verifier"]) != 43 ||
					(name == "claude" && grant["state"] == "") || (name == "codex" && grant["state"] != "") {
					t.Error("incorrect authorization code grant")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				idToken := "unused"
				if name == "codex" {
					claims := base64.RawURLEncoding.EncodeToString([]byte(`{"email":"test@example.net","https://api.openai.com/auth":{"chatgpt_account_id":"test-workspace"}}`))
					idToken = "header." + claims + ".signature"
				}
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprintf(w, `{"access_token":"test-access","refresh_token":"test-refresh","expires_in":3600,"id_token":%q}`, idToken)
			}))
			t.Cleanup(upstream.Close)
			prefix := "IR_" + strings.ToUpper(name) + "_OAUTH_"
			app := testApp(t, map[string]string{
				"IR_DASHBOARD_PASSWORD": "test-password", prefix + "BASE_URL": upstream.URL + "/v1",
				prefix + "AUTHORIZE_URL": upstream.URL + "/authorize", prefix + "TOKEN_URL": upstream.URL + "/token",
				prefix + "CLIENT_ID": "test-client",
			})
			serve := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
				r := httptest.NewRequest(method, path, strings.NewReader(body))
				r.Header.Set("Content-Type", "application/json")
				if cookie != nil {
					r.AddCookie(cookie)
				}
				got := httptest.NewRecorder()
				app.ServeHTTP(got, r)
				return got
			}
			login := func() *http.Cookie {
				got := serve(http.MethodPost, "/api/auth/login", `{"password":"test-password"}`, nil)
				if got.Code != http.StatusOK || len(got.Result().Cookies()) != 1 {
					t.Fatalf("dashboard login returned %d", got.Code)
				}
				return got.Result().Cookies()[0]
			}
			authorize, exchange := "/api/oauth/"+name+"/authorize", "/api/oauth/"+name+"/exchange"
			if got := serve(http.MethodGet, authorize, "", nil); got.Code != http.StatusUnauthorized {
				t.Fatalf("unauthenticated authorize returned %d", got.Code)
			}
			cookie := login()
			if got := serve(http.MethodGet, authorize+"?redirect_uri=https://other.example/callback", "", cookie); got.Code != http.StatusBadRequest {
				t.Fatalf("unregistered callback returned %d", got.Code)
			}
			got := serve(http.MethodGet, authorize, "", cookie)
			var flow struct {
				AuthURL, State, CodeVerifier, CodeChallenge, RedirectURI string
				FlowType                                                 string
			}
			if got.Code != http.StatusOK || json.Unmarshal(got.Body.Bytes(), &flow) != nil {
				t.Fatalf("authorize returned %d %s", got.Code, got.Body)
			}
			target, err := url.Parse(flow.AuthURL)
			challenge := sha256.Sum256([]byte(flow.CodeVerifier))
			if err != nil || target.Path != "/authorize" || flow.FlowType != "authorization_code_pkce" ||
				target.Query().Get("code_challenge_method") != "S256" || target.Query().Get("state") != flow.State ||
				target.Query().Get("code_challenge") != base64.RawURLEncoding.EncodeToString(challenge[:]) ||
				target.Query().Get("redirect_uri") != flow.RedirectURI {
				t.Fatal("unexpected authorize response")
			}
			code, state := "test-code", flow.State
			if name == "claude" {
				code, state = code+"#"+state, ""
			}
			payload := fmt.Sprintf(`{"code":%q,"state":%q,"codeVerifier":%q,"redirectUri":%q}`, code, state, flow.CodeVerifier, flow.RedirectURI)
			if got := serve(http.MethodPost, exchange, payload, login()); got.Code != http.StatusBadRequest || exchanges.Load() != 0 {
				t.Fatalf("different dashboard session exchange returned %d", got.Code)
			}
			if got := serve(http.MethodPost, exchange, strings.Replace(payload, flow.CodeVerifier, strings.Repeat("x", 43), 1), cookie); got.Code != http.StatusBadRequest || exchanges.Load() != 0 {
				t.Fatalf("invalid PKCE verifier exchange returned %d", got.Code)
			}
			got = serve(http.MethodPost, exchange, payload, cookie)
			var result struct {
				Success    bool
				Connection struct{ ID, Provider string }
			}
			if got.Code != http.StatusOK || json.Unmarshal(got.Body.Bytes(), &result) != nil || !result.Success ||
				result.Connection.Provider != name || result.Connection.ID == "" || strings.Contains(got.Body.String(), "test-refresh") {
				t.Fatalf("exchange returned %d %s", got.Code, got.Body)
			}
			if got := serve(http.MethodPost, exchange, payload, cookie); got.Code != http.StatusBadRequest || exchanges.Load() != 1 {
				t.Fatalf("replayed exchange returned %d", got.Code)
			}
			ctx := app.Context(t.Context())
			saved, err := database.LoadOAuthState(ctx, result.Connection.ID)
			if err != nil || !saved.RefreshEnabled || strings.Contains(saved.Credentials, "test-access") {
				t.Fatal("OAuth credentials were not saved encrypted and owned by Go")
			}
			credentials, err := crypt.Decrypt[database.OAuthCredentials](ctx, saved.Credentials)
			if err != nil || credentials.AccessToken != "test-access" || credentials.RefreshToken != "test-refresh" ||
				(name == "codex" && credentials.AccountID != "test-workspace") {
				t.Fatal("incorrect stored OAuth credentials")
			}
			listed := serve(http.MethodGet, "/api/providers", "", cookie)
			if listed.Code != http.StatusOK || !strings.Contains(listed.Body.String(), result.Connection.ID) ||
				strings.Contains(listed.Body.String(), "test-refresh") {
				t.Fatal("OAuth account is missing or contains credentials in the dashboard catalog")
			}
			path := "/api/providers/" + result.Connection.ID
			paused := serve(http.MethodPut, path, `{"isActive":false,"priority":0,"name":"Paused test account"}`, cookie)
			if paused.Code != http.StatusOK || !strings.Contains(paused.Body.String(), `"isActive":false`) ||
				!strings.Contains(paused.Body.String(), `"priority":0`) || !strings.Contains(paused.Body.String(), "Paused test account") {
				t.Fatalf("pause OAuth account returned %d %s", paused.Code, paused.Body)
			}
			if accounts, err := database.OAuthAccounts(ctx, name); err != nil || len(accounts) != 0 {
				t.Fatal("paused account remained eligible for routing")
			}
			if got := serve(http.MethodPut, path, `{"isActive":true}`, cookie); got.Code != http.StatusOK ||
				!strings.Contains(got.Body.String(), `"isActive":true`) {
				t.Fatalf("enable OAuth account returned %d %s", got.Code, got.Body)
			}
			if got := serve(http.MethodDelete, path, "", cookie); got.Code != http.StatusOK {
				t.Fatalf("remove OAuth account returned %d %s", got.Code, got.Body)
			}
			if got := serve(http.MethodGet, path, "", cookie); got.Code != http.StatusNotFound {
				t.Fatalf("read removed OAuth account returned %d", got.Code)
			}
		})
	}
}
