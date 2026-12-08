package database

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/db"
)

var oauthMigration = db.Migration{
	Name: "0006_create_native_oauth_accounts",
	Run: func(ctx context.Context) error {
		_, err := db.Unprepared(ctx, `
			CREATE TABLE native_oauth_accounts (
				id TEXT PRIMARY KEY,
				provider TEXT NOT NULL CHECK (provider IN ('codex', 'claude')),
				name TEXT NOT NULL,
				priority INTEGER NOT NULL,
				credentials TEXT NOT NULL,
				expires_at INTEGER NOT NULL,
				refresh_owner TEXT NOT NULL DEFAULT '',
				refresh_until INTEGER NOT NULL DEFAULT 0,
				needs_login INTEGER NOT NULL DEFAULT 0
			);
			CREATE INDEX native_oauth_account_priority ON native_oauth_accounts(provider, priority, id);
		`)
		return err
	},
}

type OAuthCredentials struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	AccountID    string `json:"account_id,omitempty"`
}

type OAuthAccountInput struct {
	OAuthCredentials
	ID, Provider, Name string
	Priority           int
	ExpiresAt          time.Time `json:"expires_at"`
}

type OAuthAccount struct {
	ID, Name string
}

type OAuthState struct {
	Credentials    string
	ExpiresAt      int64  `db:"expires_at"`
	RefreshOwner   string `db:"refresh_owner"`
	RefreshUntil   int64  `db:"refresh_until"`
	NeedsLogin     bool   `db:"needs_login"`
	RefreshEnabled bool   `db:"refresh_enabled"`
}

func SaveOAuthAccount(ctx context.Context, input OAuthAccountInput) error {
	if input.Provider != "codex" && input.Provider != "claude" {
		return errors.New("OAuth provider must be codex or claude")
	}
	if strings.TrimSpace(input.ID) == "" || input.AccessToken == "" || input.RefreshToken == "" || input.ExpiresAt.IsZero() {
		return errors.New("OAuth account requires id, access_token, refresh_token, and expires_at")
	}
	if strings.ContainsAny(input.AccessToken+input.AccountID, "\r\n") {
		return errors.New("OAuth account contains invalid header characters")
	}
	name := input.Name
	if name == "" {
		name = input.ID
	}
	credentials, err := crypt.Encrypt(ctx, input.OAuthCredentials)
	if err != nil {
		return fmt.Errorf("encrypt OAuth account: %w", err)
	}
	result, err := db.Exec(ctx, `
		INSERT INTO native_oauth_accounts (id, provider, name, priority, credentials, expires_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name, priority=excluded.priority,
			credentials=excluded.credentials, expires_at=excluded.expires_at,
			refresh_owner='', refresh_until=0, needs_login=0,
			refresh_enabled=1, legacy_imported=0, is_active=1, deleted=0
		WHERE native_oauth_accounts.provider = excluded.provider
			AND (refresh_owner = '' OR refresh_until <= UNIXEPOCH())`,
		input.ID, input.Provider, name, input.Priority, credentials, input.ExpiresAt.Unix())
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed != 1 {
		return errors.New("account ID belongs to another provider or a refresh is in progress")
	}
	return nil
}

func OAuthAccounts(ctx context.Context, provider string) ([]OAuthAccount, error) {
	return db.Select[OAuthAccount](ctx, `SELECT id, name FROM native_oauth_accounts
		WHERE provider = ? AND needs_login = 0 AND is_active = 1 AND deleted = 0 ORDER BY priority, id`, provider)
}

func LoadOAuthState(ctx context.Context, id string) (OAuthState, error) {
	return db.SelectOne[OAuthState](ctx, `SELECT credentials, expires_at, refresh_owner, refresh_until, needs_login, refresh_enabled
		FROM native_oauth_accounts WHERE id = ? AND is_active = 1 AND deleted = 0`, id)
}

func AcquireOAuthRefresh(ctx context.Context, id, owner, credentials string, until int64) (bool, error) {
	result, err := db.Exec(ctx, `UPDATE native_oauth_accounts SET refresh_owner = ?, refresh_until = ?
		WHERE id = ? AND credentials = ? AND refresh_until <= UNIXEPOCH() AND needs_login = 0 AND refresh_enabled = 1
		AND is_active = 1 AND deleted = 0`, owner, until, id, credentials)
	if err != nil {
		return false, err
	}
	changed, err := result.RowsAffected()
	return changed == 1, err
}

func FinishOAuthRefresh(ctx context.Context, id, owner, credentials string, expiry, retryAt int64, needsLogin bool) error {
	result, err := db.Exec(ctx, `UPDATE native_oauth_accounts
		SET credentials = ?, expires_at = ?, refresh_owner = '', refresh_until = ?, needs_login = ?
		WHERE id = ? AND refresh_owner = ?`, credentials, expiry, retryAt, needsLogin, id, owner)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed != 1 {
		return errors.New("OAuth account refresh lease was lost")
	}
	return nil
}
