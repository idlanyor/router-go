package routes

import (
	"context"
	_ "embed"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"irengrouter/gateway/database"
)

// internalModelsFetch stops two routers that list each other from recursing.
const internalModelsFetch = "X-9router-Internal-Models-Fetch"

// static_models.json is exported from api/src/open-sse/config/providerModels.js.
//
//go:embed static_models.json
var staticModelData []byte

var staticModels = func() (models map[string][]string) {
	if err := json.Unmarshal(staticModelData, &models); err != nil {
		panic(err)
	}
	return models
}()

var (
	reNonChatModel = regexp.MustCompile(`embed|tts|speech|audio|voice|image|imagen|dall-?e|flux|sdxl|sd-|stable-diffusion`)
	modelsClient   = &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
)

type listedModel struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	OwnedBy string `json:"owned_by"`
}

func (gateway Gateway) listModels(w http.ResponseWriter, r *http.Request) {
	key, ok := gatewayKey(w, r, false)
	if !ok {
		return
	}
	models, err := gateway.availableModels(r.Context(), r.Header.Get(internalModelsFetch) != "1")
	if err != nil {
		gatewayProtocolError(w, false, http.StatusInternalServerError, "server_error", "storage_error", "Unable to list models")
		return
	}
	seen := map[string]bool{}
	data := []listedModel{}
	for _, model := range models {
		if !seen[model.ID] && key.AllowsModel(model.ID) {
			seen[model.ID] = true
			data = append(data, model)
		}
	}
	writeGatewayJSON(w, http.StatusOK, map[string]any{"object": "list", "data": data})
}

// availableModels lists combos, then the chat models of every provider with a usable account.
func (gateway Gateway) availableModels(ctx context.Context, fetch bool) ([]listedModel, error) {
	var models []listedModel
	add := func(id, owner string) { models = append(models, listedModel{id, "model", owner}) }
	combos, err := database.ListCombos(ctx)
	if err != nil {
		return nil, err
	}
	for _, combo := range combos {
		if combo.Kind == nil || *combo.Kind == "llm" {
			add(combo.Name, "combo")
		}
	}
	catalog, err := loadCatalog(ctx)
	if err != nil {
		return nil, err
	}
	nodes, err := database.ListNodes(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([][]string, len(nodes))
	var wait sync.WaitGroup
	for i, node := range nodes {
		if node.Type == "custom-embedding" {
			continue
		}
		_, accounts, err := database.ImportedProvider(ctx, node.ID)
		if err != nil {
			return nil, err
		}
		if len(accounts) == 0 {
			continue
		}
		if accounts[0].APIKey == database.ConfiguredWorkersAIKey &&
			(gateway.WorkersAI == nil || accounts[0].BaseURL != gateway.WorkersAI.BaseURL.String()) {
			continue
		}
		var enabled []string
		if err := json.Unmarshal([]byte(accounts[0].EnabledModels), &enabled); err != nil {
			return nil, err
		}
		ids[i] = append(enabled, catalog.extra(node.ID, node.Prefix)...)
		if len(enabled) == 0 && fetch && accounts[0].APIKey != database.ConfiguredWorkersAIKey {
			wait.Go(func() { ids[i] = append(fetchModelIDs(ctx, node.Type, accounts[0]), ids[i]...) })
		}
	}
	wait.Wait()
	for i, node := range nodes {
		for _, id := range ids[i] {
			catalog.addChat(add, id, node.Prefix, node.ID)
		}
	}
	providers := gateway.oauthProviders()
	configuredClaude := gateway.ClaudeAPI != nil || gateway.ClaudePlatform != nil
	if configuredClaude && !slices.Contains(providers, "claude") {
		providers = append(providers, "claude")
	}
	for _, provider := range providers {
		if provider != "claude" || !configuredClaude {
			accounts, err := database.OAuthAccounts(ctx, provider)
			if err != nil {
				return nil, err
			}
			if len(accounts) == 0 {
				continue
			}
		}
		alias := map[string]string{"codex": "cx", "claude": "cc"}[provider]
		for _, id := range append(slices.Clone(staticModels[provider]), catalog.extra(provider, alias)...) {
			catalog.addChat(add, id, alias, provider)
		}
	}
	for _, name := range gateway.Models {
		add(name, "openai-compatible")
	}
	return models, nil
}

type modelCatalog struct {
	aliases  map[string]string
	custom   []customModel
	disabled map[string][]string
}

type customModel struct{ ProviderAlias, ID, Type string }

func loadCatalog(ctx context.Context) (modelCatalog, error) {
	catalog := modelCatalog{disabled: map[string][]string{}}
	var err error
	if catalog.aliases, err = database.ModelAliases(ctx); err != nil {
		return catalog, err
	}
	custom, err := database.CustomModels(ctx)
	if err != nil {
		return catalog, err
	}
	for _, raw := range custom {
		var model customModel
		if json.Unmarshal(raw, &model) == nil {
			catalog.custom = append(catalog.custom, model)
		}
	}
	disabled, err := database.DisabledModels(ctx)
	for provider, raw := range disabled {
		var ids []string
		if json.Unmarshal(raw, &ids) == nil {
			catalog.disabled[provider] = ids
		}
	}
	return catalog, err
}

// extra returns the custom and aliased models registered for a provider under any of its names.
func (catalog modelCatalog) extra(names ...string) []string {
	var ids []string
	for _, model := range catalog.custom {
		if slices.Contains(names, model.ProviderAlias) && (model.Type == "" || model.Type == "llm" || model.Type == "imageToText") {
			ids = append(ids, model.ID)
		}
	}
	var aliased []string
	for _, target := range catalog.aliases {
		if provider, id, ok := strings.Cut(target, "/"); ok && slices.Contains(names, provider) {
			aliased = append(aliased, id)
		}
	}
	slices.Sort(aliased)
	return append(ids, aliased...)
}

func (catalog modelCatalog) addChat(add func(id, owner string), id, prefix, provider string) {
	id = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(id, prefix+"/"), provider+"/"))
	registered := slices.ContainsFunc(catalog.custom, func(model customModel) bool {
		return model.ID == id && (model.ProviderAlias == prefix || model.ProviderAlias == provider)
	})
	if id == "" || (!registered && reNonChatModel.MatchString(strings.ToLower(id))) ||
		slices.Contains(catalog.disabled[prefix], id) || slices.Contains(catalog.disabled[provider], id) {
		return
	}
	add(prefix+"/"+id, prefix)
}

// fetchModelIDs asks a compatible provider for its models. A failure just lists none.
func fetchModelIDs(ctx context.Context, nodeType string, account database.ProviderAccount) []string {
	base, err := database.ProviderURL(account.BaseURL)
	if err != nil {
		return nil
	}
	target := base.JoinPath("models")
	if nodeType == "anthropic-compatible" {
		target.Path = strings.Replace(target.Path, "/messages/models", "/models", 1)
		target.RawPath = ""
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil
	}
	request.Header.Set(internalModelsFetch, "1")
	request.Header.Set("Authorization", "Bearer "+account.APIKey)
	if nodeType == "anthropic-compatible" {
		request.Header.Set("X-API-Key", account.APIKey)
		request.Header.Set("Anthropic-Version", "2023-06-01")
	}
	response, err := modelsClient.Do(request)
	if err != nil {
		return nil
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil
	}
	type entry struct{ ID, Name, Model string }
	var raw json.RawMessage
	if json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(&raw) != nil {
		return nil
	}
	var entries []entry
	if json.Unmarshal(raw, &entries) != nil {
		var wrapped struct{ Data, Models, Results []entry }
		if json.Unmarshal(raw, &wrapped) != nil {
			return nil
		}
		entries = slices.Concat(wrapped.Data, wrapped.Models, wrapped.Results)
	}
	var ids []string
	for _, model := range entries {
		for _, id := range []string{model.ID, model.Name, model.Model} {
			if id != "" {
				ids = append(ids, id)
				break
			}
		}
	}
	return ids
}
