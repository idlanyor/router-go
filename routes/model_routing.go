package routes

import (
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"net/http"
	"slices"
	"strings"

	"irengrouter/gateway/database"
)

var (
	errProviderUnavailable = errors.New("no matching API-key account is available for this model")
	errProviderProtocol    = errors.New("the selected provider uses a different API format")
)

const claudeAPIAccountID = "configured:claude-api-key"
const claudeAPIAccountName = "Claude API key"

type providerTarget struct {
	Upstream
	accountID, accountName string
	oauth                  *OAuthProvider
}

func (gateway Gateway) resolveModelRoute(ctx context.Context, model, path string, fallback Upstream) (modelRoute, error) {
	target, err := database.ImportedModelAlias(ctx, model)
	if err != nil {
		return modelRoute{}, err
	}
	target = strings.TrimSpace(target)
	if strings.HasSuffix(strings.ToLower(target), "[1m]") {
		target = target[:len(target)-len("[1m]")]
	}
	prefix, upstreamModel, qualified := strings.Cut(target, "/")
	if qualified {
		var oauth *OAuthProvider
		var api *Upstream
		var platform *Upstream
		var provider, protocol string
		switch prefix {
		case "cx", "codex":
			oauth, provider, protocol = gateway.CodexOAuth, "codex", "/responses"
		case "cc", "claude":
			oauth, provider, protocol = gateway.ClaudeOAuth, "claude", "/messages"
			api = gateway.ClaudeAPI
			platform = gateway.ClaudePlatform
		}
		if provider != "" {
			route := modelRoute{provider: provider, model: upstreamModel}
			if oauth == nil && api == nil && platform == nil {
				return modelRoute{}, errProviderUnavailable
			}
			if protocol != path && path != "/chat/completions" {
				if !canBridge(path) {
					return modelRoute{}, errProviderProtocol
				}
				route.bridge = true
			}
			if platform != nil {
				// A Platform token bills its linked organization, so this mode selects one explicit credential.
				route.accounts = []providerTarget{{
					Upstream: *platform, accountID: claudePlatformAccountID, accountName: claudePlatformAccountName,
				}}
				return route, nil
			}
			if oauth != nil {
				accounts, err := database.OAuthAccounts(ctx, provider)
				if err != nil {
					return modelRoute{}, err
				}
				for _, account := range accounts {
					route.accounts = append(route.accounts, providerTarget{
						Upstream: Upstream{BaseURL: oauth.BaseURL}, oauth: oauth,
						accountID: account.ID, accountName: account.Name,
					})
				}
			}
			if api != nil {
				route.accounts = append(route.accounts, providerTarget{
					Upstream: *api, accountID: claudeAPIAccountID, accountName: claudeAPIAccountName,
				})
			}
			if len(route.accounts) == 0 {
				return route, errProviderUnavailable
			}
			return route, nil
		}
		node, accounts, err := database.ImportedProvider(ctx, prefix)
		if err != nil {
			return modelRoute{}, err
		}
		if node.ID != "" {
			// OpenAI-compatible providers serve embeddings next to their chat or responses API.
			openAI := node.Protocol == "chat/completions" || node.Protocol == "responses"
			bridged := false
			if "/"+node.Protocol != path && !(openAI && path == "/embeddings") {
				if node.Protocol != "chat/completions" || !canBridge(path) {
					return modelRoute{}, errProviderProtocol
				}
				bridged = true
			}
			var available []providerTarget
			for _, account := range accounts {
				var models []string
				if err := json.Unmarshal([]byte(account.EnabledModels), &models); err != nil {
					return modelRoute{}, err
				}
				if len(models) != 0 && !slices.Contains(models, upstreamModel) {
					continue
				}
				var upstream Upstream
				if account.APIKey == database.ConfiguredWorkersAIKey {
					if gateway.WorkersAI == nil || account.BaseURL != gateway.WorkersAI.BaseURL.String() {
						continue
					}
					upstream = *gateway.WorkersAI
				} else {
					base, err := database.ProviderURL(account.BaseURL)
					if err != nil {
						return modelRoute{}, err
					}
					upstream = Upstream{BaseURL: base, APIKey: account.APIKey}
				}
				available = append(available, providerTarget{
					Upstream:  upstream,
					accountID: account.ID, accountName: account.Name,
				})
			}
			route := modelRoute{provider: node.ID, model: upstreamModel, accounts: available, bridge: bridged}
			if len(available) == 0 {
				return route, errProviderUnavailable
			}
			return route, nil
		}
	}
	if target != model {
		return modelRoute{}, errProviderUnavailable
	}
	return modelRoute{model: model, accounts: []providerTarget{{Upstream: fallback}}}, nil
}

func rewriteUpstreamModel(body []byte, model string) ([]byte, error) {
	var fields map[string]jsontext.Value
	if err := jsonv2.Unmarshal(body, &fields); err != nil {
		return nil, err
	}
	fields["model"], _ = jsonv2.Marshal(model)
	return jsonv2.Marshal(fields)
}

func canTryNextAccount(status int) bool {
	return status == http.StatusUnauthorized || status == http.StatusPaymentRequired || status == http.StatusForbidden ||
		status == http.StatusTooManyRequests || status >= 500
}
