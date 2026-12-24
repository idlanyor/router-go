package routes

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/routing"
	"go.laravel.com/web"

	"irengrouter/gateway/database"
)

func RegisterUsage(router *routing.Router) {
	usage := router.Prefix("/api/usage").Middleware(web.MiddlewareFunc(requireDashboard))
	usage.Get("/stats", usageStats("7d"))
	usage.Get("/history", usageStats("all"))
	usage.Get("/chart", usageChart)
	usage.Get("/request-logs", usageLogs)
	usage.Get("/logs", usageLogs)
	usage.Get("/stream", usageStream)
	usage.Get("/providers", usageProviders)
	usage.Get("/request-details", usageDetails)
	usage.Get("/request-details/{id}", usageRequestDetail)
}

var periodDays = map[string]int{"7d": 7, "30d": 30, "60d": 60, "90d": 90, "180d": 180, "1y": 365, "all": 365}

func usagePeriod(r *web.Request, fallback string) (string, bool) {
	value := r.URL.Query().Get("period")
	if value == "" {
		value = fallback
	}
	_, days := periodDays[value]
	return value, days || value == "today" || value == "24h"
}

func midnightUTC(t time.Time) time.Time {
	return t.UTC().Truncate(24 * time.Hour)
}

func usageSince(now time.Time, period string) string {
	switch period {
	case "all":
		return ""
	case "today":
		return midnightUTC(now).Format(usageTimestamp)
	case "24h":
		return now.Add(-24 * time.Hour).UTC().Format(usageTimestamp)
	default:
		return midnightUTC(now).AddDate(0, 0, 1-periodDays[period]).Format(usageTimestamp)
	}
}

type usageMetric struct {
	database.TokenCounts
	Requests int64   `json:"requests"`
	Cost     float64 `json:"cost"`
}

type usageDetail struct {
	usageMetric
	Provider     string `json:"provider,omitempty"`
	RawModel     string `json:"rawModel,omitempty"`
	Endpoint     string `json:"endpoint,omitempty"`
	ClientIP     string `json:"clientIp,omitempty"`
	KeyName      string `json:"keyName,omitempty"`
	AccountName  string `json:"accountName,omitempty"`
	ConnectionID string `json:"connectionId,omitempty"`
	LastUsed     string `json:"lastUsed"`
}

func addUsage(by map[string]usageDetail, key string, detail usageDetail, row database.UsageGroup) {
	if prior, ok := by[key]; ok {
		detail = prior
	}
	detail.LastUsed = max(detail.LastUsed, row.LastUsed)
	detail.Requests += row.Requests
	detail.Cost += row.Cost
	detail.TokenCounts.Add(row.TokenCounts)
	by[key] = detail
}

func usageStats(fallback string) web.Handler {
	return func(r *web.Request) *web.Response {
		period, ok := usagePeriod(r, fallback)
		if !ok {
			return dashboardError(http.StatusBadRequest, "Invalid period")
		}
		groups, err := database.UsageGroups(r.Context(), usageSince(time.Now(), period))
		if err != nil {
			return web.Fail(err)
		}
		recent, err := database.RecentUsage(r.Context(), 20)
		if err != nil {
			return web.Fail(err)
		}
		providers := map[string]usageDetail{}
		models := map[string]usageDetail{}
		keys := map[string]usageDetail{}
		endpoints := map[string]usageDetail{}
		addresses := map[string]usageDetail{}
		accounts := map[string]usageDetail{}
		var total usageMetric
		for _, row := range groups {
			total.Requests += row.Requests
			total.Cost += row.Cost
			total.TokenCounts.Add(row.TokenCounts)
			modelKey := row.Model + "|" + row.Provider
			ip := row.ClientIP
			if ip == "" {
				ip = "Unknown"
			}
			addUsage(providers, row.Provider, usageDetail{Provider: row.Provider}, row)
			addUsage(models, modelKey, usageDetail{Provider: row.Provider, RawModel: row.Model}, row)
			addUsage(keys, row.APIKeyID+"|"+modelKey, usageDetail{Provider: row.Provider, RawModel: row.Model, KeyName: row.APIKeyName}, row)
			addUsage(endpoints, row.Endpoint+"|"+modelKey, usageDetail{Provider: row.Provider, RawModel: row.Model, Endpoint: row.Endpoint}, row)
			addUsage(addresses, ip+"|"+modelKey, usageDetail{Provider: row.Provider, RawModel: row.Model, ClientIP: ip}, row)
			if row.AccountID != "" {
				addUsage(accounts, row.AccountID+"|"+modelKey, usageDetail{
					Provider: row.Provider, RawModel: row.Model, AccountName: row.AccountName, ConnectionID: row.AccountID,
				}, row)
			}
		}
		return web.JSON(map[string]any{
			"totalRequests": total.Requests, "totalPromptTokens": total.PromptTokens,
			"totalCompletionTokens": total.CompletionTokens, "totalCachedTokens": total.CachedTokens,
			"totalCost": total.Cost, "byProvider": providers, "byModel": models,
			"byApiKey": keys, "byEndpoint": endpoints, "byClientIp": addresses, "byAccount": accounts, "recentRequests": recent,
		})
	}
}

func usageChart(r *web.Request) *web.Response {
	period, ok := usagePeriod(r, "today")
	if !ok {
		return dashboardError(http.StatusBadRequest, "Invalid period")
	}
	now := time.Now().UTC()
	const day = 24 * time.Hour
	count, step, start := periodDays[period], day, midnightUTC(now)
	labelFormat := "Jan 2"
	switch period {
	case "today", "24h":
		count, step = 24, time.Hour
		labelFormat = "15:04"
		if period == "24h" {
			start = now.Truncate(time.Second).Add(-day)
		}
	default:
		start = start.AddDate(0, 0, 1-count)
	}
	end := start.Add(time.Duration(count) * step)
	rows, err := database.UsageBuckets(r.Context(), start.Format(usageTimestamp), end.Format(usageTimestamp), int64(step/time.Second))
	if err != nil {
		return web.Fail(err)
	}
	type point struct {
		Label  string  `json:"label"`
		Tokens int64   `json:"tokens"`
		Cost   float64 `json:"cost"`
	}
	series := make([]point, count)
	for i := range series {
		at := start.Add(time.Duration(i) * step)
		series[i].Label = at.Format(labelFormat)
	}
	for _, row := range rows {
		series[row.Bucket].Tokens = row.Tokens
		series[row.Bucket].Cost = row.Cost
	}
	return web.JSON(series)
}

func usageLogs(r *web.Request) *web.Response {
	limit := 200
	if value := r.URL.Query().Get("limit"); value != "" {
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > 1000 {
			return dashboardError(http.StatusBadRequest, "Limit must be between 1 and 1000")
		}
		limit = n
	}
	rows, err := database.RecentUsage(r.Context(), limit)
	if err != nil {
		return web.Fail(err)
	}
	logs := make([]string, 0, len(rows))
	for _, row := range rows {
		at, _ := time.Parse(usageTimestamp, row.Timestamp)
		model := strings.ReplaceAll(row.Model, "|", " ")
		key := strings.ReplaceAll(row.APIKeyName, "|", " ")
		if key == "" {
			key = "-"
		}
		logs = append(logs, fmt.Sprintf("%s | %s | %s | - | %d | %d | %s | %s",
			at.Format("02-01-2006 15:04:05"), model, strings.ToUpper(row.Provider),
			row.PromptTokens, row.CompletionTokens, strings.ToUpper(row.Status), key))
	}
	return web.JSON(logs)
}

func usageStream(r *web.Request) *web.Response {
	initial, err := database.RecentUsage(r.Context(), 20)
	if err != nil {
		return web.Fail(err)
	}
	stream := web.EventStream{
		WithoutEndEvent: true,
		Stream: func(send func(web.Event) error) error {
			if err := send(web.Event{Name: "message", Data: map[string]any{"recentRequests": initial}}); err != nil {
				return err
			}
			tick := time.NewTicker(3 * time.Second)
			defer tick.Stop()
			for {
				select {
				case <-r.Context().Done():
					return nil
				case <-tick.C:
					recent, err := database.RecentUsage(r.Context(), 20)
					if err != nil {
						return err
					}
					if !slices.Equal(initial, recent) {
						if err := send(web.Event{Name: "message", Data: map[string]any{"recentRequests": recent}}); err != nil {
							return err
						}
						initial = recent
					}
				}
			}
		},
	}
	return stream.Response()
}
