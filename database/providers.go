package database

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"

	"go.laravel.com/db"
)

var providerRoutingMigration = db.Migration{
	Name: "0004_import_custom_provider_routing",
	Run: func(ctx context.Context) error {
		_, err := db.Unprepared(ctx, `
			CREATE TABLE imported_provider_nodes (
				id TEXT PRIMARY KEY, prefix TEXT NOT NULL, protocol TEXT NOT NULL
			);
			CREATE INDEX imported_provider_nodes_prefix ON imported_provider_nodes(prefix);
			CREATE TABLE imported_provider_accounts (
				id TEXT PRIMARY KEY, provider_id TEXT NOT NULL REFERENCES imported_provider_nodes(id),
				name TEXT NOT NULL, base_url TEXT NOT NULL, api_key TEXT NOT NULL,
				priority INTEGER NOT NULL, enabled_models TEXT NOT NULL
			);
			CREATE INDEX imported_provider_accounts_order ON imported_provider_accounts(provider_id, priority, id);
			CREATE TABLE imported_model_aliases (
				alias TEXT PRIMARY KEY, target TEXT NOT NULL
			);
			CREATE TABLE imported_combo_names (name TEXT PRIMARY KEY);
		`)
		return err
	},
}

type ProviderNode struct {
	ID, Protocol string
}

type ProviderAccount struct {
	ID, Name      string
	BaseURL       string `db:"base_url"`
	APIKey        string `db:"api_key"`
	EnabledModels string `db:"enabled_models"`
}

func ImportedModelAlias(ctx context.Context, model string) (string, error) {
	target, err := db.SelectOne[string](ctx, "SELECT target FROM imported_model_aliases WHERE alias = ?", model)
	if db.IsNotFound(err) {
		return model, nil
	}
	return target, err
}

func ImportedProvider(ctx context.Context, prefix string) (ProviderNode, []ProviderAccount, error) {
	node, err := db.SelectOne[ProviderNode](ctx, `
		SELECT id, protocol FROM imported_provider_nodes WHERE id = ? OR prefix = ?
		ORDER BY CASE WHEN id = ? THEN 0 ELSE 1 END, id LIMIT 1`, prefix, prefix, prefix)
	if db.IsNotFound(err) {
		return ProviderNode{}, nil, nil
	}
	if err != nil {
		return ProviderNode{}, nil, err
	}
	accounts, err := db.Select[ProviderAccount](ctx, `
		SELECT id, name, base_url, api_key, enabled_models FROM imported_provider_accounts
		WHERE provider_id = ? AND is_active = 1 ORDER BY priority, id`, node.ID)
	return node, accounts, err
}

func ProviderURL(raw string) (*url.URL, error) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Hostname() == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") ||
		parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
		return nil, fmt.Errorf("provider base URL must use HTTP or HTTPS without credentials, query, or fragment")
	}
	return parsed, nil
}

func importProviderRouting(ctx context.Context, source *sql.Tx, counts *ImportCounts) error {
	if _, err := db.Unprepared(ctx, `
		DELETE FROM imported_provider_accounts WHERE legacy_imported = 1;
		DELETE FROM imported_provider_nodes WHERE legacy_imported = 1
			AND id NOT IN (SELECT provider_id FROM imported_provider_accounts);
		DELETE FROM imported_model_aliases;
	`); err != nil {
		return err
	}
	if err := importProviderNodes(ctx, source); err != nil {
		return err
	}
	if err := importProviderAccounts(ctx, source, counts); err != nil {
		return err
	}
	rows, err := source.QueryContext(ctx, `SELECT key, json_extract(value, '$') FROM kv
			WHERE scope = 'modelAliases' AND
				CASE WHEN json_valid(value) THEN json_type(value) = 'text' ELSE 0 END`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var name, target string
		if err := rows.Scan(&name, &target); err != nil {
			return err
		}
		if _, err := db.Exec(ctx, "INSERT INTO imported_model_aliases (alias, target) VALUES (?, ?)", name, target); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if err := importModelCatalog(ctx, source); err != nil {
		return err
	}
	if err := importSaverSettings(ctx, source); err != nil {
		return err
	}
	return importCombos(ctx, source, counts)
}

func importProviderNodes(ctx context.Context, source *sql.Tx) error {
	rows, err := source.QueryContext(ctx, `
		SELECT id, COALESCE(name, ''), COALESCE(json_extract(data, '$.prefix'), ''),
			CASE WHEN type='anthropic-compatible' THEN 'messages' WHEN type='custom-embedding' THEN 'embeddings'
				WHEN json_extract(data, '$.apiType')='responses' THEN 'responses' ELSE 'chat/completions' END,
			COALESCE(json_extract(data, '$.baseUrl'), '')
		FROM providerNodes WHERE type IN ('openai-compatible', 'anthropic-compatible', 'custom-embedding')`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, name, prefix, protocol, base string
		if err := rows.Scan(&id, &name, &prefix, &protocol, &base); err != nil {
			return err
		}
		if _, err := db.Exec(ctx, `INSERT INTO imported_provider_nodes (id, name, prefix, protocol, base_url) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET name = excluded.name, prefix = excluded.prefix,
				protocol = excluded.protocol, base_url = excluded.base_url`, id, name, prefix, protocol, base); err != nil {
			return err
		}
	}
	return rows.Err()
}

func importProviderAccounts(ctx context.Context, source *sql.Tx, counts *ImportCounts) error {
	rows, err := source.QueryContext(ctx, `
		SELECT c.id, c.provider, COALESCE(NULLIF(c.name, ''), c.email, c.id),
			COALESCE(NULLIF(json_extract(c.data, '$.providerSpecificData.baseUrl'), ''), json_extract(n.data, '$.baseUrl'), ''),
			COALESCE(json_extract(c.data, '$.apiKey'), ''), COALESCE(NULLIF(c.priority, 0), 999),
			COALESCE(json_extract(c.data, '$.providerSpecificData.enabledModels'), '[]')
		FROM providerConnections c JOIN providerNodes n ON n.id = c.provider
		WHERE c.isActive=1
			-- Bun labels some key-only accounts "oauth". Real OAuth accounts carry tokens and are imported separately.
			AND COALESCE(json_extract(c.data, '$.accessToken'), '') = ''
			AND COALESCE(json_extract(c.data, '$.refreshToken'), '') = ''
			AND n.type IN ('openai-compatible', 'anthropic-compatible', 'custom-embedding')
			AND COALESCE(json_extract(c.data, '$.providerSpecificData.connectionProxyEnabled'), 0) = 0
			AND COALESCE(json_extract(c.data, '$.providerSpecificData.proxyPoolId'), '') = ''`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, node, name, base, key, models string
		var priority int
		if err := rows.Scan(&id, &node, &name, &base, &key, &priority, &models); err != nil {
			return err
		}
		if _, err := ProviderURL(base); err != nil || key == "" {
			continue
		}
		clean, err := cleanModels([]byte(models))
		if err != nil {
			return fmt.Errorf("invalid enabled model list for custom provider account")
		}
		models = "[]"
		if normalized, ok := clean.(string); ok {
			models = normalized
		}
		if _, err := db.Exec(ctx, `INSERT INTO imported_provider_accounts
			(id, provider_id, name, base_url, api_key, priority, enabled_models)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, id, node, name, base, key, priority, models); err != nil {
			return err
		}
		counts.ProviderAccounts++
	}
	return rows.Err()
}
