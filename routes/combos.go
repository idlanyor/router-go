package routes

import (
	"encoding/json"
	"errors"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"irengrouter/gateway/database"
)

func registerCombos(router *routing.Router) {
	router.Get("/api/combos", listCombos)
	router.Post("/api/combos", createCombo)
	router.Get("/api/combos/{id}", readCombo)
	router.Put("/api/combos/{id}", updateCombo)
	router.Delete("/api/combos/{id}", deleteCombo)
}

func listCombos(r *web.Request) *web.Response {
	combos, err := database.ListCombos(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string][]database.Combo{"combos": combos})
}

func createCombo(r *web.Request) *web.Response {
	input, err := comboInput(r)
	if err != nil {
		return dashboardError(http.StatusBadRequest, "Invalid request")
	}
	combo, err := database.CreateCombo(r.Context(), input)
	if err != nil {
		return comboError(err)
	}
	return web.Created(combo)
}

func readCombo(r *web.Request) *web.Response {
	combo, err := database.ComboByID(r.Context(), r.PathValue("id"))
	if err != nil {
		return comboError(err)
	}
	return web.JSON(combo)
}

func updateCombo(r *web.Request) *web.Response {
	input, err := comboInput(r)
	if err != nil {
		return dashboardError(http.StatusBadRequest, "Invalid request")
	}
	combo, err := database.UpdateCombo(r.Context(), r.PathValue("id"), input)
	if err != nil {
		return comboError(err)
	}
	return web.JSON(combo)
}

func deleteCombo(r *web.Request) *web.Response {
	deleted, err := database.DeleteCombo(r.Context(), r.PathValue("id"))
	if err != nil {
		return web.Fail(err)
	}
	if !deleted {
		return dashboardError(http.StatusNotFound, "Combo not found")
	}
	return web.JSON(map[string]bool{"success": true})
}

func comboInput(r *web.Request) (database.ComboInput, error) {
	body, err := r.JSON[map[string]json.RawMessage]()
	return database.ComboInput{Name: body["name"], Kind: body["kind"], Models: body["models"]}, err
}

func comboError(err error) *web.Response {
	for _, invalid := range []error{
		database.ErrComboNameRequired, database.ErrComboName, database.ErrComboExists,
		database.ErrComboModels, database.ErrInvalidSetting,
	} {
		if errors.Is(err, invalid) {
			return dashboardError(http.StatusBadRequest, invalid.Error())
		}
	}
	var missing *db.NotFoundError
	if errors.As(err, &missing) {
		return dashboardError(http.StatusNotFound, "Combo not found")
	}
	return web.Fail(err)
}
