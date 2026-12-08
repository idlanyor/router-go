package routes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"irengrouter/gateway/database"
)

// registerProviderAdmin manages custom providers and their API keys.
// Account routes keyed by ID also serve OAuth accounts.
func registerProviderAdmin(router *routing.Router) {
	router.Post("/api/provider-nodes", func(r *web.Request) *web.Response {
		input, err := r.JSON[database.NodeInput]()
		if err != nil {
			return dashboardError(http.StatusBadRequest, "Invalid request")
		}
		node, err := database.CreateNode(r.Context(), input)
		if err != nil {
			return providerError(err)
		}
		return web.Created(map[string]database.Node{"node": node})
	})
	router.Put("/api/provider-nodes/{id}", func(r *web.Request) *web.Response {
		input, err := r.JSON[database.NodeInput]()
		if err != nil {
			return dashboardError(http.StatusBadRequest, "Invalid request")
		}
		node, err := database.UpdateNode(r.Context(), r.PathValue("id"), input)
		if err != nil {
			return providerError(err)
		}
		return web.JSON(map[string]database.Node{"node": node})
	})
	router.Delete("/api/provider-nodes/{id}", func(r *web.Request) *web.Response {
		if err := database.DeleteNode(r.Context(), r.PathValue("id")); err != nil {
			return providerError(err)
		}
		return web.JSON(map[string]bool{"success": true})
	})
	router.Post("/api/provider-nodes/validate", validateNode)
	router.Post("/api/providers/validate", validateKey)
	router.Post("/api/providers", func(r *web.Request) *web.Response {
		input, err := r.JSON[database.AccountInput]()
		if err != nil {
			return dashboardError(http.StatusBadRequest, "Invalid request")
		}
		if input.ProxyPoolID != nil && *input.ProxyPoolID != "" && *input.ProxyPoolID != "__none__" {
			return dashboardError(http.StatusBadRequest, "Proxy pools are not available")
		}
		connection, err := database.SaveAccount(r.Context(), input)
		if err != nil {
			return providerError(err)
		}
		return web.Created(connection)
	})
	router.Get("/api/providers/{id}/models", providerModelList)
}

func providerError(err error) *web.Response {
	for _, invalid := range []error{
		database.ErrProviderName, database.ErrProviderPrefix, database.ErrProviderType, database.ErrProviderBaseURL,
		database.ErrProviderKey, database.ErrProviderUnknown, database.ErrInvalidModels,
	} {
		if errors.Is(err, invalid) {
			return dashboardError(http.StatusBadRequest, invalid.Error())
		}
	}
	var missing *db.NotFoundError
	if errors.As(err, &missing) {
		return dashboardError(http.StatusNotFound, "Provider not found")
	}
	return web.Fail(err)
}

// probeKey asks a provider whether it accepts a key. It never follows redirects.
func probeKey(ctx context.Context, base, key, nodeType, model string) (int, []byte, error) {
	target, err := database.ProviderURL(base)
	if err != nil {
		return 0, nil, err
	}
	method, path, body := http.MethodGet, "models", io.Reader(nil)
	if nodeType == "custom-embedding" && model != "" {
		encoded, _ := json.Marshal(map[string]string{"model": model, "input": "ping"})
		method, path, body = http.MethodPost, "embeddings", strings.NewReader(string(encoded))
	}
	request, err := http.NewRequestWithContext(ctx, method, target.JoinPath(path).String(), body)
	if err != nil {
		return 0, nil, err
	}
	request.Header.Set("Authorization", "Bearer "+key)
	request.Header.Set("Content-Type", "application/json")
	if nodeType == "anthropic-compatible" {
		request.Header.Set("X-API-Key", key)
		request.Header.Set("Anthropic-Version", "2023-06-01")
	}
	response, err := modelsClient.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	return response.StatusCode, data, err
}

func verdict(status int, err error) *web.Response {
	result := map[string]any{"valid": err == nil && status == http.StatusOK}
	switch {
	case err != nil:
		result["error"] = "Could not reach the provider"
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		result["error"] = "API key unauthorized"
	case status != http.StatusOK:
		result["error"] = fmt.Sprintf("Validation request failed (%d)", status)
	}
	return web.JSON(result)
}

func validateNode(r *web.Request) *web.Response {
	input, err := r.JSON[struct {
		BaseURL string `json:"baseUrl"`
		APIKey  string `json:"apiKey"`
		Type    string `json:"type"`
		ModelID string `json:"modelId"`
	}]()
	if err != nil || input.BaseURL == "" || input.APIKey == "" {
		return dashboardError(http.StatusBadRequest, "Base URL and API key required")
	}
	base, err := database.ProviderBaseURL(input.BaseURL, input.Type)
	if err != nil {
		return providerError(err)
	}
	if input.Type == "custom-embedding" && strings.TrimSpace(input.ModelID) == "" {
		return web.JSON(map[string]any{"valid": false, "error": "Model ID required for embedding validation"})
	}
	status, _, err := probeKey(r.Context(), base, input.APIKey, input.Type, strings.TrimSpace(input.ModelID))
	return verdict(status, err)
}

func validateKey(r *web.Request) *web.Response {
	input, err := r.JSON[struct {
		Provider string `json:"provider"`
		APIKey   string `json:"apiKey"`
	}]()
	if err != nil || input.Provider == "" || input.APIKey == "" {
		return dashboardError(http.StatusBadRequest, "Provider and API key required")
	}
	node, err := database.NodeByID(r.Context(), input.Provider)
	if err != nil {
		return providerError(err)
	}
	status, _, err := probeKey(r.Context(), node.BaseURL, input.APIKey, node.Type, "")
	return verdict(status, err)
}

// providerModelList reads a custom provider's own catalog with one of its keys.
func providerModelList(r *web.Request) *web.Response {
	connection, err := database.APIKeyConnection(r.Context(), r.PathValue("id"))
	if err != nil {
		return providerError(err)
	}
	node, err := database.NodeByID(r.Context(), connection.Provider)
	if err != nil {
		return providerError(err)
	}
	account, err := database.AccountByID(r.Context(), connection.ID)
	if err != nil {
		return providerError(err)
	}
	var ids []string
	if account.APIKey == database.ConfiguredWorkersAIKey {
		if err := json.Unmarshal([]byte(account.EnabledModels), &ids); err != nil {
			return web.Fail(err)
		}
	} else {
		ids = fetchModelIDs(r.Context(), node.Type, account)
	}
	if ids == nil {
		return dashboardError(http.StatusBadGateway, "The provider did not return a model list")
	}
	models := []map[string]string{}
	for _, id := range ids {
		models = append(models, map[string]string{"id": id, "name": id})
	}
	return web.JSON(map[string]any{"provider": connection.Provider, "connectionId": connection.ID, "models": models})
}

// byAccountType sends an account route to the API-key or the OAuth handler.
func byAccountType(apiKey, oauth web.Handler) web.Handler {
	return func(r *web.Request) *web.Response {
		if _, err := database.AccountByID(r.Context(), r.PathValue("id")); err == nil {
			return apiKey(r)
		} else if !db.IsNotFound(err) {
			return web.Fail(err)
		}
		return oauth(r)
	}
}

func readAPIKeyConnection(r *web.Request) *web.Response {
	connection, err := database.APIKeyConnection(r.Context(), r.PathValue("id"))
	if err != nil {
		return providerError(err)
	}
	return web.JSON(map[string]database.Connection{"connection": connection})
}

func updateAPIKeyConnection(r *web.Request) *web.Response {
	input, err := r.JSON[database.AccountInput]()
	if err != nil {
		return dashboardError(http.StatusBadRequest, "Invalid request")
	}
	if input.ProxyPoolID != nil && *input.ProxyPoolID != "" && *input.ProxyPoolID != "__none__" {
		return dashboardError(http.StatusBadRequest, "Proxy pools are not available")
	}
	connection, err := database.UpdateAccount(r.Context(), r.PathValue("id"), input)
	if err != nil {
		return providerError(err)
	}
	return web.JSON(map[string]database.Connection{"connection": connection})
}

func removeAPIKeyConnection(r *web.Request) *web.Response {
	if err := database.DeleteAccount(r.Context(), r.PathValue("id")); err != nil {
		return providerError(err)
	}
	return web.JSON(map[string]bool{"success": true})
}
