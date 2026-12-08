package routes

import (
	"encoding/json"

	"go.laravel.com/routing"
	"go.laravel.com/web"

	"irengrouter/gateway/database"
)

// registerCatalog serves what the dashboard's model pickers read.
func (gateway Gateway) registerCatalog(router *routing.Router) {
	router.Get("/api/providers", func(r *web.Request) *web.Response {
		connections, err := database.ListConnections(r.Context(), gateway.oauthProviders())
		if err == nil && gateway.ClaudePlatform != nil {
			connections = append(connections, database.Connection{
				ID: claudePlatformAccountID, Name: claudePlatformAccountName, Provider: "claude", AuthType: "oauth", IsActive: true,
			})
		} else if err == nil && gateway.ClaudeAPI != nil {
			connections = append(connections, database.Connection{
				ID: claudeAPIAccountID, Name: claudeAPIAccountName, Provider: "claude", AuthType: "apikey", IsActive: true,
			})
		}
		return catalogResponse("connections", connections, err)
	})
	router.Get("/api/provider-nodes", func(r *web.Request) *web.Response {
		nodes, err := database.ListNodes(r.Context())
		return catalogResponse("nodes", nodes, err)
	})
	router.Get("/api/models/alias", func(r *web.Request) *web.Response {
		aliases, err := database.ModelAliases(r.Context())
		return catalogResponse("aliases", aliases, err)
	})
	router.Get("/api/models/custom", func(r *web.Request) *web.Response {
		models, err := database.CustomModels(r.Context())
		return catalogResponse("models", models, err)
	})
	router.Get("/api/models/disabled", func(r *web.Request) *web.Response {
		disabled, err := database.DisabledModels(r.Context())
		if provider := r.URL.Query().Get("providerAlias"); provider != "" {
			ids := disabled[provider]
			if ids == nil {
				ids = json.RawMessage("[]")
			}
			return catalogResponse("ids", ids, err)
		}
		return catalogResponse("disabled", disabled, err)
	})
}

func catalogResponse(field string, value any, err error) *web.Response {
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{field: value})
}

func (gateway Gateway) oauthProviders() []string {
	var providers []string
	if gateway.CodexOAuth != nil {
		providers = append(providers, "codex")
	}
	if gateway.ClaudeOAuth != nil && gateway.ClaudePlatform == nil {
		providers = append(providers, "claude")
	}
	return providers
}
