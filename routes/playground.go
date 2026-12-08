package routes

// The dashboard Playground: the same routing clients use, authorized by the dashboard session.

import (
	"context"
	"net/http"
	"time"

	"go.laravel.com/routing"
	"go.laravel.com/web"
)

func (gateway Gateway) registerPlayground(router *routing.Router) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 2 * time.Minute
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	chat := gateway.forward(client, &comboRotation{state: map[string]comboPosition{}}, "/chat/completions", false)
	router.Handle("POST /api/dashboard/chat/completions", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request := r.Clone(context.WithValue(r.Context(), dashboardKeyContext{}, "Playground"))
		request.URL.Path = "/v1/chat/completions"
		chat(w, request)
	}))
	router.Get("/api/dashboard/models", func(r *web.Request) *web.Response {
		models, err := gateway.availableModels(r.Context(), true)
		if err != nil {
			return web.Fail(err)
		}
		seen := map[string]bool{}
		data := []listedModel{}
		for _, model := range models {
			if !seen[model.ID] {
				seen[model.ID] = true
				data = append(data, model)
			}
		}
		return web.JSON(map[string]any{"data": data})
	})
}
