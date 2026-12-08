package routes

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.laravel.com/crypt"

	"irengrouter/gateway/database"
)

type OAuthProvider struct {
	BaseURL, TokenURL, AuthorizeURL *url.URL
	ClientID, Scope                 string
	FormTokenRequest                bool
}

var (
	oauthTokenClient = &http.Client{
		Timeout:       12 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	errOAuthRefresh = errors.New("OAuth token refresh is unavailable")
	errOAuthLogin   = errors.New("OAuth account needs reauthorization")
)

func oauthAccess(ctx context.Context, provider *OAuthProvider, accountID, rejectedToken string) (database.OAuthCredentials, error) {
	wait, cancel := context.WithTimeout(ctx, 14*time.Second)
	defer cancel()
	for {
		state, err := database.LoadOAuthState(wait, accountID)
		if err != nil {
			return database.OAuthCredentials{}, err
		}
		if state.NeedsLogin {
			return database.OAuthCredentials{}, errOAuthLogin
		}
		credentials, err := crypt.Decrypt[database.OAuthCredentials](wait, state.Credentials)
		if err != nil {
			return database.OAuthCredentials{}, err
		}
		now := time.Now()
		usable := state.ExpiresAt > now.Unix() && credentials.AccessToken != rejectedToken
		if usable && (rejectedToken != "" || state.ExpiresAt > now.Add(2*time.Minute).Unix()) {
			return credentials, nil
		}
		if !state.RefreshEnabled {
			// Another process owns this refresh token. Use the access token while it lasts.
			if usable {
				return credentials, nil
			}
			return database.OAuthCredentials{}, errOAuthRefresh
		}
		if state.RefreshUntil <= now.Unix() {
			owner := uuid.NewString()
			acquired, err := database.AcquireOAuthRefresh(wait, accountID, owner, state.Credentials, now.Add(45*time.Second).Unix())
			if err != nil {
				return database.OAuthCredentials{}, err
			}
			if acquired {
				// A client disconnect must not interrupt saving a freshly rotated refresh token.
				return refreshAndStore(context.WithoutCancel(ctx), provider, accountID, owner, state, credentials)
			}
			continue
		}
		if usable {
			return credentials, nil
		}
		if state.RefreshOwner == "" {
			return database.OAuthCredentials{}, errOAuthRefresh
		}
		timer := time.NewTimer(50 * time.Millisecond)
		select {
		case <-wait.Done():
			timer.Stop()
			return database.OAuthCredentials{}, errOAuthRefresh
		case <-timer.C:
		}
	}
}

func refreshAndStore(ctx context.Context, provider *OAuthProvider, id, owner string, state database.OAuthState, credentials database.OAuthCredentials) (database.OAuthCredentials, error) {
	next, expiry, err := provider.refresh(ctx, credentials)
	save, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err != nil {
		needsLogin := errors.Is(err, errOAuthLogin)
		if saveErr := database.FinishOAuthRefresh(save, id, owner, state.Credentials, state.ExpiresAt, time.Now().Add(30*time.Second).Unix(), needsLogin); saveErr != nil {
			return database.OAuthCredentials{}, saveErr
		}
		if !needsLogin && state.ExpiresAt > time.Now().Unix() {
			return credentials, nil
		}
		return database.OAuthCredentials{}, err
	}
	encrypted, err := crypt.Encrypt(save, next)
	if err != nil {
		return database.OAuthCredentials{}, err
	}
	if err := database.FinishOAuthRefresh(save, id, owner, encrypted, expiry, 0, false); err != nil {
		return database.OAuthCredentials{}, err
	}
	return next, nil
}

func (provider OAuthProvider) refresh(ctx context.Context, credentials database.OAuthCredentials) (database.OAuthCredentials, int64, error) {
	grant := map[string]string{"grant_type": "refresh_token", "refresh_token": credentials.RefreshToken}
	if provider.FormTokenRequest && provider.Scope != "" {
		grant["scope"] = provider.Scope
	}
	tokens, status, err := provider.exchangeToken(ctx, grant)
	if err != nil {
		return database.OAuthCredentials{}, 0, errOAuthRefresh
	}
	if status < 200 || status >= 300 {
		var code string
		if json.Unmarshal(tokens.Error, &code) != nil {
			var structured struct {
				Code string `json:"code"`
			}
			_ = json.Unmarshal(tokens.Error, &structured)
			code = structured.Code
		}
		switch code {
		case "invalid_grant", "refresh_token_expired", "refresh_token_reused", "refresh_token_invalidated":
			return database.OAuthCredentials{}, 0, errOAuthLogin
		default:
			return database.OAuthCredentials{}, 0, errOAuthRefresh
		}
	}
	now := time.Now().Unix()
	if tokens.AccessToken == "" || strings.ContainsAny(tokens.AccessToken, "\r\n") {
		return database.OAuthCredentials{}, 0, errOAuthRefresh
	}
	expiry := tokens.expiry(now)
	if expiry <= now {
		// Some successful exchanges omit expires_in for opaque access tokens.
		// Keep their rotated refresh token and schedule the next check soon.
		expiry = now + int64((5*time.Minute)/time.Second)
	}
	credentials.AccessToken = tokens.AccessToken
	if tokens.RefreshToken != "" {
		credentials.RefreshToken = tokens.RefreshToken
	}
	return credentials, expiry, nil
}

type oauthTokenResponse struct {
	AccessToken  string          `json:"access_token"`
	RefreshToken string          `json:"refresh_token"`
	IDToken      string          `json:"id_token"`
	ExpiresIn    int64           `json:"expires_in"`
	Error        json.RawMessage `json:"error"`
}

func (tokens oauthTokenResponse) expiry(now int64) int64 {
	if tokens.ExpiresIn > 0 && tokens.ExpiresIn <= 365*24*60*60 {
		return now + tokens.ExpiresIn
	}
	return jwtExpiryHint(tokens.AccessToken)
}

func (provider OAuthProvider) exchangeToken(ctx context.Context, grant map[string]string) (oauthTokenResponse, int, error) {
	grant["client_id"] = provider.ClientID
	var body io.Reader
	contentType := "application/json"
	if provider.FormTokenRequest {
		form := url.Values{}
		for key, value := range grant {
			form.Set(key, value)
		}
		body = strings.NewReader(form.Encode())
		contentType = "application/x-www-form-urlencoded"
	} else {
		encoded, _ := json.Marshal(grant)
		body = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, provider.TokenURL.String(), body)
	if err != nil {
		return oauthTokenResponse{}, 0, err
	}
	request.Header.Set("Content-Type", contentType)
	request.Header.Set("Accept", "application/json")
	response, err := oauthTokenClient.Do(request)
	if err != nil {
		return oauthTokenResponse{}, 0, err
	}
	defer response.Body.Close()
	var tokens oauthTokenResponse
	err = json.NewDecoder(io.LimitReader(response.Body, 64<<10)).Decode(&tokens)
	return tokens, response.StatusCode, err
}

// The provider's access token is passed back unchanged. An unverified exp claim
// is only a scheduling hint when the refresh response omitted expires_in.
func jwtExpiryHint(token string) int64 {
	var claims struct{ Exp int64 }
	decodeOAuthClaims(token, &claims)
	return claims.Exp
}

func decodeOAuthClaims(token string, claims any) {
	first, rest, ok := strings.Cut(token, ".")
	payload, _, tail := strings.Cut(rest, ".")
	if !ok || !tail || first == "" {
		return
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err == nil {
		_ = json.Unmarshal(raw, claims)
	}
}
