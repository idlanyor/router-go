package database

import (
	"context"
	"database/sql"
	"encoding/json"

	"go.laravel.com/db"
)

var modelCatalogMigration = db.Migration{
	Name: "0008_import_model_catalog",
	Run: func(ctx context.Context) error {
		_, err := db.Unprepared(ctx, `
			ALTER TABLE imported_provider_nodes ADD COLUMN name TEXT NOT NULL DEFAULT '';
			CREATE TABLE imported_model_catalog (
				scope TEXT NOT NULL, key TEXT NOT NULL, value TEXT NOT NULL, PRIMARY KEY (scope, key)
			);
		`)
		return err
	},
}

// Connection describes a routable account to the dashboard. It must never carry credentials.
type Connection struct {
	ID                   string         `json:"id"`
	Provider             string         `json:"provider"`
	Name                 string         `json:"name"`
	AuthType             string         `json:"authType"`
	Priority             int            `json:"priority"`
	IsActive             bool           `json:"isActive"`
	ProviderSpecificData map[string]any `json:"providerSpecificData,omitempty"`
	TestStatus           string         `json:"testStatus,omitempty" db:"-"`
	ErrorCode            int            `json:"errorCode,omitempty" db:"-"`
	LastErrorAt          string         `json:"lastErrorAt,omitempty" db:"-"`
}

type Node struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Name    string `json:"name"`
	Prefix  string `json:"prefix"`
	APIType string `json:"apiType,omitempty"`
	BaseURL string `json:"baseUrl"`
}

// ListConnections returns the imported API-key accounts plus the OAuth accounts of the given providers.
func ListConnections(ctx context.Context, oauthProviders []string) ([]Connection, error) {
	accounts, err := db.Select[struct {
		ID, Name, Prefix string
		ProviderID       string `db:"provider_id"`
		Priority         int
		EnabledModels    string `db:"enabled_models"`
		IsActive         bool   `db:"is_active"`
	}](ctx, `SELECT a.id, a.name, a.provider_id, a.priority, a.enabled_models, a.is_active, n.prefix
		FROM imported_provider_accounts a JOIN imported_provider_nodes n ON n.id = a.provider_id
		ORDER BY a.provider_id, a.priority, a.id`)
	if err != nil {
		return nil, err
	}
	connections := []Connection{}
	for _, account := range accounts {
		models := []string{}
		if err := json.Unmarshal([]byte(account.EnabledModels), &models); err != nil {
			return nil, err
		}
		connections = append(connections, Connection{
			ID: account.ID, Provider: account.ProviderID, Name: account.Name, AuthType: "apikey",
			Priority: account.Priority, IsActive: account.IsActive,
			ProviderSpecificData: map[string]any{"prefix": account.Prefix, "enabledModels": models},
		})
	}
	for _, provider := range oauthProviders {
		accounts, err := db.Select[Connection](ctx, `SELECT `+oauthConnectionFields+` FROM native_oauth_accounts
			WHERE provider = ? AND deleted = 0 ORDER BY priority, id`, provider)
		if err != nil {
			return nil, err
		}
		connections = append(connections, accounts...)
	}
	return connections, addHealth(ctx, connections)
}

func ListNodes(ctx context.Context) ([]Node, error) {
	rows, err := db.Select[struct {
		ID, Name, Prefix, Protocol string
		BaseURL                    string `db:"base_url"`
	}](ctx, "SELECT id, name, prefix, protocol, base_url FROM imported_provider_nodes ORDER BY id")
	if err != nil {
		return nil, err
	}
	nodes := []Node{}
	for _, row := range rows {
		node := Node{ID: row.ID, Name: row.Name, Prefix: row.Prefix, BaseURL: row.BaseURL, Type: "openai-compatible", APIType: "chat"}
		switch row.Protocol {
		case "messages":
			node.Type, node.APIType = "anthropic-compatible", ""
		case "embeddings":
			node.Type, node.APIType = "custom-embedding", ""
		case "responses":
			node.APIType = "responses"
		}
		if node.Name == "" {
			node.Name = node.Prefix
		}
		nodes = append(nodes, node)
	}
	return nodes, nil
}

func ModelAliases(ctx context.Context) (map[string]string, error) {
	rows, err := db.Select[struct{ Alias, Target string }](ctx, "SELECT alias, target FROM imported_model_aliases")
	aliases := map[string]string{}
	for _, row := range rows {
		aliases[row.Alias] = row.Target
	}
	return aliases, err
}

func CustomModels(ctx context.Context) ([]json.RawMessage, error) {
	rows, err := db.Select[struct{ Value string }](ctx,
		"SELECT value FROM imported_model_catalog WHERE scope = 'customModels' ORDER BY key")
	models := []json.RawMessage{}
	for _, row := range rows {
		models = append(models, json.RawMessage(row.Value))
	}
	return models, err
}

func DisabledModels(ctx context.Context) (map[string]json.RawMessage, error) {
	rows, err := db.Select[struct{ Key, Value string }](ctx,
		"SELECT key, value FROM imported_model_catalog WHERE scope = 'disabledModels'")
	disabled := map[string]json.RawMessage{}
	for _, row := range rows {
		disabled[row.Key] = json.RawMessage(row.Value)
	}
	return disabled, err
}

func importModelCatalog(ctx context.Context, source *sql.Tx) error {
	if _, err := db.Exec(ctx, "DELETE FROM imported_model_catalog"); err != nil {
		return err
	}
	rows, err := source.QueryContext(ctx, `SELECT scope, key, value FROM kv WHERE scope IN ('customModels', 'disabledModels')
		AND CASE WHEN json_valid(value) THEN json_type(value) =
			CASE scope WHEN 'customModels' THEN 'object' ELSE 'array' END ELSE 0 END`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var scope, key, value string
		if err := rows.Scan(&scope, &key, &value); err != nil {
			return err
		}
		if _, err := db.Exec(ctx, "INSERT INTO imported_model_catalog (scope, key, value) VALUES (?, ?, ?)", scope, key, value); err != nil {
			return err
		}
	}
	return rows.Err()
}
