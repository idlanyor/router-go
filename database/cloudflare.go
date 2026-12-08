package database

import (
	"context"
	"encoding/json"
	"slices"

	"go.laravel.com/db"
)

const ConfiguredWorkersAIKey = "configured:cloudflare-workers-ai"

// EnableWorkersAIModel adds a model to a custom provider with a reference to its server-side credential.
func EnableWorkersAIModel(ctx context.Context, base, model string, embeddings bool) (string, error) {
	const accountName = "Cloudflare Workers AI"
	prefix, providerType, name := "workers-ai", "openai-compatible", accountName
	if embeddings {
		prefix, providerType, name = "workers-ai-embeddings", "custom-embedding", accountName+" Embeddings"
	}
	err := db.Transaction(ctx, func(ctx context.Context) error {
		nodes, err := ListNodes(ctx)
		if err != nil {
			return err
		}
		index := slices.IndexFunc(nodes, func(node Node) bool { return node.Prefix == prefix })
		var node Node
		if index == -1 {
			node, err = CreateNode(ctx, NodeInput{Name: name, Prefix: prefix, Type: providerType, APIType: "chat", BaseURL: base})
			if err != nil {
				return err
			}
		} else {
			node = nodes[index]
			if node.Name != name || node.BaseURL != base || node.Type != providerType || (!embeddings && node.APIType != "chat") {
				return ErrProviderPrefix
			}
		}

		models := []string{model}
		existing, err := db.SelectOne[ProviderAccount](ctx, `SELECT id, name, base_url, api_key, enabled_models
			FROM imported_provider_accounts WHERE provider_id = ? AND name = ?`, node.ID, accountName)
		if err != nil && !db.IsNotFound(err) {
			return err
		}
		input := AccountInput{Provider: node.ID, Name: new(accountName), APIKey: ConfiguredWorkersAIKey}
		input.ProviderSpecificData = &struct {
			EnabledModels *[]string `json:"enabledModels"`
		}{EnabledModels: &models}
		if db.IsNotFound(err) {
			_, err = SaveAccount(ctx, input)
			return err
		}
		if err := json.Unmarshal([]byte(existing.EnabledModels), &models); err != nil {
			return err
		}
		if !slices.Contains(models, model) {
			models = append(models, model)
		}
		_, err = UpdateAccount(ctx, existing.ID, input)
		return err
	})
	if err != nil {
		return "", err
	}
	return prefix + "/" + model, nil
}
