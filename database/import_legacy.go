package database

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	"go.laravel.com/db"
	"golang.org/x/crypto/bcrypt"
)

var legacyImportMigration = db.Migration{
	Name: "0003_add_legacy_import_fields",
	Run: func(ctx context.Context) error {
		_, err := db.Unprepared(ctx, `
			ALTER TABLE api_keys ADD COLUMN legacy_imported INTEGER NOT NULL DEFAULT 0;
			ALTER TABLE gateway_usage ADD COLUMN legacy_id INTEGER;
			ALTER TABLE gateway_usage ADD COLUMN account_id TEXT NOT NULL DEFAULT '';
			ALTER TABLE gateway_usage ADD COLUMN account_name TEXT NOT NULL DEFAULT '';
			ALTER TABLE gateway_usage ADD COLUMN cost REAL NOT NULL DEFAULT 0;
			CREATE UNIQUE INDEX gateway_usage_legacy_idx ON gateway_usage(legacy_id);
			CREATE TABLE legacy_dashboard_auth (
				id INTEGER PRIMARY KEY CHECK (id = 1),
				password_hash TEXT NOT NULL
			);
		`)
		return err
	},
}

type ImportCounts struct {
	Keys, Usage, ProviderAccounts, Combos, OAuthAccounts int
}

func ImportLegacy(ctx context.Context, snapshot string) (ImportCounts, error) {
	path, err := filepath.Abs(snapshot)
	if err != nil {
		return ImportCounts{}, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return ImportCounts{}, err
	}
	if !info.Mode().IsRegular() {
		return ImportCounts{}, fmt.Errorf("legacy snapshot must be a regular SQLite file")
	}
	target, err := db.SelectOne[struct{ File string }](ctx, "SELECT file FROM pragma_database_list WHERE name = 'main'")
	if err != nil {
		return ImportCounts{}, fmt.Errorf("resolve target database: %w", err)
	}
	if target.File != "" {
		if targetInfo, err := os.Stat(target.File); err != nil {
			return ImportCounts{}, fmt.Errorf("inspect target database: %w", err)
		} else if os.SameFile(info, targetInfo) {
			return ImportCounts{}, fmt.Errorf("legacy snapshot and gateway database must be separate files")
		}
	}
	dsn := url.URL{Scheme: "file", Path: filepath.ToSlash(path), RawQuery: "mode=ro"}
	source, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return ImportCounts{}, err
	}
	defer source.Close()
	read, err := source.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return ImportCounts{}, fmt.Errorf("open read-only legacy snapshot: %w", err)
	}
	defer read.Rollback()
	return db.TransactionValue(ctx, func(ctx context.Context) (ImportCounts, error) {
		keys, err := importLegacyKeys(ctx, read)
		if err != nil {
			return ImportCounts{}, fmt.Errorf("import API keys: %w", err)
		}
		usage, err := importLegacyUsage(ctx, read)
		if err != nil {
			return ImportCounts{}, fmt.Errorf("import usage history: %w", err)
		}
		if err := importLegacyDashboardPassword(ctx, read); err != nil {
			return ImportCounts{}, fmt.Errorf("import dashboard password: %w", err)
		}
		counts := ImportCounts{Keys: keys, Usage: usage}
		if err := importProviderRouting(ctx, read, &counts); err != nil {
			return ImportCounts{}, fmt.Errorf("import provider routing: %w", err)
		}
		if err := importLegacyOAuth(ctx, read, &counts); err != nil {
			return ImportCounts{}, fmt.Errorf("import OAuth accounts: %w", err)
		}
		return counts, nil
	})
}

func importLegacyDashboardPassword(ctx context.Context, source *sql.Tx) error {
	var hash string
	err := source.QueryRowContext(ctx, `
		SELECT COALESCE(json_extract(data, '$.password'), '') FROM settings WHERE id = 1`).Scan(&hash)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	if hash != "" {
		cost, err := bcrypt.Cost([]byte(hash))
		if err != nil || cost < bcrypt.MinCost || cost > 16 {
			return fmt.Errorf("unsupported legacy password hash")
		}
	}
	_, err = db.Exec(ctx, `INSERT INTO legacy_dashboard_auth (id, password_hash)
		VALUES (1, ?) ON CONFLICT(id) DO UPDATE SET password_hash = excluded.password_hash`, hash)
	return err
}

func LegacyDashboardPassword(ctx context.Context) (string, error) {
	hash, err := db.SelectOne[string](ctx, "SELECT password_hash FROM legacy_dashboard_auth WHERE id = 1")
	if db.IsNotFound(err) {
		return "", nil
	}
	return hash, err
}

func importLegacyKeys(ctx context.Context, source *sql.Tx) (int, error) {
	rows, err := source.QueryContext(ctx, `
		SELECT id, key, COALESCE(name, ''), COALESCE(isActive, 0), createdAt, models, COALESCE(endpointScope, 'all')
		FROM apiKeys`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	// Re-importing an authoritative snapshot also revokes legacy keys deleted on Bun.
	if _, err := db.Exec(ctx, "UPDATE api_keys SET is_active = 0 WHERE legacy_imported = 1"); err != nil {
		return 0, err
	}
	count := 0
	for rows.Next() {
		var key Key
		if err := rows.Scan(&key.ID, &key.Key, &key.Name, &key.IsActive, &key.CreatedAt, &key.ModelsJSON, &key.EndpointScope); err != nil {
			return 0, err
		}
		if key.ModelsJSON != nil {
			if _, err := cleanModels([]byte(*key.ModelsJSON)); err != nil {
				return 0, fmt.Errorf("legacy key has invalid model restrictions: %w", err)
			}
		}
		if key.EndpointScope != "" && key.EndpointScope != "all" && key.EndpointScope != "openai" && key.EndpointScope != "anthropic" {
			return 0, fmt.Errorf("legacy key has unsupported endpoint scope")
		}
		result, err := db.Exec(ctx, `
			INSERT INTO api_keys (id, key, name, is_active, created_at, models, endpoint_scope, legacy_imported)
			VALUES (?, ?, ?, ?, ?, ?, ?, 1)
			ON CONFLICT(id) DO UPDATE SET
				key = excluded.key, name = excluded.name, is_active = excluded.is_active,
				created_at = excluded.created_at, models = excluded.models, endpoint_scope = excluded.endpoint_scope
			WHERE api_keys.legacy_imported = 1`,
			key.ID, key.Key, key.Name, key.IsActive, key.CreatedAt, key.ModelsJSON, scope(&key.EndpointScope))
		if err != nil {
			return 0, err
		}
		if changed, err := result.RowsAffected(); err != nil || changed != 1 {
			return 0, fmt.Errorf("legacy key conflicts with a gateway-native key")
		}
		count++
	}
	return count, rows.Err()
}

func importLegacyUsage(ctx context.Context, source *sql.Tx) (int, error) {
	var clientIPColumn int
	if err := source.QueryRowContext(ctx, "SELECT COUNT(*) FROM pragma_table_info('usageHistory') WHERE name = 'clientIp'").Scan(&clientIPColumn); err != nil {
		return 0, err
	}
	clientIP := "''"
	if clientIPColumn > 0 {
		clientIP = "COALESCE(u.clientIp, '')"
	}
	rows, err := source.QueryContext(ctx, `
		WITH history AS (
			SELECT *, CASE WHEN json_valid(tokens) THEN tokens ELSE '{}' END AS safe_tokens FROM usageHistory
		)
		SELECT u.id, STRFTIME('%Y-%m-%dT%H:%M:%fZ', u.timestamp),
			COALESCE(u.provider, ''), COALESCE(u.model, ''), COALESCE(u.endpoint, ''), `+clientIP+`,
			COALESCE(k.id, ''), COALESCE(k.name, ''), COALESCE(u.apiKey, ''),
			COALESCE(u.connectionId, ''), COALESCE(NULLIF(p.name, ''), NULLIF(p.email, ''), u.connectionId, ''),
			CASE COALESCE(LOWER(u.status), 'ok') WHEN 'success' THEN 'ok' ELSE COALESCE(LOWER(u.status), 'ok') END,
			COALESCE(NULLIF(u.promptTokens, 0), json_extract(u.safe_tokens, '$.prompt_tokens'), json_extract(u.safe_tokens, '$.input_tokens'), 0),
			COALESCE(NULLIF(u.completionTokens, 0), json_extract(u.safe_tokens, '$.completion_tokens'), json_extract(u.safe_tokens, '$.output_tokens'), 0),
			COALESCE(json_extract(u.safe_tokens, '$.cached_tokens'), json_extract(u.safe_tokens, '$.cache_read_input_tokens'), 0),
			COALESCE(u.cost, 0)
		FROM history u
		LEFT JOIN apiKeys k ON k.key = u.apiKey
		LEFT JOIN providerConnections p ON p.id = u.connectionId
		ORDER BY u.id`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var entry UsageEntry
		var accountID, accountName, historicalToken string
		if err := rows.Scan(&entry.ID, &entry.Timestamp, &entry.Provider, &entry.Model, &entry.Endpoint, &entry.ClientIP,
			&entry.APIKeyID, &entry.APIKeyName, &historicalToken, &accountID, &accountName,
			&entry.Status, &entry.PromptTokens, &entry.CompletionTokens, &entry.CachedTokens, &entry.Cost); err != nil {
			return 0, err
		}
		if entry.APIKeyID == "" && historicalToken != "" {
			entry.APIKeyID = fmt.Sprintf("legacy:%x", sha256.Sum256([]byte(historicalToken)))
			entry.APIKeyName = "Deleted API key"
		}
		_, err := db.Exec(ctx, `
			INSERT INTO gateway_usage
				(legacy_id, timestamp, provider, model, endpoint, client_ip, api_key_id, api_key_name,
				 account_id, account_name, status, duration_ms, prompt_tokens, completion_tokens, cached_tokens, cost)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?)
			ON CONFLICT(legacy_id) DO UPDATE SET
				timestamp = excluded.timestamp, provider = excluded.provider, model = excluded.model,
				endpoint = excluded.endpoint, client_ip = excluded.client_ip, api_key_id = excluded.api_key_id,
				api_key_name = excluded.api_key_name, account_id = excluded.account_id, account_name = excluded.account_name,
				status = excluded.status, prompt_tokens = excluded.prompt_tokens, completion_tokens = excluded.completion_tokens,
				cached_tokens = excluded.cached_tokens, cost = excluded.cost`,
			entry.ID, entry.Timestamp, entry.Provider, entry.Model, entry.Endpoint, entry.ClientIP, entry.APIKeyID,
			entry.APIKeyName, accountID, accountName, entry.Status, entry.PromptTokens, entry.CompletionTokens, entry.CachedTokens, entry.Cost)
		if err != nil {
			return 0, err
		}
		count++
	}
	return count, rows.Err()
}
