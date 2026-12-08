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
	BaseURL, TokenURL *url.URL
	ClientID          string
}

var (
	oauthRefreshClient = &http.Client{
		Timeout:       12 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	errOAuthRefresh = errors.New("OAuth token refresh is unavailable")
	errOAuthLogin   = errors.New("OAuth account needs reauthorization")
)

func oauthAccess(ctx context.Context, provider *OAuthProvider, accountID string) (database.OAuthCredentials, error) {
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
		if state.ExpiresAt > now.Add(2*time.Minute).Unix() {
			return credentials, nil
		}
		if !state.RefreshEnabled {
			// Another process owns this refresh token. Use the access token while it lasts.
			if state.ExpiresAt > now.Unix() {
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
		if state.ExpiresAt > now.Unix() {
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
	body, _ := json.Marshal(map[string]string{
		"grant_type": "refresh_token", "client_id": provider.ClientID, "refresh_token": credentials.RefreshToken,
	})
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, provider.TokenURL.String(), bytes.NewReader(body))
	if err != nil {
		return database.OAuthCredentials{}, 0, errOAuthRefresh
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	response, err := oauthRefreshClient.Do(request)
	if err != nil {
		return database.OAuthCredentials{}, 0, errOAuthRefresh
	}
	defer response.Body.Close()
	var tokens struct {
		AccessToken  string          `json:"access_token"`
		RefreshToken string          `json:"refresh_token"`
		ExpiresIn    int64           `json:"expires_in"`
		Error        json.RawMessage `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 64<<10)).Decode(&tokens); err != nil {
		return database.OAuthCredentials{}, 0, errOAuthRefresh
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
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
	var expiry int64
	if tokens.ExpiresIn > 0 && tokens.ExpiresIn <= 365*24*60*60 {
		expiry = now + tokens.ExpiresIn
	} else {
		expiry = jwtExpiryHint(tokens.AccessToken)
	}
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

// The provider's access token is passed back unchanged. An unverified exp claim
// is only a scheduling hint when the refresh response omitted expires_in.
func jwtExpiryHint(token string) int64 {
	first, rest, ok := strings.Cut(token, ".")
	payload, _, tail := strings.Cut(rest, ".")
	if !ok || !tail || first == "" {
		return 0
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return 0
	}
	var claims struct{ Exp int64 }
	_ = json.Unmarshal(raw, &claims)
	return claims.Exp
}
