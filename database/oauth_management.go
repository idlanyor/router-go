package database

import (
	"context"
	"errors"

	"go.laravel.com/db"
)

var oauthManagementMigration = db.Migration{
	Name: "0011_manage_native_oauth_accounts",
	Run: func(ctx context.Context) error {
		_, err := db.Unprepared(ctx, `
			ALTER TABLE native_oauth_accounts ADD COLUMN is_active INTEGER NOT NULL DEFAULT 1;
			ALTER TABLE native_oauth_accounts ADD COLUMN deleted INTEGER NOT NULL DEFAULT 0;
		`)
		return err
	},
}

const oauthConnectionFields = `id, provider, name, 'oauth' AS auth_type, priority,
	(is_active = 1 AND needs_login = 0) AS is_active`

var ErrOAuthAccountUnavailable = errors.New("OAuth account is managed by Bun or has a refresh in progress")

type OAuthAccountUpdate struct {
	Name     *string `json:"name"`
	Priority *int    `json:"priority"`
	IsActive *bool   `json:"isActive"`
}

func OAuthConnection(ctx context.Context, id string) (Connection, error) {
	return db.SelectOne[Connection](ctx, `SELECT `+oauthConnectionFields+` FROM native_oauth_accounts WHERE id = ? AND deleted = 0`, id)
}

func UpdateOAuthConnection(ctx context.Context, id string, input OAuthAccountUpdate) (Connection, error) {
	account, err := db.SelectOne[Connection](ctx, `UPDATE native_oauth_accounts
		SET name = COALESCE(?, name), priority = COALESCE(?, priority), is_active = COALESCE(?, is_active)
		WHERE id = ? AND deleted = 0 AND refresh_enabled = 1 RETURNING `+oauthConnectionFields,
		input.Name, input.Priority, input.IsActive, id)
	if db.IsNotFound(err) {
		return Connection{}, oauthManagementError(ctx, id)
	}
	return account, err
}

func DeleteOAuthConnection(ctx context.Context, id string) error {
	// Keep the ID so an old snapshot cannot recreate a removed account.
	result, err := db.Exec(ctx, `UPDATE native_oauth_accounts
		SET deleted = 1, is_active = 0, credentials = '', expires_at = 0, refresh_enabled = 0, refresh_owner = '', refresh_until = 0
		WHERE id = ? AND deleted = 0 AND refresh_enabled = 1 AND (refresh_owner = '' OR refresh_until <= UNIXEPOCH())`, id)
	if err != nil {
		return err
	}
	removed, err := result.RowsAffected()
	if err != nil || removed == 1 {
		return err
	}
	return oauthManagementError(ctx, id)
}

func oauthManagementError(ctx context.Context, id string) error {
	if _, err := OAuthConnection(ctx, id); err != nil {
		return err
	}
	return ErrOAuthAccountUnavailable
}
