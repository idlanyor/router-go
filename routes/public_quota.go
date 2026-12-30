package routes

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"

	"go.laravel.com/web"

	"irengrouter/gateway/database"
)

type publicLimit struct {
	Name      string  `json:"name"`
	Remaining float64 `json:"remaining"`
	ResetAt   any     `json:"resetAt"`
}

// publicAccount is everything an anonymous visitor learns about an account.
// Account IDs, names (often an email address) and plans stay in the dashboard.
type publicAccount struct {
	Provider  string        `json:"provider"`
	Label     string        `json:"label"`
	CheckedAt *time.Time    `json:"checkedAt"`
	Limits    []publicLimit `json:"limits"`
}

// The dashboard's row names, which quotaVisibility refers to. Claude rows keep their own names.
var codexLimitNames = map[string]string{
	"session": "5h", "weekly": "Weekly", "review_session": "Review (5h)", "review_weekly": "Review (Weekly)",
	"spark_session": "Spark (5h)", "spark_weekly": "Spark (Weekly)",
}

var publicLimitOrder = []string{"5h", "session (5h)", "Weekly", "weekly (7d)"}

func (s *quotaService) publicQuota(r *web.Request) *web.Response {
	// A visitor leaving must not cancel the reading that others wait for.
	ctx := context.WithoutCancel(r.Context())
	connections, err := database.ListConnections(ctx, s.gateway.oauthProviders())
	if err != nil {
		return web.Fail(err)
	}
	connections = slices.DeleteFunc(connections, func(c database.Connection) bool {
		return c.AuthType != "oauth" || !c.IsActive
	})
	slices.SortStableFunc(connections, func(a, b database.Connection) int { return a.Priority - b.Priority })
	raw, err := database.QuotaVisibility(ctx)
	if err != nil {
		return web.Fail(err)
	}
	visibility := map[string]struct {
		Hidden []string `json:"hidden"`
	}{}
	if err := json.Unmarshal(raw, &visibility); err != nil {
		return web.Fail(err)
	}
	s.refreshPublic(ctx, connections)

	accounts := []publicAccount{}
	count := map[string]int{}
	for _, connection := range connections {
		count[connection.Provider]++
		label := cmp.Or(map[string]string{"claude": "Claude", "codex": "Codex"}[connection.Provider], connection.Provider)
		account := publicAccount{
			Provider: connection.Provider, Label: fmt.Sprintf("%s %d", label, count[connection.Provider]), Limits: []publicLimit{},
		}
		if entry, found := s.cached(connection.ID); found {
			at := entry.at.UTC()
			account.CheckedAt = &at
			account.Limits = publicLimits(connection.Provider, entry.result, visibility[connection.Provider].Hidden)
		}
		accounts = append(accounts, account)
	}
	return web.JSON(map[string]any{"accounts": accounts}).WithHeader("Cache-Control", "no-store")
}

// refreshPublic reads stale accounts upstream. Each account is tried at most once per
// quotaCacheTime, even after a failure, so visitors cannot use up the rate limit.
func (s *quotaService) refreshPublic(ctx context.Context, connections []database.Connection) {
	s.publicMu.Lock()
	defer s.publicMu.Unlock()
	var reads sync.WaitGroup
	for _, connection := range connections {
		id := connection.ID
		if entry, found := s.cached(id); found && time.Since(entry.at) < quotaCacheTime || time.Since(s.publicTried[id]) < quotaCacheTime {
			continue
		}
		s.publicTried[id] = time.Now()
		name, provider, ok := s.account(ctx, id)
		if !ok {
			continue
		}
		reads.Go(func() { _, _, _ = s.read(ctx, id, name, provider) })
	}
	reads.Wait()
}

func publicLimits(provider string, result map[string]any, hidden []string) []publicLimit {
	limits := []publicLimit{}
	quotas, _ := result["quotas"].(map[string]any)
	for key, value := range quotas {
		quota := object(value)
		name := key
		if provider == "codex" {
			name = cmp.Or(codexLimitNames[key], key)
		}
		if quota == nil || slices.Contains(hidden, name) {
			continue
		}
		remaining, _ := quota["remaining"].(float64)
		limits = append(limits, publicLimit{Name: name, Remaining: remaining, ResetAt: quota["resetAt"]})
	}
	rank := func(name string) int {
		if i := slices.Index(publicLimitOrder, name); i >= 0 {
			return i
		}
		return len(publicLimitOrder)
	}
	slices.SortFunc(limits, func(a, b publicLimit) int {
		return cmp.Or(rank(a.Name)-rank(b.Name), cmp.Compare(a.Name, b.Name))
	})
	return limits
}
