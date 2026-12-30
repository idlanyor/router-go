package routes

// The dashboard's Quota page. Parsing follows api/src/open-sse/services/usage/.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.laravel.com/routing"
	"go.laravel.com/web"

	"irengrouter/gateway/database"
)

// The usage endpoints rate-limit quickly, so reads are cached per account.
const quotaCacheTime = 5 * time.Minute

type quotaEntry struct {
	result map[string]any
	at     time.Time
}

type quotaService struct {
	gateway Gateway
	client  *http.Client
	mu      sync.Mutex
	cache   map[string]quotaEntry

	// publicMu lets one public visitor at a time read upstream, and guards publicTried.
	publicMu    sync.Mutex
	publicTried map[string]time.Time
}

func (gateway Gateway) registerQuota(public, router *routing.Router) {
	service := &quotaService{
		gateway: gateway, cache: map[string]quotaEntry{}, publicTried: map[string]time.Time{},
		client: &http.Client{
			Timeout:       15 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
	public.Get("/api/public/quota", service.publicQuota)
	router.Get("/api/providers/client", gateway.quotaConnections)
	router.Get("/api/usage/{connection}", service.usage)
	// A named segment keeps /api/usage/request-details/{id} the more specific route.
	router.Get("/api/usage/{connection}/{resource}", service.resetCredits)
}

// quotaConnections pages through the accounts that report a quota.
func (gateway Gateway) quotaConnections(r *web.Request) *web.Response {
	all, err := database.ListConnections(r.Context(), gateway.oauthProviders())
	if err != nil {
		return web.Fail(err)
	}
	eligible := slices.DeleteFunc(all, func(c database.Connection) bool { return c.AuthType != "oauth" })
	query := r.URL.Query()
	provider, status := query.Get("provider"), query.Get("accountStatus")
	options := []string{}
	filtered := []database.Connection{}
	providerTotal := 0
	for _, connection := range eligible {
		if !slices.Contains(options, connection.Provider) {
			options = append(options, connection.Provider)
		}
		if provider != "" && provider != "all" && connection.Provider != provider {
			continue
		}
		providerTotal++
		if status == "active" && !connection.IsActive || status == "inactive" && connection.IsActive {
			continue
		}
		filtered = append(filtered, connection)
	}
	slices.Sort(options)
	slices.SortStableFunc(filtered, func(a, b database.Connection) int { return a.Priority - b.Priority })
	size, _ := strconv.Atoi(query.Get("pageSize"))
	if size < 1 {
		size = 20
	}
	size = min(size, 100)
	pages := max(1, (len(filtered)+size-1)/size)
	page, _ := strconv.Atoi(query.Get("page"))
	page = min(max(1, page), pages)
	start := min((page-1)*size, len(filtered))
	return web.JSON(map[string]any{
		"connections": filtered[start:min(start+size, len(filtered))], "providerOptions": options,
		"pagination": map[string]int{"page": page, "pageSize": size, "total": len(filtered), "totalPages": pages},
		"totals":     map[string]int{"eligibleConnections": len(eligible), "providerFilteredConnections": providerTotal},
	})
}

// account returns the provider configuration for a dashboard connection ID.
func (s *quotaService) account(ctx context.Context, id string) (string, *OAuthProvider, bool) {
	connection, err := database.OAuthConnection(ctx, id)
	if err != nil {
		return "", nil, false
	}
	provider := s.gateway.CodexOAuth
	if connection.Provider == "claude" {
		provider = s.gateway.ClaudeOAuth
	}
	return connection.Provider, provider, provider != nil
}

// get calls a usage endpoint, refreshing the token once if it is rejected.
func (s *quotaService) get(ctx context.Context, id, name string, provider *OAuthProvider, path string) (map[string]any, int, error) {
	credentials, err := oauthAccess(ctx, provider, id, "")
	if err != nil {
		return nil, 0, err
	}
	target := provider.BaseURL.JoinPath("..", "wham", path)
	if name == "claude" {
		target = provider.BaseURL.JoinPath("..", "api", "oauth", path)
	}
	for retried := false; ; retried = true {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
		if err != nil {
			return nil, 0, err
		}
		request.Header.Set("Authorization", "Bearer "+credentials.AccessToken)
		request.Header.Set("Accept", "application/json")
		if name == "claude" {
			request.Header.Set("Anthropic-Beta", "oauth-2025-04-20")
			request.Header.Set("Anthropic-Version", "2023-06-01")
		} else if credentials.AccountID != "" {
			request.Header.Set("ChatGPT-Account-ID", credentials.AccountID)
		}
		response, err := s.client.Do(request)
		if err != nil {
			return nil, 0, err
		}
		var data map[string]any
		decodeErr := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&data)
		response.Body.Close()
		if response.StatusCode == http.StatusUnauthorized && !retried {
			if renewed, err := oauthAccess(ctx, provider, id, credentials.AccessToken); err == nil {
				credentials = renewed
				continue
			}
		}
		if response.StatusCode != http.StatusOK {
			return nil, response.StatusCode, nil
		}
		return data, response.StatusCode, decodeErr
	}
}

func (s *quotaService) usage(r *web.Request) *web.Response {
	id := r.PathValue("connection")
	name, provider, ok := s.account(r.Context(), id)
	if !ok {
		return dashboardError(http.StatusNotFound, "Connection not found")
	}
	cached, found := s.cached(id)
	if found && r.URL.Query().Get("force") != "1" && time.Since(cached.at) < quotaCacheTime {
		return web.JSON(cached.result)
	}
	entry, status, err := s.read(r.Context(), id, name, provider)
	if err != nil || status != http.StatusOK {
		// Prefer the last good reading over a passing failure.
		if found {
			return web.JSON(cached.result)
		}
		label := map[string]string{"claude": "Claude", "codex": "Codex"}[name]
		reason := fmt.Sprintf("status %d", status)
		if err != nil {
			reason = "no usable credentials or response"
		}
		return web.JSON(map[string]string{"message": label + " connected. Usage is unavailable (" + reason + ")."})
	}
	return web.JSON(entry.result)
}

func (s *quotaService) cached(id string) (quotaEntry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, found := s.cache[id]
	return entry, found
}

// read fetches an account's quota upstream and caches it when that succeeds.
func (s *quotaService) read(ctx context.Context, id, name string, provider *OAuthProvider) (quotaEntry, int, error) {
	data, status, err := s.get(ctx, id, name, provider, "usage")
	if err != nil || status != http.StatusOK {
		return quotaEntry{}, status, err
	}
	entry := quotaEntry{at: time.Now()}
	if name == "claude" {
		entry.result = claudeQuota(data)
	} else {
		entry.result = codexQuota(data)
	}
	s.mu.Lock()
	s.cache[id] = entry
	s.mu.Unlock()
	return entry, status, nil
}

func (s *quotaService) resetCredits(r *web.Request) *web.Response {
	id := r.PathValue("connection")
	name, provider, ok := s.account(r.Context(), id)
	if !ok || name != "codex" || r.PathValue("resource") != "codex-reset-credits" {
		return dashboardError(http.StatusNotFound, "Codex connection not found")
	}
	data, status, err := s.get(r.Context(), id, name, provider, "rate-limit-reset-credits")
	if err != nil || status != http.StatusOK {
		return dashboardError(http.StatusBadGateway, "Codex reset credits are unavailable")
	}
	credits := []map[string]any{}
	list, _ := data["credits"].([]any)
	for _, entry := range list {
		credit, _ := entry.(map[string]any)
		status, _ := credit["status"].(string)
		if status == "" {
			status = "unknown"
		}
		credits = append(credits, map[string]any{
			"status": status, "grantedAt": resetTime(credit["granted_at"]), "expiresAt": resetTime(credit["expires_at"]),
		})
	}
	return web.JSON(map[string]any{"availableCount": max(0, number(data["available_count"])), "credits": credits})
}

func number(value any) float64 {
	switch v := value.(type) {
	case float64:
		return v
	case string:
		parsed, _ := strconv.ParseFloat(strings.TrimSpace(v), 64)
		return parsed
	}
	return 0
}

// resetTime accepts Unix seconds, Unix milliseconds, or an ISO date.
func resetTime(value any) any {
	var at time.Time
	if text, ok := value.(string); ok && strings.Contains(text, "-") {
		parsed, err := time.Parse(time.RFC3339Nano, text)
		if err != nil {
			return nil
		}
		at = parsed
	} else if n := int64(number(value)); n > 0 {
		if n < 1e12 {
			n *= 1000
		}
		at = time.UnixMilli(n)
	} else {
		return nil
	}
	return at.UTC().Format("2006-01-02T15:04:05.000Z")
}

func percentQuota(used float64, reset any) map[string]any {
	used = max(0, min(100, used))
	return map[string]any{"used": used, "total": 100, "remaining": 100 - used,
		"remainingPercentage": 100 - used, "resetAt": resetTime(reset), "unlimited": false}
}

func claudeQuota(data map[string]any) map[string]any {
	quotas := map[string]any{}
	window := func(name, key string) {
		entry, _ := data[key].(map[string]any)
		if used, ok := entry["utilization"].(float64); ok {
			quotas[name] = percentQuota(used, entry["resets_at"])
		}
	}
	window("session (5h)", "five_hour")
	window("weekly (7d)", "seven_day")
	for key := range data {
		if model, ok := strings.CutPrefix(key, "seven_day_"); ok {
			if strings.HasPrefix(model, "fable") {
				model = "fable"
			}
			window("weekly "+model+" (7d)", key)
		} else if key == "fable" || key == "fable_5" || key == "fable_5_1" {
			window("weekly fable (7d)", key)
		}
	}
	if weekly, ok := data["seven_day"].(map[string]any); ok && quotas["weekly fable (7d)"] == nil {
		if _, ok := weekly["utilization"].(float64); ok {
			quotas["weekly fable (7d)"] = percentQuota(0, weekly["resets_at"])
		}
	}
	return map[string]any{"plan": "Claude Code", "extraUsage": data["extra_usage"], "quotas": quotas}
}

func object(values ...any) map[string]any {
	for _, value := range values {
		if m, ok := value.(map[string]any); ok {
			return m
		}
	}
	return nil
}

func codexQuota(data map[string]any) map[string]any {
	byID := object(data["rate_limits_by_limit_id"])
	// named finds an additional limit whose identifier contains the word.
	named := func(word string) map[string]any {
		list, _ := data["additional_rate_limits"].([]any)
		for _, entry := range list {
			limit := object(entry)
			id := strings.ToLower(fmt.Sprint(limit["limit_name"], " ", limit["metered_feature"], " ", limit["id"]))
			if strings.Contains(id, word) {
				return limit
			}
		}
		return nil
	}
	review := object(data["code_review_rate_limit"], data["review_rate_limit"], byID["code_review"], byID["codex_review"], byID["review"], named("review"))
	spark := object(data["spark_rate_limit"], byID["gpt-5.3-codex-spark"], byID["spark"], named("spark"))
	quotas := map[string]any{}
	reached := map[string]bool{}
	for prefix, snapshot := range map[string]map[string]any{
		"": object(data["rate_limit"], data["rate_limits"], byID["codex"]), "review_": review, "spark_": spark,
	} {
		body := object(snapshot["rate_limit"], snapshot)
		reached[prefix], _ = body["limit_reached"].(bool)
		for suffix, window := range map[string]map[string]any{
			"session": object(body["primary_window"], body["primary"]),
			"weekly":  object(body["secondary_window"], body["secondary"]),
		} {
			if window == nil {
				continue
			}
			used := window["used_percent"]
			if used == nil {
				used = window["percent_used"]
			}
			reset := window["reset_at"]
			if reset == nil {
				reset = window["resets_at"]
			}
			quotas[prefix+suffix] = percentQuota(number(used), reset)
		}
	}
	plan, _ := data["plan_type"].(string)
	if plan == "" {
		plan = "unknown"
	}
	credits := object(data["rate_limit_reset_credits"])
	return map[string]any{
		"plan": plan, "quotas": quotas, "limitReached": reached[""], "reviewLimitReached": reached["review_"],
		"sparkLimitReached": reached["spark_"], "resetCredits": map[string]any{"availableCount": max(0, number(credits["available_count"]))},
	}
}
