package routes

import (
	"encoding/json"
	"net/http"

	"go.laravel.com/web"

	"irengrouter/gateway/database"
)

func readSettings(password string) web.Handler {
	return func(r *web.Request) *web.Response {
		return settingsResponse(r, password)
	}
}

// updateSettings rejects settings the gateway cannot apply yet, so the dashboard never
// reports a change as saved when it has no effect.
func updateSettings(password string) web.Handler {
	return func(r *web.Request) *web.Response {
		updates, err := r.JSON[map[string]json.RawMessage]()
		if err != nil {
			return dashboardError(http.StatusBadRequest, "Invalid request")
		}
		for key := range updates {
			if !database.SupportsSetting(key) {
				return dashboardError(http.StatusBadRequest, "Setting is not supported by the Go gateway yet: "+key)
			}
		}
		if err := database.UpdateSettings(r.Context(), updates); err != nil {
			return comboError(err)
		}
		return settingsResponse(r, password)
	}
}

func settingsResponse(r *web.Request, password string) *web.Response {
	configured, err := dashboardPasswordConfigured(r, password)
	if err != nil {
		return web.Fail(err)
	}
	combos, err := database.ReadComboSettings(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	savers, err := database.ReadSaverSettings(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	visibility, err := database.QuotaVisibility(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{
		"quotaVisibility": visibility,
		"rtkEnabled":      savers.RTKEnabled, "cavemanEnabled": savers.CavemanEnabled, "cavemanLevel": savers.CavemanLevel,
		"ponytailEnabled": savers.PonytailEnabled, "ponytailLevel": savers.PonytailLevel,
		"requireLogin": true, "requireApiKey": true, "hasPassword": configured,
		"comboStrategy": combos.Strategy, "comboStickyRoundRobinLimit": combos.StickyLimit,
		"comboStrategies": combos.Strategies,
	})
}
