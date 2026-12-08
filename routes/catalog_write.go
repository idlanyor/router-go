package routes

import (
	"net/http"

	"go.laravel.com/routing"
	"go.laravel.com/web"

	"irengrouter/gateway/database"
)

func registerCatalogWrites(router *routing.Router) {
	router.Put("/api/models/alias", func(r *web.Request) *web.Response {
		input, err := r.JSON[struct {
			Model string `json:"model"`
			Alias string `json:"alias"`
		}]()
		if err != nil || input.Model == "" || input.Alias == "" {
			return dashboardError(http.StatusBadRequest, "Model and alias required")
		}
		return saved(database.SetModelAlias(r.Context(), input.Alias, input.Model),
			map[string]any{"model": input.Model, "alias": input.Alias})
	})
	router.Delete("/api/models/alias", func(r *web.Request) *web.Response {
		alias := r.URL.Query().Get("alias")
		if alias == "" {
			return dashboardError(http.StatusBadRequest, "Alias required")
		}
		return saved(database.DeleteModelAlias(r.Context(), alias), nil)
	})
	router.Post("/api/models/custom", func(r *web.Request) *web.Response {
		model, err := r.JSON[database.CustomModel]()
		if err != nil || model.ProviderAlias == "" || model.ID == "" {
			return dashboardError(http.StatusBadRequest, "providerAlias and id required")
		}
		if model.Type == "" {
			model.Type = "llm"
		}
		added, err := database.AddCustomModel(r.Context(), model)
		return saved(err, map[string]any{"added": added})
	})
	router.Delete("/api/models/custom", func(r *web.Request) *web.Response {
		query := r.URL.Query()
		kind := query.Get("type")
		if kind == "" {
			kind = "llm"
		}
		if query.Get("providerAlias") == "" || query.Get("id") == "" {
			return dashboardError(http.StatusBadRequest, "providerAlias and id required")
		}
		return saved(database.DeleteCustomModel(r.Context(), query.Get("providerAlias"), query.Get("id"), kind), nil)
	})
	router.Post("/api/models/disabled", func(r *web.Request) *web.Response {
		input, err := r.JSON[struct {
			ProviderAlias string   `json:"providerAlias"`
			IDs           []string `json:"ids"`
		}]()
		if err != nil || input.ProviderAlias == "" || input.IDs == nil {
			return dashboardError(http.StatusBadRequest, "providerAlias and ids[] required")
		}
		return saved(database.DisableModels(r.Context(), input.ProviderAlias, input.IDs), nil)
	})
	router.Delete("/api/models/disabled", func(r *web.Request) *web.Response {
		provider := r.URL.Query().Get("providerAlias")
		if provider == "" {
			return dashboardError(http.StatusBadRequest, "providerAlias required")
		}
		return saved(database.EnableModels(r.Context(), provider, r.URL.Query().Get("id")), nil)
	})
}

func saved(err error, fields map[string]any) *web.Response {
	if err != nil {
		return web.Fail(err)
	}
	if fields == nil {
		fields = map[string]any{}
	}
	fields["success"] = true
	return web.JSON(fields)
}
