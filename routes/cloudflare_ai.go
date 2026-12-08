package routes

import (
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"slices"

	"go.laravel.com/routing"
	"go.laravel.com/web"

	"irengrouter/gateway/database"
)

type cloudflareGatewaySettings struct {
	ID                      string `json:"id,omitempty"`
	Authentication          *bool  `json:"authentication,omitempty"`
	CollectLogs             bool   `json:"collect_logs"`
	CacheTTL                *int   `json:"cache_ttl"`
	CacheInvalidateOnUpdate bool   `json:"cache_invalidate_on_update"`
	RateLimitingInterval    *int   `json:"rate_limiting_interval"`
	RateLimitingLimit       *int   `json:"rate_limiting_limit"`
	RateLimitingTechnique   string `json:"rate_limiting_technique,omitempty"`
	WorkersAIBillingMode    string `json:"workers_ai_billing_mode,omitempty"`
}

type workersAIModel struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Task        struct {
		Name string `json:"name"`
	} `json:"task"`
}

var workersAIModelID = regexp.MustCompile(`^@(cf|hf)/[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

func registerCloudflareAI(api *routing.Router, account string, gateway, workers cloudflareClient) {
	const gateways = "/api/cloudflare/ai/gateways"
	api.Get(gateways, gateway.gatewayRoute(account))
	api.Post(gateways, gateway.gatewayRoute(account))
	api.Put(gateways+"/{id}", gateway.gatewayRoute(account))
	api.Delete(gateways+"/{id}", gateway.gatewayRoute(account))

	const models = "/api/cloudflare/ai/models"
	api.Get(models, func(r *web.Request) *web.Response {
		if account == "" {
			return dashboardError(http.StatusServiceUnavailable, "Configure IR_CLOUDFLARE_ACCOUNT_ID")
		}
		query, err := cloudflareListQuery(r, "search", "task")
		if err != nil {
			return dashboardError(http.StatusBadRequest, err.Error())
		}
		result, failure := workers.request(r.Context(), http.MethodGet, account+"/ai/models/search", query, nil)
		if failure != nil {
			return failure
		}
		return web.JSON(result)
	})

	api.Post(models+"/enable", func(r *web.Request) *web.Response {
		if account == "" {
			return dashboardError(http.StatusServiceUnavailable, "Configure IR_CLOUDFLARE_ACCOUNT_ID")
		}
		input, err := r.JSON[struct {
			Model string `json:"model"`
		}]()
		if err != nil || len(input.Model) > 200 || !workersAIModelID.MatchString(input.Model) {
			return dashboardError(http.StatusBadRequest, "Invalid Workers AI model ID")
		}
		query := url.Values{"search": {input.Model}}
		result, failure := workers.request(r.Context(), http.MethodGet, account+"/ai/models/search", query, nil)
		if failure != nil {
			return failure
		}
		var matches []workersAIModel
		if json.Unmarshal(result.Result, &matches) != nil {
			return dashboardError(http.StatusBadGateway, "Cloudflare returned an invalid model list")
		}
		index := slices.IndexFunc(matches, func(model workersAIModel) bool {
			return model.Name == input.Model
		})
		if index == -1 {
			return dashboardError(http.StatusNotFound, "Workers AI model not found")
		}
		task := matches[index].Task.Name
		if task != "Text Generation" && task != "Text Embeddings" {
			return dashboardError(http.StatusBadRequest, "Choose a text generation or text embeddings model")
		}
		model, err := database.EnableWorkersAIModel(r.Context(), cloudflareAPI+account+"/ai/v1", input.Model, task == "Text Embeddings")
		if err != nil {
			return providerError(err)
		}
		return web.JSON(map[string]string{"model": model})
	})
}

func (client cloudflareClient) gatewayRoute(account string) web.Handler {
	return func(r *web.Request) *web.Response {
		if account == "" {
			return dashboardError(http.StatusServiceUnavailable, "Configure IR_CLOUDFLARE_ACCOUNT_ID")
		}
		target := account + "/ai-gateway/gateways"
		var query url.Values
		var body []byte
		id := r.PathValue("id")
		if r.Method == http.MethodPut || r.Method == http.MethodDelete {
			if !validCloudflareGatewayID(id) {
				return dashboardError(http.StatusBadRequest, "Invalid AI Gateway ID")
			}
			target += "/" + id
		}

		switch r.Method {
		case http.MethodGet:
			var err error
			query, err = cloudflareListQuery(r, "search")
			if err != nil {
				return dashboardError(http.StatusBadRequest, err.Error())
			}
		case http.MethodPost, http.MethodPut:
			fields, err := cloudflareInput(r)
			if err != nil {
				return dashboardError(http.StatusBadRequest, err.Error())
			}
			encoded, _ := json.Marshal(fields)
			var settings cloudflareGatewaySettings
			if json.Unmarshal(encoded, &settings) != nil {
				return dashboardError(http.StatusBadRequest, "Invalid AI Gateway settings")
			}
			if r.Method == http.MethodPost {
				if !validCloudflareGatewayID(settings.ID) {
					return dashboardError(http.StatusBadRequest, "Use an AI Gateway ID of 1–64 lowercase letters, numbers, underscores or hyphens")
				}
				enabled := true
				settings.Authentication = &enabled
			} else {
				settings.ID = ""
				settings.Authentication = nil
				for _, required := range []string{"collect_logs", "cache_ttl", "cache_invalidate_on_update", "rate_limiting_interval", "rate_limiting_limit"} {
					if _, ok := fields[required]; !ok {
						return dashboardError(http.StatusBadRequest, "Missing AI Gateway setting "+required)
					}
				}
			}
			body, _ = json.Marshal(settings)
		}

		result, failure := client.request(r.Context(), r.Method, target, query, body)
		if failure != nil {
			return failure
		}
		// Return only dashboard settings, excluding credentials in observability integrations.
		switch r.Method {
		case http.MethodGet:
			var list []cloudflareGatewaySettings
			if json.Unmarshal(result.Result, &list) != nil {
				return dashboardError(http.StatusBadGateway, "Cloudflare returned an invalid gateway list")
			}
			result.Result, _ = json.Marshal(list)
		case http.MethodPost, http.MethodPut:
			var settings cloudflareGatewaySettings
			if json.Unmarshal(result.Result, &settings) != nil {
				return dashboardError(http.StatusBadGateway, "Cloudflare returned invalid gateway settings")
			}
			result.Result, _ = json.Marshal(settings)
		case http.MethodDelete:
			result.Result, _ = json.Marshal(map[string]string{"id": id})
		}
		return cloudflareResponse(r, result)
	}
}
