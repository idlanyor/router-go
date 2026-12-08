package database

import (
	"context"
	"encoding/json"
	"slices"

	"go.laravel.com/db"
)

func SetModelAlias(ctx context.Context, alias, model string) error {
	_, err := db.Exec(ctx, `INSERT INTO imported_model_aliases (alias, target) VALUES (?, ?)
		ON CONFLICT(alias) DO UPDATE SET target = excluded.target`, alias, model)
	return err
}

func DeleteModelAlias(ctx context.Context, alias string) error {
	_, err := db.Exec(ctx, "DELETE FROM imported_model_aliases WHERE alias = ?", alias)
	return err
}

func saveCatalog(ctx context.Context, scope, key string, value any) error {
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, `INSERT INTO imported_model_catalog (scope, key, value) VALUES (?, ?, ?)
		ON CONFLICT(scope, key) DO UPDATE SET value = excluded.value`, scope, key, string(encoded))
	return err
}

func deleteCatalog(ctx context.Context, scope, key string) error {
	_, err := db.Exec(ctx, "DELETE FROM imported_model_catalog WHERE scope = ? AND key = ?", scope, key)
	return err
}

func readCatalog(ctx context.Context, scope, key string, into any) error {
	value, err := db.SelectOne[string](ctx, "SELECT value FROM imported_model_catalog WHERE scope = ? AND key = ?", scope, key)
	if db.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(value), into)
}

type CustomModel struct {
	ProviderAlias string          `json:"providerAlias"`
	ID            string          `json:"id"`
	Type          string          `json:"type"`
	Name          string          `json:"name"`
	Caps          map[string]bool `json:"caps,omitempty"`
}

// AddCustomModel reports whether the model is new. Adding it again only updates what is given.
func AddCustomModel(ctx context.Context, model CustomModel) (bool, error) {
	key := model.ProviderAlias + "|" + model.ID + "|" + model.Type
	return db.TransactionValue(ctx, func(ctx context.Context) (bool, error) {
		var existing CustomModel
		if err := readCatalog(ctx, "customModels", key, &existing); err != nil {
			return false, err
		}
		added := existing.ID == ""
		if model.Name == "" {
			model.Name = existing.Name
		}
		if model.Name == "" {
			model.Name = model.ID
		}
		if model.Caps == nil {
			model.Caps = existing.Caps
		}
		return added, saveCatalog(ctx, "customModels", key, model)
	})
}

func DeleteCustomModel(ctx context.Context, providerAlias, id, kind string) error {
	return deleteCatalog(ctx, "customModels", providerAlias+"|"+id+"|"+kind)
}

func DisableModels(ctx context.Context, providerAlias string, ids []string) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		current := []string{}
		if err := readCatalog(ctx, "disabledModels", providerAlias, &current); err != nil {
			return err
		}
		for _, id := range ids {
			if !slices.Contains(current, id) {
				current = append(current, id)
			}
		}
		return saveCatalog(ctx, "disabledModels", providerAlias, current)
	})
}

// EnableModels re-enables one model, or all of a provider's models when id is empty.
func EnableModels(ctx context.Context, providerAlias, id string) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		current := []string{}
		if err := readCatalog(ctx, "disabledModels", providerAlias, &current); err != nil {
			return err
		}
		current = slices.DeleteFunc(current, func(entry string) bool { return entry == id })
		if id == "" || len(current) == 0 {
			return deleteCatalog(ctx, "disabledModels", providerAlias)
		}
		return saveCatalog(ctx, "disabledModels", providerAlias, current)
	})
}
