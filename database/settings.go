package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"

	"go.laravel.com/db"

	"irengrouter/gateway/tokensaver"
)

var comboSettingKeys = []string{"comboStrategy", "comboStickyRoundRobinLimit", "comboStrategies"}

type SaverSettings struct {
	RTKEnabled      bool   `json:"rtkEnabled"`
	CavemanEnabled  bool   `json:"cavemanEnabled"`
	CavemanLevel    string `json:"cavemanLevel"`
	PonytailEnabled bool   `json:"ponytailEnabled"`
	PonytailLevel   string `json:"ponytailLevel"`
}

var saverLevels = map[string][]string{
	"cavemanLevel":  {"lite", "full", "ultra", "wenyan-lite", "wenyan", "wenyan-ultra"},
	"ponytailLevel": {"lite", "full", "ultra"},
}

var saverSettingKeys = []string{"rtkEnabled", "cavemanEnabled", "cavemanLevel", "ponytailEnabled", "ponytailLevel"}

func (settings *SaverSettings) set(key string, value json.RawMessage) error {
	fields := map[string]any{
		"rtkEnabled": &settings.RTKEnabled, "cavemanEnabled": &settings.CavemanEnabled,
		"cavemanLevel": &settings.CavemanLevel, "ponytailEnabled": &settings.PonytailEnabled,
		"ponytailLevel": &settings.PonytailLevel,
	}
	if string(value) == "null" || json.Unmarshal(value, fields[key]) != nil {
		return ErrInvalidSetting
	}
	if levels := saverLevels[key]; levels != nil && !slices.Contains(levels, *fields[key].(*string)) {
		return ErrInvalidSetting
	}
	return nil
}

func (settings SaverSettings) Options() tokensaver.Options {
	options := tokensaver.Options{RTK: settings.RTKEnabled}
	if settings.CavemanEnabled {
		options.CavemanLevel = settings.CavemanLevel
	}
	if settings.PonytailEnabled {
		options.PonytailLevel = settings.PonytailLevel
	}
	return options
}

// ReadSaverSettings starts from Bun's defaults.
func ReadSaverSettings(ctx context.Context) (SaverSettings, error) {
	settings := SaverSettings{RTKEnabled: true, CavemanLevel: "full", PonytailLevel: "full"}
	rows, err := db.Select[struct{ Key, Value string }](ctx, "SELECT key, value FROM gateway_settings")
	if err != nil {
		return settings, err
	}
	for _, row := range rows {
		if slices.Contains(saverSettingKeys, row.Key) {
			if err := settings.set(row.Key, json.RawMessage(row.Value)); err != nil {
				return settings, fmt.Errorf("stored setting %s: %w", row.Key, err)
			}
		}
	}
	return settings, nil
}

// SupportsSetting reports whether the gateway can apply the named dashboard setting.
func SupportsSetting(key string) bool {
	return key == quotaVisibilityKey || slices.Contains(comboSettingKeys, key) || slices.Contains(saverSettingKeys, key)
}

// UpdateSettings saves all of the given settings, or none of them if any is invalid.
func UpdateSettings(ctx context.Context, updates map[string]json.RawMessage) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		combos := map[string]json.RawMessage{}
		for key, value := range updates {
			if key == quotaVisibilityKey {
				var visibility map[string]any
				if json.Unmarshal(value, &visibility) != nil || visibility == nil {
					return ErrInvalidSetting
				}
				if err := saveSetting(ctx, key, string(value)); err != nil {
					return err
				}
				continue
			}
			if !slices.Contains(saverSettingKeys, key) {
				combos[key] = value
				continue
			}
			var settings SaverSettings
			if err := settings.set(key, value); err != nil {
				return err
			}
			if err := saveSetting(ctx, key, string(value)); err != nil {
				return err
			}
		}
		return UpdateComboSettings(ctx, combos)
	})
}

func importSaverSettings(ctx context.Context, source *sql.Tx) error {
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
	if value, ok := snapshot[quotaVisibilityKey]; ok {
		if err := saveSetting(ctx, quotaVisibilityKey, string(value)); err != nil {
			return err
		}
	}
	// A value the snapshot does not set, or one that is unusable, falls back to the default.
	for _, key := range saverSettingKeys {
		if _, err := db.Exec(ctx, "DELETE FROM gateway_settings WHERE key = ?", key); err != nil {
			return err
		}
		var settings SaverSettings
		if value, ok := snapshot[key]; ok && settings.set(key, value) == nil {
			if err := saveSetting(ctx, key, string(value)); err != nil {
				return err
			}
		}
	}
	return nil
}

// quotaVisibilityKey remembers which quota rows the dashboard hides.
const quotaVisibilityKey = "quotaVisibility"

func QuotaVisibility(ctx context.Context) (json.RawMessage, error) {
	value, err := db.SelectOne[string](ctx, "SELECT value FROM gateway_settings WHERE key = ?", quotaVisibilityKey)
	if db.IsNotFound(err) {
		return json.RawMessage("{}"), nil
	}
	return json.RawMessage(value), err
}
