package database

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.laravel.com/db"
)

var ErrInvalidModels = errors.New("models must be an array of strings or null")

var keysMigration = db.Migration{
	Name: "0001_create_api_keys",
	Run: func(ctx context.Context) error {
		_, err := db.Exec(ctx, `CREATE TABLE api_keys (
			id TEXT PRIMARY KEY NOT NULL,
			key TEXT NOT NULL UNIQUE,
			name TEXT NOT NULL,
			is_active INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL,
			models TEXT,
			endpoint_scope TEXT NOT NULL CHECK (endpoint_scope IN ('all', 'openai', 'anthropic'))
		)`)
		return err
	},
}

type Key struct {
	ID            string   `json:"id"`
	Key           string   `json:"key"`
	Name          string   `json:"name"`
	IsActive      bool     `json:"isActive" db:"is_active"`
	CreatedAt     string   `json:"createdAt" db:"created_at"`
	EndpointScope string   `json:"endpointScope" db:"endpoint_scope"`
	Models        []string `json:"models" db:"-"`
	ModelsJSON    *string  `json:"-" db:"models"`
}

type KeyInput struct {
	Name          *string         `json:"name"`
	IsActive      *bool           `json:"isActive"`
	Models        json.RawMessage `json:"models"`
	EndpointScope *string         `json:"endpointScope"`
}

const columns = "id, key, name, is_active, created_at, models, endpoint_scope"

func ListKeys(ctx context.Context) ([]Key, error) {
	keys, err := db.Select[Key](ctx, "SELECT "+columns+" FROM api_keys ORDER BY created_at, id")
	if keys == nil {
		keys = []Key{}
	}
	for i := range keys {
		keys[i] = keys[i].withModels()
	}
	return keys, err
}

func KeyByID(ctx context.Context, id string) (Key, error) {
	key, err := db.SelectOne[Key](ctx, "SELECT "+columns+" FROM api_keys WHERE id = ?", id)
	return key.withModels(), err
}

func KeyByToken(ctx context.Context, token string) (Key, error) {
	key, err := db.SelectOne[Key](ctx, "SELECT "+columns+" FROM api_keys WHERE key = ?", token)
	return key.withModels(), err
}

func CreateKey(ctx context.Context, input KeyInput) (Key, error) {
	models, err := cleanModels(input.Models)
	if err != nil {
		return Key{}, err
	}
	id := uuid.NewString()
	token := "sk-ir-" + strings.ToLower(rand.Text())
	key, err := db.SelectOne[Key](ctx, `INSERT INTO api_keys
		(id, key, name, is_active, created_at, models, endpoint_scope) VALUES (?, ?, ?, 1, ?, ?, ?)
		RETURNING `+columns, id, token, strings.TrimSpace(*input.Name),
		time.Now().UTC().Format("2006-01-02T15:04:05.000Z"), models, scope(input.EndpointScope))
	return key.withModels(), err
}

func UpdateKey(ctx context.Context, id string, input KeyInput) (Key, error) {
	models, err := cleanModels(input.Models)
	if err != nil {
		return Key{}, err
	}
	key, err := db.SelectOne[Key](ctx, `UPDATE api_keys SET
		name = coalesce(trim(?), name),
		is_active = coalesce(?, is_active),
		models = CASE WHEN ? THEN ? ELSE models END,
		endpoint_scope = CASE WHEN ? THEN ? ELSE endpoint_scope END
		WHERE id = ? RETURNING `+columns,
		input.Name, input.IsActive, input.Models != nil, models, input.EndpointScope != nil, scope(input.EndpointScope), id)
	return key.withModels(), err
}

func DeleteKey(ctx context.Context, id string) (bool, error) {
	result, err := db.Exec(ctx, "DELETE FROM api_keys WHERE id = ?", id)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count > 0, err
}

func (key Key) withModels() Key {
	if key.ModelsJSON != nil {
		_ = json.Unmarshal([]byte(*key.ModelsJSON), &key.Models)
	}
	return key
}

func (key Key) AllowsModel(model string) bool {
	if len(key.Models) == 0 {
		return true
	}
	normalize := func(value string) string {
		return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(value)), "[1m]")
	}
	requested := normalize(model)
	_, unqualified, qualified := strings.Cut(requested, "/")
	if !qualified {
		unqualified = requested
	}
	return slices.ContainsFunc(key.Models, func(candidate string) bool {
		allowed := normalize(candidate)
		return allowed == requested || allowed == unqualified ||
			strings.HasSuffix(allowed, "/"+unqualified) || strings.HasSuffix(requested, "/"+allowed)
	})
}

func cleanModels(raw json.RawMessage) (any, error) {
	var input []string
	if raw == nil {
		return nil, nil
	}
	if err := json.Unmarshal(raw, &input); err != nil {
		return nil, ErrInvalidModels
	}
	for i := range input {
		input[i] = strings.TrimSpace(input[i])
	}
	input = slices.DeleteFunc(input, func(s string) bool { return s == "" })
	if len(input) == 0 {
		return nil, nil
	}
	output, err := json.Marshal(input)
	return string(output), err
}

func scope(value *string) string {
	if value != nil && (*value == "openai" || *value == "anthropic") {
		return *value
	}
	return "all"
}
