package routes

// The dashboard's test buttons on the provider pages.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"go.laravel.com/routing"
	"go.laravel.com/web"

	"irengrouter/gateway/database"
)

// dashboardKeyContext marks a request the gateway made itself for a signed-in dashboard user.
// Outside code cannot set it, so it cannot be used to skip API key checks.
type dashboardKeyContext struct{}

type probeResult struct {
	Valid     bool   `json:"valid"`
	Error     string `json:"error,omitempty"`
	LatencyMS int64  `json:"latencyMs"`
}

type memoryResponse struct {
	header http.Header
	status int
	body   strings.Builder
}

func (m *memoryResponse) Header() http.Header         { return m.header }
func (m *memoryResponse) WriteHeader(status int)      { m.status = status }
func (m *memoryResponse) Write(p []byte) (int, error) { return m.body.Write(p) }

type prober struct {
	gateway Gateway
	quota   *quotaService
	chat    http.HandlerFunc
	embed   http.HandlerFunc
}

func (gateway Gateway) registerProbes(router *routing.Router) {
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	rotation := &comboRotation{state: map[string]comboPosition{}}
	p := &prober{
		gateway: gateway,
		quota:   &quotaService{gateway: gateway, client: &http.Client{Timeout: 15 * time.Second}, cache: map[string]quotaEntry{}},
		chat:    gateway.forward(client, rotation, "/chat/completions", false),
		embed:   gateway.forward(client, rotation, "/embeddings", false),
	}
	router.Post("/api/models/test", p.model)
	router.Post("/api/providers/{id}/test", p.connection)
	router.Post("/api/providers/test-batch", p.batch)
}

// model sends a tiny request through the same routing a client would use.
func (p *prober) model(r *web.Request) *web.Response {
	input, err := r.JSON[struct {
		Model string `json:"model"`
		Kind  string `json:"kind"`
	}]()
	if err != nil || strings.TrimSpace(input.Model) == "" {
		return dashboardError(http.StatusBadRequest, "Model required")
	}
	handler, path := p.chat, "/v1/chat/completions"
	body := map[string]any{"model": input.Model, "max_tokens": 1024, "stream": false,
		"messages": []any{map[string]string{"role": "user", "content": "hi"}}}
	switch input.Kind {
	case "", "llm", "imageToText":
	case "embedding":
		handler, path, body = p.embed, "/v1/embeddings", map[string]any{"model": input.Model, "input": "test"}
	default:
		return web.JSON(map[string]any{"ok": false, "error": "Testing " + input.Kind + " models is not available yet"})
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return web.Fail(err)
	}
	ctx, cancel := context.WithTimeout(context.WithValue(r.Context(), dashboardKeyContext{}, "Dashboard test"), 45*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, path, strings.NewReader(string(encoded)))
	if err != nil {
		return web.Fail(err)
	}
	request.RemoteAddr = r.RemoteAddr
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-9router-Token-Saver", "off")
	response := &memoryResponse{header: http.Header{}, status: http.StatusOK}
	started := time.Now()
	handler(response, request)
	latency := time.Since(started).Milliseconds()
	var reply struct {
		Choices, Data []any
		Error         struct{ Message string }
	}
	_ = json.Unmarshal([]byte(response.body.String()), &reply)
	message := reply.Error.Message
	if response.status < 300 && message == "" && len(reply.Choices) == 0 && len(reply.Data) == 0 {
		message = "Provider returned no choices"
	}
	if response.status >= 300 {
		message = fmt.Sprintf("HTTP %d: %.240s", response.status, message)
		if response.status == http.StatusTooManyRequests && (strings.HasPrefix(input.Model, "cc/") || strings.HasPrefix(input.Model, "claude/")) {
			message += " (Claude OAuth accounts only answer Claude Code; this test is a plain request)"
		}
	}
	return web.JSON(map[string]any{"ok": message == "", "latencyMs": latency, "status": response.status, "error": message})
}

// check verifies an account's credentials without spending tokens.
func (p *prober) check(ctx context.Context, connection database.Connection) probeResult {
	started := time.Now()
	status := 0
	var err error
	if connection.AuthType == "oauth" {
		name, provider, ok := p.quota.account(ctx, connection.ID)
		if !ok {
			return probeResult{Error: "OAuth is not configured for this provider"}
		}
		_, status, err = p.quota.get(ctx, connection.ID, name, provider, "usage")
	} else {
		status, err = p.apiKeyStatus(ctx, connection)
	}
	result := probeResult{LatencyMS: time.Since(started).Milliseconds()}
	switch {
	case err != nil:
		result.Error = "Could not reach the provider with these credentials"
	case status == http.StatusOK:
		result.Valid = true
	case status == http.StatusTooManyRequests && connection.AuthType == "oauth":
		// The usage endpoint accepted the token and is only asking us to slow down.
		result.Valid = true
	default:
		result.Error = fmt.Sprintf("Provider answered HTTP %d", status)
	}
	if err == nil {
		if recordErr := database.RecordAccountStatus(ctx, connection.ID, status); recordErr != nil {
			result.Error = "Could not save the account status"
		}
	}
	return result
}

func (p *prober) apiKeyStatus(ctx context.Context, connection database.Connection) (int, error) {
	node, accounts, err := database.ImportedProvider(ctx, connection.Provider)
	if err != nil {
		return 0, err
	}
	index := slices.IndexFunc(accounts, func(a database.ProviderAccount) bool { return a.ID == connection.ID })
	if index < 0 {
		return http.StatusNotFound, nil
	}
	base, err := database.ProviderURL(accounts[index].BaseURL)
	if err != nil {
		return 0, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, base.JoinPath("models").String(), nil)
	if err != nil {
		return 0, err
	}
	request.Header.Set("Authorization", "Bearer "+accounts[index].APIKey)
	if node.Protocol == "messages" {
		request.Header.Set("X-API-Key", accounts[index].APIKey)
		request.Header.Set("Anthropic-Version", "2023-06-01")
	}
	response, err := modelsClient.Do(request)
	if err != nil {
		return 0, err
	}
	response.Body.Close()
	return response.StatusCode, nil
}

func (p *prober) connections(ctx context.Context) ([]database.Connection, error) {
	return database.ListConnections(ctx, p.gateway.oauthProviders())
}

func (p *prober) connection(r *web.Request) *web.Response {
	all, err := p.connections(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	for _, connection := range all {
		if connection.ID == r.PathValue("id") {
			return web.JSON(p.check(r.Context(), connection))
		}
	}
	return dashboardError(http.StatusNotFound, "Connection not found")
}

func (p *prober) batch(r *web.Request) *web.Response {
	input, err := r.JSON[struct {
		Mode       string `json:"mode"`
		ProviderID string `json:"providerId"`
	}]()
	if err != nil || !slices.Contains([]string{"provider", "oauth", "free", "apikey", "compatible", "all"}, input.Mode) {
		return dashboardError(http.StatusBadRequest, "Invalid mode. Use: provider, oauth, free, apikey, compatible, all")
	}
	all, err := p.connections(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	results := []map[string]any{}
	passed := 0
	for _, c := range all {
		selected := input.Mode == "all" ||
			input.Mode == "provider" && c.Provider == input.ProviderID ||
			input.Mode == "oauth" && c.AuthType == "oauth" ||
			(input.Mode == "apikey" || input.Mode == "compatible") && c.AuthType == "apikey"
		if !selected || !c.IsActive {
			continue
		}
		result := p.check(r.Context(), c)
		if result.Valid {
			passed++
		}
		results = append(results, map[string]any{"provider": c.Provider, "connectionId": c.ID, "connectionName": c.Name,
			"valid": result.Valid, "error": result.Error, "latencyMs": result.LatencyMS})
	}
	return web.JSON(map[string]any{
		"mode": input.Mode, "providerId": input.ProviderID, "results": results, "testedAt": time.Now().UTC().Format(time.RFC3339),
		"summary": map[string]int{"total": len(results), "passed": passed, "failed": len(results) - passed},
	})
}
