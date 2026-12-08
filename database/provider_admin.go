package database

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/google/uuid"
	"go.laravel.com/db"
)

var providerAdminMigration = db.Migration{
	Name: "0013_manage_api_key_providers",
	Run: func(ctx context.Context) error {
		_, err := db.Unprepared(ctx, `
			ALTER TABLE imported_provider_nodes ADD COLUMN base_url TEXT NOT NULL DEFAULT '';
			ALTER TABLE imported_provider_nodes ADD COLUMN legacy_imported INTEGER NOT NULL DEFAULT 1;
			ALTER TABLE imported_provider_accounts ADD COLUMN is_active INTEGER NOT NULL DEFAULT 1;
			ALTER TABLE imported_provider_accounts ADD COLUMN legacy_imported INTEGER NOT NULL DEFAULT 1;
			UPDATE imported_provider_nodes SET base_url = COALESCE((SELECT base_url FROM imported_provider_accounts
				WHERE provider_id = imported_provider_nodes.id ORDER BY priority, id LIMIT 1), '');
		`)
		return err
	},
}

var (
	ErrProviderName    = errors.New("Name and Prefix are required")
	ErrProviderPrefix  = errors.New("Prefix is already used or reserved, and cannot contain /")
	ErrProviderType    = errors.New("Invalid OpenAI compatible API type")
	ErrProviderBaseURL = errors.New("Base URL must be an HTTP or HTTPS address without credentials, query, or fragment")
	ErrProviderKey     = errors.New("API Key is required")
	ErrProviderUnknown = errors.New("Only custom providers can be managed by the Go gateway")
)

type NodeInput struct {
	Name    string `json:"name"`
	Prefix  string `json:"prefix"`
	APIType string `json:"apiType"`
	BaseURL string `json:"baseUrl"`
	Type    string `json:"type"`
}

// ProviderBaseURL trims the endpoint path people often paste along with the base URL.
func ProviderBaseURL(raw, nodeType string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(raw), "/")
	switch nodeType {
	case "anthropic-compatible":
		base = strings.TrimSuffix(base, "/messages")
	case "custom-embedding":
		base = strings.TrimSuffix(base, "/embeddings")
	}
	if base == "" {
		base = "https://api.openai.com/v1"
		if nodeType == "anthropic-compatible" {
			base = "https://api.anthropic.com/v1"
		}
	}
	if _, err := ProviderURL(base); err != nil {
		return "", ErrProviderBaseURL
	}
	return base, nil
}

func nodeProtocol(nodeType, apiType string) (string, error) {
	switch nodeType {
	case "anthropic-compatible":
		return "messages", nil
	case "custom-embedding":
		return "embeddings", nil
	case "openai-compatible":
		switch apiType {
		case "chat":
			return "chat/completions", nil
		case "responses":
			return "responses", nil
		}
	}
	return "", ErrProviderType
}

func checkPrefix(ctx context.Context, prefix, id string) error {
	if prefix == "" {
		return ErrProviderName
	}
	if strings.Contains(prefix, "/") || slices.Contains([]string{"cx", "codex", "cc", "claude"}, prefix) {
		return ErrProviderPrefix
	}
	taken, err := db.SelectOne[int](ctx, "SELECT count(*) FROM imported_provider_nodes WHERE (prefix = ? OR id = ?) AND id <> ?", prefix, prefix, id)
	if err == nil && taken > 0 {
		return ErrProviderPrefix
	}
	return err
}

func NodeByID(ctx context.Context, id string) (Node, error) {
	nodes, err := ListNodes(ctx)
	if err != nil {
		return Node{}, err
	}
	index := slices.IndexFunc(nodes, func(node Node) bool { return node.ID == id })
	if index < 0 {
		return Node{}, &db.NotFoundError{}
	}
	return nodes[index], nil
}

func CreateNode(ctx context.Context, input NodeInput) (Node, error) {
	if input.Type == "" {
		input.Type = "openai-compatible"
	}
	name, prefix := strings.TrimSpace(input.Name), strings.TrimSpace(input.Prefix)
	if name == "" {
		return Node{}, ErrProviderName
	}
	protocol, err := nodeProtocol(input.Type, input.APIType)
	if err != nil {
		return Node{}, err
	}
	base, err := ProviderBaseURL(input.BaseURL, input.Type)
	if err != nil {
		return Node{}, err
	}
	id := input.Type + "-"
	if input.Type == "openai-compatible" {
		id += input.APIType + "-"
	}
	id += uuid.NewString()
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if err := checkPrefix(ctx, prefix, id); err != nil {
			return err
		}
		_, err := db.Exec(ctx, `INSERT INTO imported_provider_nodes (id, name, prefix, protocol, base_url, legacy_imported)
			VALUES (?, ?, ?, ?, ?, 0)`, id, name, prefix, protocol, base)
		return err
	})
	if err != nil {
		return Node{}, err
	}
	return NodeByID(ctx, id)
}

// UpdateNode also moves the node's accounts to its new base URL.
func UpdateNode(ctx context.Context, id string, input NodeInput) (Node, error) {
	err := db.Transaction(ctx, func(ctx context.Context) error {
		node, err := NodeByID(ctx, id)
		if err != nil {
			return err
		}
		name, prefix := strings.TrimSpace(input.Name), strings.TrimSpace(input.Prefix)
		if name == "" || prefix == "" {
			return ErrProviderName
		}
		apiType := input.APIType
		if apiType == "" {
			apiType = node.APIType
		}
		protocol, err := nodeProtocol(node.Type, apiType)
		if err != nil {
			return err
		}
		base, err := ProviderBaseURL(input.BaseURL, node.Type)
		if err != nil {
			return err
		}
		if err := checkPrefix(ctx, prefix, id); err != nil {
			return err
		}
		if _, err := db.Exec(ctx, "UPDATE imported_provider_nodes SET name = ?, prefix = ?, protocol = ?, base_url = ? WHERE id = ?",
			name, prefix, protocol, base, id); err != nil {
			return err
		}
		_, err = db.Exec(ctx, "UPDATE imported_provider_accounts SET base_url = ? WHERE provider_id = ?", base, id)
		return err
	})
	if err != nil {
		return Node{}, err
	}
	return NodeByID(ctx, id)
}

func DeleteNode(ctx context.Context, id string) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		if _, err := NodeByID(ctx, id); err != nil {
			return err
		}
		for _, statement := range []string{
			"DELETE FROM account_health WHERE account_id IN (SELECT id FROM imported_provider_accounts WHERE provider_id = ?)",
			"DELETE FROM imported_provider_accounts WHERE provider_id = ?",
			"DELETE FROM imported_provider_nodes WHERE id = ?",
		} {
			if _, err := db.Exec(ctx, statement, id); err != nil {
				return err
			}
		}
		return nil
	})
}

type AccountInput struct {
	Provider             string  `json:"provider"`
	Name                 *string `json:"name"`
	APIKey               string  `json:"apiKey"`
	Priority             *int    `json:"priority"`
	IsActive             *bool   `json:"isActive"`
	ProxyPoolID          *string `json:"proxyPoolId"`
	ProviderSpecificData *struct {
		EnabledModels *[]string `json:"enabledModels"`
	} `json:"providerSpecificData"`
}

func (input AccountInput) models() (any, error) {
	if input.ProviderSpecificData == nil || input.ProviderSpecificData.EnabledModels == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(*input.ProviderSpecificData.EnabledModels)
	if err != nil {
		return nil, err
	}
	cleaned, err := cleanModels(encoded)
	if cleaned == nil {
		cleaned = "[]"
	}
	return cleaned, err
}

// APIKeyConnection returns one API-key account without its key.
func APIKeyConnection(ctx context.Context, id string) (Connection, error) {
	connections, err := ListConnections(ctx, nil)
	if err != nil {
		return Connection{}, err
	}
	index := slices.IndexFunc(connections, func(c Connection) bool { return c.ID == id })
	if index < 0 {
		return Connection{}, &db.NotFoundError{}
	}
	return connections[index], nil
}

// AccountByID includes the key, so its result must never be sent to the dashboard.
func AccountByID(ctx context.Context, id string) (ProviderAccount, error) {
	return db.SelectOne[ProviderAccount](ctx, "SELECT id, name, base_url, api_key, enabled_models FROM imported_provider_accounts WHERE id = ?", id)
}

// SaveAccount adds a key to a custom provider. As in Bun, reusing a name replaces that account's key.
func SaveAccount(ctx context.Context, input AccountInput) (Connection, error) {
	name := ""
	if input.Name != nil {
		name = strings.TrimSpace(*input.Name)
	}
	key := strings.TrimSpace(input.APIKey)
	if key == "" || strings.ContainsAny(key, "\r\n") {
		return Connection{}, ErrProviderKey
	}
	if name == "" {
		return Connection{}, ErrProviderName
	}
	models, err := input.models()
	if err != nil {
		return Connection{}, err
	}
	id := uuid.NewString()
	err = db.Transaction(ctx, func(ctx context.Context) error {
		base, err := db.SelectOne[string](ctx, "SELECT base_url FROM imported_provider_nodes WHERE id = ?", input.Provider)
		if db.IsNotFound(err) {
			return ErrProviderUnknown
		}
		if err != nil {
			return err
		}
		if _, err := ProviderURL(base); err != nil {
			return ErrProviderBaseURL
		}
		existing, err := db.SelectOne[string](ctx, "SELECT id FROM imported_provider_accounts WHERE provider_id = ? AND name = ?", input.Provider, name)
		switch {
		case err == nil:
			id = existing
		case !db.IsNotFound(err):
			return err
		}
		priority := input.Priority
		if priority == nil || *priority < 1 {
			next, err := db.SelectOne[int](ctx, "SELECT COALESCE(MAX(priority), 0) + 1 FROM imported_provider_accounts WHERE provider_id = ?", input.Provider)
			if err != nil {
				return err
			}
			priority = &next
		}
		if models == nil {
			models = "[]"
		}
		if _, err := db.Exec(ctx, `INSERT INTO imported_provider_accounts
			(id, provider_id, name, base_url, api_key, priority, enabled_models, is_active, legacy_imported)
			VALUES (?, ?, ?, ?, ?, ?, ?, 1, 0)
			ON CONFLICT(id) DO UPDATE SET api_key = excluded.api_key, priority = excluded.priority, is_active = 1`,
			id, input.Provider, name, base, key, *priority, models); err != nil {
			return err
		}
		_, err = db.Exec(ctx, "DELETE FROM account_health WHERE account_id = ?", id)
		return err
	})
	if err != nil {
		return Connection{}, err
	}
	return APIKeyConnection(ctx, id)
}

func UpdateAccount(ctx context.Context, id string, input AccountInput) (Connection, error) {
	models, err := input.models()
	if err != nil {
		return Connection{}, err
	}
	key := strings.TrimSpace(input.APIKey)
	if strings.ContainsAny(key, "\r\n") || input.Name != nil && strings.TrimSpace(*input.Name) == "" {
		return Connection{}, ErrProviderName
	}
	err = db.Transaction(ctx, func(ctx context.Context) error {
		result, err := db.Exec(ctx, `UPDATE imported_provider_accounts SET
			name = COALESCE(trim(?), name), priority = COALESCE(?, priority), is_active = COALESCE(?, is_active),
			enabled_models = COALESCE(?, enabled_models), api_key = COALESCE(NULLIF(?, ''), api_key)
			WHERE id = ?`, input.Name, input.Priority, input.IsActive, models, key, id)
		if err != nil {
			return err
		}
		if changed, err := result.RowsAffected(); err != nil || changed == 0 {
			return errors.Join(err, &db.NotFoundError{})
		}
		if key != "" {
			_, err = db.Exec(ctx, "DELETE FROM account_health WHERE account_id = ?", id)
		}
		return err
	})
	if err != nil {
		return Connection{}, err
	}
	return APIKeyConnection(ctx, id)
}

func DeleteAccount(ctx context.Context, id string) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		if _, err := db.Exec(ctx, "DELETE FROM account_health WHERE account_id = ?", id); err != nil {
			return err
		}
		_, err := db.Exec(ctx, "DELETE FROM imported_provider_accounts WHERE id = ?", id)
		return err
	})
}
