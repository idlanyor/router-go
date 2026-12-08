package routes

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.laravel.com/db"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"irengrouter/gateway/database"
)

const dashboardOAuthLifetime = 10 * time.Minute

func (gateway Gateway) registerDashboardOAuth(router *routing.Router) {
	for name, provider := range map[string]*OAuthProvider{"claude": gateway.ClaudeOAuth, "codex": gateway.CodexOAuth} {
		prefix := "/api/oauth/" + name
		router.Get(prefix+"/authorize", authorizeOAuth(name, provider))
		router.Post(prefix+"/exchange", exchangeOAuthCode(name, provider))
	}
	// The existing dashboard switches to its paste-callback flow when the local Codex proxy is unavailable.
	router.Get("/api/oauth/codex/start-proxy", func(*web.Request) *web.Response {
		return web.JSON(map[string]bool{"success": false, "serverSide": false})
	})
	router.Get("/api/providers/{id}", byAccountType(readAPIKeyConnection, readOAuthConnection))
	router.Put("/api/providers/{id}", byAccountType(updateAPIKeyConnection, updateOAuthConnection))
	router.Delete("/api/providers/{id}", byAccountType(removeAPIKeyConnection, removeOAuthConnection))
}

func readOAuthConnection(r *web.Request) *web.Response {
	account, err := database.OAuthConnection(r.Context(), r.PathValue("id"))
	if err != nil {
		return dashboardOAuthManagementError(err)
	}
	return web.JSON(map[string]database.Connection{"connection": account})
}

func updateOAuthConnection(r *web.Request) *web.Response {
	input, err := r.JSON[database.OAuthAccountUpdate]()
	if err != nil || (input.Name == nil && input.Priority == nil && input.IsActive == nil) ||
		(input.Name != nil && strings.TrimSpace(*input.Name) == "") || (input.Priority != nil && *input.Priority < 0) {
		return dashboardError(http.StatusBadRequest, "Provide a name, priority, or active status for the OAuth account")
	}
	account, err := database.UpdateOAuthConnection(r.Context(), r.PathValue("id"), input)
	if err != nil {
		return dashboardOAuthManagementError(err)
	}
	return web.JSON(map[string]database.Connection{"connection": account})
}

func removeOAuthConnection(r *web.Request) *web.Response {
	if err := database.DeleteOAuthConnection(r.Context(), r.PathValue("id")); err != nil {
		return dashboardOAuthManagementError(err)
	}
	return web.JSON(map[string]bool{"success": true})
}

func dashboardOAuthManagementError(err error) *web.Response {
	if db.IsNotFound(err) {
		return dashboardError(http.StatusNotFound, "Connection not found")
	}
	if errors.Is(err, database.ErrOAuthAccountUnavailable) {
		return dashboardError(http.StatusConflict, err.Error())
	}
	return web.Fail(err)
}

func authorizeOAuth(name string, provider *OAuthProvider) web.Handler {
	return func(r *web.Request) *web.Response {
		if provider == nil || provider.AuthorizeURL == nil {
			return dashboardError(http.StatusServiceUnavailable, "Dashboard OAuth authorization is not configured for this provider")
		}
		callbackPath, redirectURI := "/callback", "http://localhost:8080/callback"
		if name == "codex" {
			callbackPath, redirectURI = "/auth/callback", "http://localhost:1455/auth/callback"
		}
		redirectURI = cmp.Or(r.URL.Query().Get("redirect_uri"), redirectURI)
		if !oauthDashboardRedirect(name, redirectURI, callbackPath) {
			return dashboardError(http.StatusBadRequest, "Invalid loopback redirect URI")
		}
		state, verifier := randomOAuthValue(), randomOAuthValue()
		flow := dashboardOAuthFlow(r, name, state, verifier, redirectURI)
		if err := database.SaveOAuthFlow(r.Context(), flow, time.Now().Add(dashboardOAuthLifetime)); err != nil {
			return web.Fail(err)
		}
		target := *provider.AuthorizeURL
		query := url.Values{
			"response_type": {"code"}, "client_id": {provider.ClientID}, "redirect_uri": {redirectURI},
			"scope": {provider.Scope}, "code_challenge": {flow.Challenge}, "code_challenge_method": {"S256"}, "state": {state},
		}
		if name == "claude" {
			query.Set("code", "true")
		}
		if name == "codex" {
			query.Set("id_token_add_organizations", "true")
		}
		target.RawQuery = query.Encode()
		return web.JSON(map[string]any{
			"authUrl": target.String(), "state": state, "codeVerifier": verifier, "codeChallenge": flow.Challenge,
			"flowType": "authorization_code_pkce", "redirectUri": redirectURI, "callbackPath": callbackPath,
		})
	}
}

func exchangeOAuthCode(name string, provider *OAuthProvider) web.Handler {
	return func(r *web.Request) *web.Response {
		if provider == nil || provider.AuthorizeURL == nil {
			return dashboardError(http.StatusServiceUnavailable, "Dashboard OAuth authorization is not configured for this provider")
		}
		var input struct {
			Code         string `json:"code"`
			State        string `json:"state"`
			RedirectURI  string `json:"redirectUri"`
			CodeVerifier string `json:"codeVerifier"`
		}
		if !r.IsJSON() || r.JSONInto(&input) != nil || len(input.Code) > 8192 {
			return dashboardError(http.StatusBadRequest, "Invalid OAuth exchange request")
		}
		if name == "claude" {
			if code, state, found := strings.Cut(input.Code, "#"); found {
				if input.State != "" && input.State != state {
					return dashboardError(http.StatusBadRequest, "OAuth state mismatch")
				}
				input.Code, input.State = code, state
			}
		}
		if input.Code == "" || input.RedirectURI == "" || len(input.State) != 43 || len(input.CodeVerifier) != 43 {
			return dashboardError(http.StatusBadRequest, "Missing or invalid OAuth exchange fields")
		}
		flow := dashboardOAuthFlow(r, name, input.State, input.CodeVerifier, input.RedirectURI)
		consumed, err := database.ConsumeOAuthFlow(r.Context(), flow)
		if err != nil {
			return web.Fail(err)
		}
		if !consumed {
			return dashboardError(http.StatusBadRequest, "OAuth session is invalid or expired. Start authorization again.")
		}

		grant := map[string]string{"grant_type": "authorization_code", "code": input.Code,
			"redirect_uri": input.RedirectURI, "code_verifier": input.CodeVerifier}
		if name == "claude" {
			grant["state"] = input.State
		}
		// A browser disconnect after exchange must not discard newly issued credentials.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 18*time.Second)
		defer cancel()
		tokens, status, err := provider.exchangeToken(ctx, grant)
		if err != nil || status < 200 || status >= 300 {
			return dashboardError(http.StatusBadGateway, "OAuth token exchange failed. Start authorization again.")
		}
		now := time.Now().Unix()
		expires := tokens.expiry(now)
		if tokens.AccessToken == "" || tokens.RefreshToken == "" || expires <= now {
			return dashboardError(http.StatusBadGateway, "OAuth provider returned incomplete credentials")
		}
		account := database.OAuthAccountInput{
			ID: uuid.NewString(), Provider: name, Priority: 999, ExpiresAt: time.Unix(expires, 0),
			OAuthCredentials: database.OAuthCredentials{AccessToken: tokens.AccessToken, RefreshToken: tokens.RefreshToken},
		}
		email := ""
		if name == "codex" {
			account.AccountID, email = codexOAuthAccountInfo(tokens.IDToken, tokens.AccessToken)
		}
		account.Name = cmp.Or(email, map[string]string{"claude": "Claude OAuth", "codex": "Codex OAuth"}[name])
		if err := database.SaveOAuthAccount(ctx, account); err != nil {
			return dashboardError(http.StatusInternalServerError, "Unable to store OAuth account")
		}
		return web.JSON(map[string]any{"success": true, "connection": map[string]string{
			"id": account.ID, "provider": name, "email": email, "displayName": account.Name,
		}})
	}
}

func oauthDashboardRedirect(name, raw, callbackPath string) bool {
	target, err := database.ProviderURL(raw)
	if err != nil || target.Scheme != "http" || target.EscapedPath() != callbackPath {
		return false
	}
	switch target.Hostname() {
	case "localhost", "127.0.0.1", "::1":
		return name != "codex" || target.Port() == "1455"
	default:
		return false
	}
}

func dashboardOAuthFlow(r *web.Request, provider, state, verifier, redirectURI string) database.OAuthFlow {
	cookie, _ := r.Request.Cookie(dashboardCookie) // requireDashboard already validated the session.
	return database.OAuthFlow{StateHash: oauthDigest(state), Provider: provider, SessionHash: oauthDigest(cookie.Value),
		Challenge: oauthDigest(verifier), RedirectURI: redirectURI}
}

func randomOAuthValue() string {
	var value [32]byte
	_, _ = rand.Read(value[:])
	return base64.RawURLEncoding.EncodeToString(value[:])
}

func oauthDigest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// Metadata here comes only from the token endpoint. It labels the account and supplies the upstream workspace header.
func codexOAuthAccountInfo(tokens ...string) (accountID, email string) {
	for _, token := range tokens {
		var claims struct {
			Email     string
			AccountID string `json:"account_id"`
			Auth      struct {
				AccountID string `json:"chatgpt_account_id"`
			} `json:"https://api.openai.com/auth"`
		}
		decodeOAuthClaims(token, &claims)
		accountID = cmp.Or(accountID, claims.Auth.AccountID, claims.AccountID)
		email = cmp.Or(email, claims.Email)
	}
	return accountID, email
}
