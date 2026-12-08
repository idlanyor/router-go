package routes

import (
	"bytes"
	"cmp"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/routing"

	"irengrouter/gateway/database"
	"irengrouter/gateway/tokensaver"
)

const maxGatewayBody = 16 << 20

type Upstream struct {
	BaseURL *url.URL
	APIKey  string
}

type Gateway struct {
	OpenAI, Anthropic       Upstream
	CodexOAuth, ClaudeOAuth *OAuthProvider
	Models                  []string
	TrustedProxies          []netip.Prefix
}

func (gateway Gateway) Register(router *routing.Router) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 2 * time.Minute
	client := &http.Client{
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	rotation := &comboRotation{state: make(map[string]comboPosition)}
	router.Handle("GET /v1", http.HandlerFunc(gateway.listModels))
	router.Handle("GET /v1/models", http.HandlerFunc(gateway.listModels))
	for _, path := range []string{"/chat/completions", "/responses", "/embeddings"} {
		router.Handle("POST /v1"+path, gateway.forward(client, rotation, path, false))
	}
	router.Handle("POST /v1/messages", gateway.forward(client, rotation, "/messages", true))
}

func (gateway Gateway) forward(client *http.Client, rotation *comboRotation, path string, anthropic bool) http.HandlerFunc {
	upstream, provider, configName := gateway.OpenAI, "openai-compatible", "IR_OPENAI_BASE_URL"
	if anthropic {
		upstream, provider, configName = gateway.Anthropic, "anthropic-compatible", "IR_ANTHROPIC_BASE_URL"
	}
	return func(w http.ResponseWriter, r *http.Request) {
		fail := func(status int, kind, code, message string) {
			gatewayProtocolError(w, anthropic, status, kind, code, message)
		}
		key, ok := gatewayKey(w, r, anthropic)
		if !ok {
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxGatewayBody))
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				fail(http.StatusRequestEntityTooLarge, "invalid_request_error", "request_too_large", "Request body is too large")
				return
			}
			fail(http.StatusBadRequest, "invalid_request_error", "invalid_body", "Unable to read request body")
			return
		}
		model, body, err := gatewayModel(body)
		if err != nil {
			fail(http.StatusBadRequest, "invalid_request_error", "invalid_model", "A model is required")
			return
		}
		if !key.AllowsModel(model) {
			fail(http.StatusForbidden, "permission_error", "model_not_allowed", "This API key is not authorized for the requested model")
			return
		}
		routes, err := rotation.resolve(r.Context(), gateway, model, path, upstream)
		if err != nil {
			switch {
			case errors.Is(err, errProviderProtocol):
				fail(http.StatusBadRequest, "invalid_request_error", "provider_protocol_mismatch", err.Error())
			case errors.Is(err, errProviderUnavailable), errors.Is(err, errComboUnavailable):
				fail(http.StatusServiceUnavailable, "server_error", "provider_not_available", err.Error())
			default:
				fail(http.StatusInternalServerError, "server_error", "storage_error", "Unable to resolve provider")
			}
			return
		}
		started := time.Now()
		entry := database.UsageEntry{
			Timestamp: started.UTC().Format(usageTimestamp), Provider: cmp.Or(routes[0].provider, provider), Model: routes[0].model,
			Endpoint: "/v1" + path, ClientIP: sourceIP(r, gateway.TrustedProxies),
			APIKeyID: key.ID, APIKeyName: key.Name, Status: "failed",
		}
		defer func() {
			entry.DurationMS = time.Since(started).Milliseconds()
			recordUsage(r.Context(), entry)
		}()
		if routes[0].accounts[0].BaseURL == nil {
			fail(http.StatusServiceUnavailable, "server_error", "upstream_not_configured", "Set "+configName+" to configure an upstream")
			return
		}
		var savers tokensaver.Options
		// Clients can opt out of every token saver for one request.
		if !strings.EqualFold(r.Header.Get("X-9router-Token-Saver"), "off") {
			settings, err := database.ReadSaverSettings(r.Context())
			if err != nil {
				fail(http.StatusInternalServerError, "server_error", "storage_error", "Unable to read settings")
				return
			}
			savers = settings.Options()
		}
		response, served, err := callModelRoutes(client, r, routes, &entry, model, path, body, anthropic, savers)
		if err != nil {
			var inputError *chatTranslationInputError
			if errors.As(err, &inputError) {
				fail(http.StatusBadRequest, "invalid_request_error", "unsupported_chat_request", inputError.Error())
				return
			}
			entry.Status = usageStatus(r.Context(), http.StatusBadGateway, err, false)
			fail(http.StatusBadGateway, "server_error", "upstream_error", "Unable to reach upstream")
			return
		}
		defer response.Body.Close()
		if response.StatusCode >= 300 && response.StatusCode < 400 {
			fail(http.StatusBadGateway, "server_error", "upstream_redirect", "Upstream returned a redirect")
			return
		}
		for _, name := range []string{"Content-Type", "Retry-After", "X-Request-Id"} {
			if value := response.Header.Get(name); value != "" {
				w.Header().Set(name, value)
			}
		}
		if served.bridge != nil {
			tokens, err := served.bridge.serveBridged(w, response, served, model)
			if err != nil && response.StatusCode < 400 && r.Context().Err() == nil {
				slog.WarnContext(r.Context(), "Response translation failed", "provider", entry.Provider, "error", err)
			}
			entry.TokenCounts = tokens
			entry.Status = usageStatus(r.Context(), response.StatusCode, err, false)
			return
		}
		if entry.Provider == "claude" && path == "/chat/completions" && response.StatusCode >= 400 {
			writeClaudeChatError(w, response)
			return
		}
		if (entry.Provider == "codex" || entry.Provider == "claude") && path == "/chat/completions" && response.StatusCode >= 200 && response.StatusCode < 300 {
			tokens, err := serveTranslatedChat(w, response, body, model, entry.Provider)
			if err != nil && r.Context().Err() == nil {
				slog.WarnContext(r.Context(), "Chat Completions response translation failed",
					"provider", entry.Provider, "content_type", response.Header.Get("Content-Type"), "error", err)
			}
			entry.TokenCounts = tokens
			entry.Status = usageStatus(r.Context(), response.StatusCode, err, false)
			return
		}
		mediaType, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
		capture := usageCapture{stream: mediaType == "text/event-stream", anthropic: anthropic}
		var copyErr error
		if capture.stream {
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("X-Accel-Buffering", "no")
			w.WriteHeader(response.StatusCode)
			copyErr = streamBody(w, io.TeeReader(response.Body, &capture))
		} else {
			w.WriteHeader(response.StatusCode)
			var body io.Reader = response.Body
			if mediaType == "application/json" || strings.HasSuffix(mediaType, "+json") {
				body = io.TeeReader(body, &capture)
			}
			_, copyErr = io.Copy(w, body)
		}
		capture.finish()
		entry.TokenCounts = capture.tokens
		entry.Status = usageStatus(r.Context(), response.StatusCode, copyErr, capture.upstreamFail)
	}
}

func callModelRoutes(client *http.Client, r *http.Request, routes []modelRoute, entry *database.UsageEntry, model, path string, body []byte, anthropic bool, savers tokensaver.Options) (*http.Response, servedRoute, error) {
	for i, route := range routes {
		upstreamBody := body
		upstreamPath := path
		upstreamRequest := r
		codexLite := false
		upstreamAnthropic := anthropic
		if route.model != model {
			var err error
			upstreamBody, err = rewriteUpstreamModel(body, route.model)
			if err != nil {
				return nil, servedRoute{}, err
			}
		}
		var bridged *bridge
		if route.bridge {
			var options struct{ Stream bool }
			_ = json.Unmarshal(body, &options)
			bridged = &bridge{path: path, stream: options.Stream, custom: map[string]bool{}}
			var err error
			upstreamBody, err = bridged.request(upstreamBody)
			if err != nil {
				return nil, servedRoute{}, err
			}
			upstreamPath, upstreamAnthropic = "/chat/completions", false
			// The client's Accept header and query belong to its own API.
			upstreamRequest = r.Clone(r.Context())
			upstreamRequest.Header.Del("Accept")
			upstreamRequest.URL.RawQuery = ""
		}
		chatBody := upstreamBody
		if route.provider == "codex" && upstreamPath == "/chat/completions" {
			var err error
			upstreamBody, err = translateCodexChatRequest(upstreamBody)
			if err != nil {
				return nil, servedRoute{}, err
			}
			upstreamPath = "/responses"
			upstreamRequest = upstreamRequest.Clone(r.Context())
			upstreamRequest.Header.Set("Accept", "text/event-stream")
			model, _ := codexModelEffort(route.model)
			codexLite = isCodexLite(model)
		} else if route.provider == "claude" && upstreamPath == "/chat/completions" {
			var err error
			upstreamBody, err = translateClaudeChatRequest(upstreamBody)
			if err != nil {
				return nil, servedRoute{}, err
			}
			upstreamPath = "/messages"
			upstreamAnthropic = true
		}
		upstreamBody = tokensaver.Apply(upstreamBody, strings.TrimPrefix(upstreamPath, "/"), savers)
		entry.Provider = cmp.Or(route.provider, entry.Provider)
		entry.Model = route.model
		for j, candidate := range route.accounts {
			entry.AccountID, entry.AccountName = candidate.accountID, candidate.accountName
			last := i == len(routes)-1 && j == len(route.accounts)-1
			var credentials database.OAuthCredentials
			if candidate.oauth != nil {
				var err error
				credentials, err = oauthAccess(r.Context(), candidate.oauth, candidate.accountID)
				if err != nil {
					if last || r.Context().Err() != nil {
						return nil, servedRoute{}, err
					}
					continue
				}
			}
			response, err := callUpstream(client, upstreamRequest, candidate.Upstream, upstreamPath, upstreamBody, upstreamAnthropic, codexLite, credentials)
			if err != nil || !canTryNextAccount(response.StatusCode) || last {
				return response, servedRoute{provider: route.provider, bridge: bridged, body: chatBody}, err
			}
			response.Body.Close()
		}
	}
	return nil, servedRoute{}, errors.New("no model routes available")
}

func callUpstream(client *http.Client, r *http.Request, upstream Upstream, path string, body []byte, anthropic, codexLite bool, oauth database.OAuthCredentials) (*http.Response, error) {
	target := upstream.BaseURL.JoinPath(path)
	target.RawQuery = r.URL.RawQuery
	if anthropic && oauth.AccessToken != "" {
		query := target.Query()
		query.Set("beta", "true")
		target.RawQuery = query.Encode()
	}
	request, err := http.NewRequestWithContext(r.Context(), http.MethodPost, target.String(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	if accept := r.Header.Get("Accept"); accept != "" {
		request.Header.Set("Accept", accept)
	}
	if anthropic {
		request.Header.Set("Anthropic-Version", cmp.Or(r.Header.Get("Anthropic-Version"), "2023-06-01"))
		betas := strings.Join(r.Header.Values("Anthropic-Beta"), ",")
		if oauth.AccessToken != "" {
			if betas != "" {
				betas += ","
			}
			betas += "oauth-2025-04-20"
		} else if upstream.APIKey != "" {
			request.Header.Set("X-API-Key", upstream.APIKey)
		}
		if betas != "" {
			request.Header.Set("Anthropic-Beta", betas)
		}
	} else if upstream.APIKey != "" {
		request.Header.Set("Authorization", "Bearer "+upstream.APIKey)
	}
	if oauth.AccessToken != "" {
		request.Header.Set("Authorization", "Bearer "+oauth.AccessToken)
		if !anthropic && oauth.AccountID != "" {
			request.Header.Set("ChatGPT-Account-ID", oauth.AccountID)
		}
		if codexLite {
			request.Header.Set("X-OpenAI-Internal-Codex-Responses-Lite", "true")
		}
	}
	return client.Do(request)
}

func gatewayModel(body []byte) (string, []byte, error) {
	var fields map[string]jsontext.Value
	if err := jsonv2.Unmarshal(body, &fields); err != nil {
		return "", nil, err
	}
	for field := range fields {
		if field != "model" && strings.EqualFold(field, "model") {
			return "", nil, errors.New("ambiguous model")
		}
	}
	var model string
	if err := jsonv2.Unmarshal(fields["model"], &model); err != nil {
		return "", nil, err
	}
	trimmed := strings.TrimSpace(model)
	if strings.HasSuffix(strings.ToLower(trimmed), "[1m]") {
		trimmed = trimmed[:len(trimmed)-len("[1m]")]
	}
	if trimmed == "" {
		return "", nil, errors.New("model is empty")
	}
	if trimmed == model {
		return model, body, nil
	}
	fields["model"], _ = jsonv2.Marshal(trimmed)
	updated, err := jsonv2.Marshal(fields)
	return trimmed, updated, err
}

func streamBody(w http.ResponseWriter, body io.Reader) error {
	controller := http.NewResponseController(w)
	_ = controller.Flush()
	buffer := make([]byte, 16<<10)
	for {
		count, readErr := body.Read(buffer)
		if count > 0 {
			if _, writeErr := w.Write(buffer[:count]); writeErr != nil {
				return writeErr
			}
			_ = controller.Flush()
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				return nil
			}
			return readErr
		}
	}
}

func gatewayKey(w http.ResponseWriter, r *http.Request, anthropic bool) (database.Key, bool) {
	token := r.Header.Get("X-API-Key")
	if scheme, value, ok := strings.Cut(r.Header.Get("Authorization"), " "); ok && strings.EqualFold(scheme, "Bearer") {
		token = strings.TrimSpace(value)
	}
	if token == "" {
		gatewayProtocolError(w, anthropic, http.StatusUnauthorized, "authentication_error", "invalid_api_key", "Missing API key")
		return database.Key{}, false
	}
	key, err := database.KeyByToken(r.Context(), token)
	var missing *db.NotFoundError
	if err != nil && !errors.As(err, &missing) {
		gatewayProtocolError(w, anthropic, http.StatusInternalServerError, "server_error", "storage_error", "Unable to validate API key")
		return database.Key{}, false
	}
	if !key.IsActive {
		gatewayProtocolError(w, anthropic, http.StatusUnauthorized, "authentication_error", "invalid_api_key", "Invalid or inactive API key")
		return database.Key{}, false
	}
	if anthropic && key.EndpointScope == "openai" || !anthropic && key.EndpointScope == "anthropic" {
		name := "Anthropic"
		if anthropic {
			name = "OpenAI"
		}
		gatewayProtocolError(w, anthropic, http.StatusForbidden, "permission_error", "endpoint_not_allowed", "This API key is restricted to "+name+"-compatible endpoints")
		return database.Key{}, false
	}
	return key, true
}

func gatewayProtocolError(w http.ResponseWriter, anthropic bool, status int, kind, code, message string) {
	if anthropic {
		if kind == "server_error" {
			kind = "api_error"
		}
		writeGatewayJSON(w, status, map[string]any{
			"type": "error", "error": map[string]string{"type": kind, "message": message},
		})
		return
	}
	writeGatewayJSON(w, status, map[string]any{
		"error": map[string]string{"message": message, "type": kind, "code": code},
	})
}

func writeGatewayJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
