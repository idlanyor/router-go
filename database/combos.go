package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.laravel.com/db"
)

var comboRoutingMigration = db.Migration{
	Name: "0005_import_combo_routing",
	Run: func(ctx context.Context) error {
		_, err := db.Unprepared(ctx, `
			ALTER TABLE imported_combo_names ADD COLUMN models TEXT NOT NULL DEFAULT '[]';
			ALTER TABLE imported_combo_names ADD COLUMN strategy TEXT NOT NULL DEFAULT 'unavailable';
			ALTER TABLE imported_combo_names ADD COLUMN sticky_limit INTEGER NOT NULL DEFAULT 1;
		`)
		return err
	},
}

var managedComboMigration = db.Migration{
	Name: "0007_create_managed_combos",
	Run: func(ctx context.Context) error {
		_, err := db.Unprepared(ctx, `
			CREATE TABLE gateway_combos (
				id TEXT PRIMARY KEY, name TEXT NOT NULL UNIQUE, kind TEXT, models TEXT NOT NULL,
				created_at TEXT NOT NULL, updated_at TEXT NOT NULL, legacy_imported INTEGER NOT NULL DEFAULT 0
			);
			CREATE TABLE gateway_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
			INSERT INTO gateway_combos (id, name, models, created_at, updated_at, legacy_imported)
				SELECT lower(hex(randomblob(16))), name, models,
					strftime('%Y-%m-%dT%H:%M:%fZ', 'now'), strftime('%Y-%m-%dT%H:%M:%fZ', 'now'), 1
				FROM imported_combo_names;
			INSERT INTO gateway_settings (key, value)
				SELECT 'comboStrategies', json_group_object(name, json_object('fallbackStrategy', strategy))
				FROM imported_combo_names HAVING count(*) > 0;
			INSERT INTO gateway_settings (key, value)
				SELECT 'comboStickyRoundRobinLimit', CAST(max(sticky_limit) AS TEXT)
				FROM imported_combo_names HAVING count(*) > 0;
			DROP TABLE imported_combo_names;
		`)
		return err
	},
}

var (
	ErrComboNameRequired = errors.New("Name is required")
	ErrComboName         = errors.New("Name can only contain letters, numbers, -, _ and .")
	ErrComboExists       = errors.New("Combo name already exists")
	ErrComboModels       = errors.New("models must be an array of strings")
	ErrInvalidSetting    = errors.New("invalid setting value")
)

var comboNamePattern = regexp.MustCompile(`^[a-zA-Z0-9_.\-]+$`)

type Combo struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Kind       *string  `json:"kind"`
	Models     []string `json:"models" db:"-"`
	ModelsJSON string   `json:"-" db:"models"`
	CreatedAt  string   `json:"createdAt" db:"created_at"`
	UpdatedAt  string   `json:"updatedAt" db:"updated_at"`
}

// ComboInput holds the raw request fields so an update can tell an absent field from a null one.
type ComboInput struct {
	Name, Kind, Models json.RawMessage
}

type ComboSettings struct {
	Strategy    string                     `json:"comboStrategy"`
	StickyLimit int                        `json:"comboStickyRoundRobinLimit"`
	Strategies  map[string]json.RawMessage `json:"comboStrategies"`
}

// ComboRoute is a combo with the strategy that applies to it right now.
type ComboRoute struct {
	Name, Strategy string
	Models         string
	StickyLimit    int
}

const comboColumns = "id, name, kind, models, created_at, updated_at"

func ListCombos(ctx context.Context) ([]Combo, error) {
	combos, err := db.Select[Combo](ctx, "SELECT "+comboColumns+" FROM gateway_combos ORDER BY created_at, id")
	if combos == nil {
		combos = []Combo{}
	}
	for i := range combos {
		combos[i] = combos[i].withModels()
	}
	return combos, err
}

func ComboByID(ctx context.Context, id string) (Combo, error) {
	combo, err := db.SelectOne[Combo](ctx, "SELECT "+comboColumns+" FROM gateway_combos WHERE id = ?", id)
	return combo.withModels(), err
}

func CreateCombo(ctx context.Context, input ComboInput) (Combo, error) {
	var name string
	if json.Unmarshal(input.Name, &name) != nil || name == "" {
		return Combo{}, ErrComboNameRequired
	}
	combo := Combo{ID: uuid.NewString(), ModelsJSON: "[]", CreatedAt: timestamp()}
	combo.UpdatedAt = combo.CreatedAt
	if err := combo.apply(input); err != nil {
		return Combo{}, err
	}
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := comboNameAvailable(ctx, combo.Name, combo.ID); err != nil {
			return err
		}
		_, err := db.Exec(ctx, "INSERT INTO gateway_combos ("+comboColumns+") VALUES (?, ?, ?, ?, ?, ?)",
			combo.ID, combo.Name, combo.Kind, combo.ModelsJSON, combo.CreatedAt, combo.UpdatedAt)
		return err
	})
	return combo.withModels(), err
}

func UpdateCombo(ctx context.Context, id string, input ComboInput) (Combo, error) {
	return db.TransactionValue(ctx, func(ctx context.Context) (Combo, error) {
		combo, err := ComboByID(ctx, id)
		if err != nil {
			return Combo{}, err
		}
		if err := combo.apply(input); err != nil {
			return Combo{}, err
		}
		if err := comboNameAvailable(ctx, combo.Name, id); err != nil {
			return Combo{}, err
		}
		combo.UpdatedAt = timestamp()
		_, err = db.Exec(ctx, "UPDATE gateway_combos SET name = ?, kind = ?, models = ?, updated_at = ? WHERE id = ?",
			combo.Name, combo.Kind, combo.ModelsJSON, combo.UpdatedAt, id)
		return combo.withModels(), err
	})
}

func DeleteCombo(ctx context.Context, id string) (bool, error) {
	result, err := db.Exec(ctx, "DELETE FROM gateway_combos WHERE id = ?", id)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count > 0, err
}

func (combo *Combo) apply(input ComboInput) error {
	if input.Name != nil {
		if json.Unmarshal(input.Name, &combo.Name) != nil || !comboNamePattern.MatchString(combo.Name) {
			return ErrComboName
		}
	}
	if input.Kind != nil {
		var kind *string
		if json.Unmarshal(input.Kind, &kind) != nil {
			return ErrInvalidSetting
		}
		if kind != nil && *kind == "" {
			kind = nil
		}
		combo.Kind = kind
	}
	if input.Models != nil {
		var models []string
		if json.Unmarshal(input.Models, &models) != nil {
			return ErrComboModels
		}
		if models == nil {
			models = []string{}
		}
		encoded, err := json.Marshal(models)
		if err != nil {
			return err
		}
		combo.ModelsJSON = string(encoded)
	}
	return nil
}

func (combo Combo) withModels() Combo {
	if json.Unmarshal([]byte(combo.ModelsJSON), &combo.Models) != nil || combo.Models == nil {
		combo.Models = []string{}
	}
	return combo
}

func comboNameAvailable(ctx context.Context, name, id string) error {
	taken, err := db.SelectOne[int](ctx, "SELECT count(*) FROM gateway_combos WHERE name = ? AND id <> ?", name, id)
	if err == nil && taken > 0 {
		return ErrComboExists
	}
	return err
}

func ReadComboSettings(ctx context.Context) (ComboSettings, error) {
	settings := ComboSettings{Strategy: "fallback", StickyLimit: 1, Strategies: map[string]json.RawMessage{}}
	rows, err := db.Select[struct{ Key, Value string }](ctx, "SELECT key, value FROM gateway_settings")
	if err != nil {
		return settings, err
	}
	for _, row := range rows {
		if !slices.Contains(comboSettingKeys, row.Key) {
			continue
		}
		if err := settings.set(row.Key, json.RawMessage(row.Value)); err != nil {
			return settings, fmt.Errorf("stored setting %s: %w", row.Key, err)
		}
	}
	return settings, nil
}

// UpdateComboSettings saves all of the given settings, or none of them if any is invalid.
func UpdateComboSettings(ctx context.Context, updates map[string]json.RawMessage) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		for key, value := range updates {
			settings := ComboSettings{}
			if err := settings.set(key, value); err != nil {
				return err
			}
			var normalized any = settings.Strategy
			switch key {
			case "comboStickyRoundRobinLimit":
				normalized = settings.StickyLimit
			case "comboStrategies":
				normalized = settings.Strategies
			}
			encoded, err := json.Marshal(normalized)
			if err != nil {
				return err
			}
			if err := saveSetting(ctx, key, string(encoded)); err != nil {
				return err
			}
		}
		return nil
	})
}

func (settings *ComboSettings) set(key string, value json.RawMessage) error {
	switch key {
	case "comboStrategy":
		if json.Unmarshal(value, &settings.Strategy) != nil || settings.Strategy == "" {
			return ErrInvalidSetting
		}
	case "comboStickyRoundRobinLimit":
		// Bun stores this as either a number or a numeric string.
		limit, err := strconv.Atoi(strings.Trim(string(value), `"`))
		if err != nil || limit < 1 {
			return ErrInvalidSetting
		}
		settings.StickyLimit = limit
	case "comboStrategies":
		var strategies map[string]json.RawMessage
		if json.Unmarshal(value, &strategies) != nil || strategies == nil {
			return ErrInvalidSetting
		}
		for _, entry := range strategies {
			var override map[string]any
			if json.Unmarshal(entry, &override) != nil || override == nil {
				return ErrInvalidSetting
			}
		}
		settings.Strategies = strategies
	default:
		return ErrInvalidSetting
	}
	return nil
}

func (settings ComboSettings) strategyFor(name string) string {
	var override struct {
		Strategy string `json:"fallbackStrategy"`
	}
	if json.Unmarshal(settings.Strategies[name], &override) == nil && override.Strategy != "" {
		return override.Strategy
	}
	return settings.Strategy
}

func saveSetting(ctx context.Context, key, value string) error {
	_, err := db.Exec(ctx, `INSERT INTO gateway_settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

func ComboByName(ctx context.Context, name string) (*ComboRoute, error) {
	if strings.Contains(name, "/") {
		return nil, nil
	}
	models, err := db.SelectOne[string](ctx, "SELECT models FROM gateway_combos WHERE name = ?", name)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	settings, err := ReadComboSettings(ctx)
	if err != nil {
		return nil, err
	}
	return &ComboRoute{Name: name, Models: models, Strategy: settings.strategyFor(name), StickyLimit: settings.StickyLimit}, nil
}

// importCombos replaces previously imported combos and their settings with the snapshot's.
// Combos created on the gateway, and their strategy overrides, are kept.
func importCombos(ctx context.Context, source *sql.Tx, counts *ImportCounts) error {
	var raw string
	err := source.QueryRowContext(ctx, "SELECT data FROM settings WHERE id = 1").Scan(&raw)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	snapshot := map[string]json.RawMessage{}
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &snapshot); err != nil {
			return err
		}
	}
	incoming := ComboSettings{Strategy: "fallback", StickyLimit: 1, Strategies: map[string]json.RawMessage{}}
	for _, key := range comboSettingKeys {
		// Unset or unusable values in the snapshot keep the defaults.
		if value, ok := snapshot[key]; ok {
			candidate := incoming
			if candidate.set(key, value) == nil {
				incoming = candidate
			}
		}
	}
	current, err := ReadComboSettings(ctx)
	if err != nil {
		return err
	}
	native, err := db.Select[struct{ Name string }](ctx, "SELECT name FROM gateway_combos WHERE legacy_imported = 0")
	if err != nil {
		return err
	}
	for _, combo := range native {
		delete(incoming.Strategies, combo.Name)
		if override, ok := current.Strategies[combo.Name]; ok {
			incoming.Strategies[combo.Name] = override
		}
	}
	if _, err := db.Exec(ctx, "DELETE FROM gateway_combos WHERE legacy_imported = 1"); err != nil {
		return err
	}
	rows, err := source.QueryContext(ctx, "SELECT id, name, kind, models, createdAt, updatedAt FROM combos")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var combo Combo
		if err := rows.Scan(&combo.ID, &combo.Name, &combo.Kind, &combo.ModelsJSON, &combo.CreatedAt, &combo.UpdatedAt); err != nil {
			return err
		}
		if _, err := db.Exec(ctx, "INSERT INTO gateway_combos ("+comboColumns+", legacy_imported) VALUES (?, ?, ?, ?, ?, ?, 1)",
			combo.ID, combo.Name, combo.Kind, combo.ModelsJSON, combo.CreatedAt, combo.UpdatedAt); err != nil {
			return fmt.Errorf("legacy combo %q conflicts with a gateway-native combo: %w", combo.Name, err)
		}
		counts.Combos++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return UpdateComboSettings(ctx, map[string]json.RawMessage{
		"comboStrategy":              mustJSON(incoming.Strategy),
		"comboStickyRoundRobinLimit": mustJSON(incoming.StickyLimit),
		"comboStrategies":            mustJSON(incoming.Strategies),
	})
}

func mustJSON(value any) json.RawMessage {
	// Only called with strings, ints, and already-validated JSON.
	encoded, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return encoded
}

func timestamp() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
}
