package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/db"
)

var oauthOwnershipMigration = db.Migration{
	Name: "0009_add_oauth_refresh_ownership",
	Run: func(ctx context.Context) error {
		_, err := db.Unprepared(ctx, `
			ALTER TABLE native_oauth_accounts ADD COLUMN refresh_enabled INTEGER NOT NULL DEFAULT 1;
			ALTER TABLE native_oauth_accounts ADD COLUMN legacy_imported INTEGER NOT NULL DEFAULT 0;
		`)
		return err
	},
}

// importLegacyOAuth copies Bun's Codex and Claude accounts with refresh turned off, because
// Bun still rotates their refresh tokens. Accounts the gateway already refreshes are left
// alone: the snapshot may hold a refresh token that has since been rotated away.
func importLegacyOAuth(ctx context.Context, source *sql.Tx, counts *ImportCounts) error {
	if _, err := db.Exec(ctx, "DELETE FROM native_oauth_accounts WHERE legacy_imported = 1 AND refresh_enabled = 0 AND deleted = 0"); err != nil {
		return err
	}
	rows, err := source.QueryContext(ctx, `
		SELECT id, provider, COALESCE(NULLIF(name, ''), email, id), COALESCE(NULLIF(priority, 0), 999), data
		FROM providerConnections
		WHERE provider IN ('codex', 'claude') AND authType = 'oauth' AND isActive = 1
			AND COALESCE(json_extract(data, '$.providerSpecificData.connectionProxyEnabled'), 0) = 0
			AND COALESCE(json_extract(data, '$.providerSpecificData.proxyPoolId'), '') = ''`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, provider, name, raw string
		var priority int
		if err := rows.Scan(&id, &provider, &name, &priority, &raw); err != nil {
			return err
		}
		var data struct {
			AccessToken  string `json:"accessToken"`
			RefreshToken string `json:"refreshToken"`
			ExpiresAt    string `json:"expiresAt"`
			Specific     struct {
				WorkspaceID      string `json:"workspaceId"`
				ChatGPTAccountID string `json:"chatgptAccountId"`
				AccountID        string `json:"accountId"`
			} `json:"providerSpecificData"`
		}
		if json.Unmarshal([]byte(raw), &data) != nil {
			continue
		}
		expires, err := time.Parse(time.RFC3339, data.ExpiresAt)
		credentials := OAuthCredentials{AccessToken: data.AccessToken, RefreshToken: data.RefreshToken}
		if provider == "codex" {
			for _, candidate := range []string{data.Specific.WorkspaceID, data.Specific.ChatGPTAccountID, data.Specific.AccountID} {
				if candidate != "" {
					credentials.AccountID = candidate
					break
				}
			}
		}
		if err != nil || data.AccessToken == "" || data.RefreshToken == "" ||
			strings.ContainsAny(data.AccessToken+credentials.AccountID, "\r\n") {
			continue
		}
		encrypted, err := crypt.Encrypt(ctx, credentials)
		if err != nil {
			return fmt.Errorf("encrypt OAuth account: %w", err)
		}
		result, err := db.Exec(ctx, `INSERT INTO native_oauth_accounts
			(id, provider, name, priority, credentials, expires_at, refresh_enabled, legacy_imported)
			VALUES (?, ?, ?, ?, ?, ?, 0, 1) ON CONFLICT(id) DO NOTHING`,
			id, provider, name, priority, encrypted, expires.Unix())
		if err != nil {
			return err
		}
		inserted, err := result.RowsAffected()
		if err != nil {
			return err
		}
		counts.OAuthAccounts += int(inserted)
	}
	return rows.Err()
}

// TakeOverOAuthRefresh makes the gateway the refresh owner of every imported account.
func TakeOverOAuthRefresh(ctx context.Context) (int64, error) {
	result, err := db.Exec(ctx, "UPDATE native_oauth_accounts SET refresh_enabled = 1 WHERE refresh_enabled = 0 AND deleted = 0")
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
