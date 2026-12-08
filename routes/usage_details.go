package routes

import (
	"net/http"
	"strconv"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"irengrouter/gateway/database"
)

type requestDetail struct {
	database.UsageEntry
	Status  string           `json:"status"`
	Tokens  map[string]int64 `json:"tokens"`
	Latency map[string]int64 `json:"latency"`
}

func detailFor(row database.UsageEntry) requestDetail {
	status := row.Status
	if status == "ok" {
		status = "success"
	}
	return requestDetail{
		UsageEntry: row,
		Status:     status,
		Tokens: map[string]int64{
			"prompt_tokens": row.PromptTokens, "completion_tokens": row.CompletionTokens, "cached_tokens": row.CachedTokens,
		},
		Latency: map[string]int64{"total": row.DurationMS},
	}
}

func usageDetails(r *web.Request) *web.Response {
	query := r.URL.Query()
	page, err := pageParam(query.Get("page"), 1, 1_000_000)
	if err != nil {
		return dashboardError(http.StatusBadRequest, "Invalid page")
	}
	pageSize, err := pageParam(query.Get("pageSize"), 20, 100)
	if err != nil {
		return dashboardError(http.StatusBadRequest, "Invalid page size")
	}
	start, err := usageDate(query.Get("startDate"))
	if err != nil {
		return dashboardError(http.StatusBadRequest, "Invalid start date")
	}
	end, err := usageDate(query.Get("endDate"))
	if err != nil || (end != "" && start > end) {
		return dashboardError(http.StatusBadRequest, "Invalid end date")
	}
	status := query.Get("status")
	if status == "success" {
		status = "ok"
	}
	rows, total, err := database.UsagePage(r.Context(), database.UsageFilters{
		Provider: query.Get("provider"), Model: query.Get("model"), Status: status, Since: start, Until: end,
	}, pageSize, (page-1)*pageSize)
	if err != nil {
		return web.Fail(err)
	}
	details := make([]requestDetail, 0, len(rows))
	for _, row := range rows {
		details = append(details, detailFor(row))
	}
	return web.JSON(map[string]any{
		"details": details,
		"pagination": map[string]any{
			"page": page, "pageSize": pageSize, "totalItems": total, "totalPages": (total + int64(pageSize) - 1) / int64(pageSize),
		},
	})
}

func usageRequestDetail(r *web.Request) *web.Response {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		return dashboardError(http.StatusNotFound, "Detail not found")
	}
	row, err := database.UsageByID(r.Context(), id)
	if db.IsNotFound(err) {
		return dashboardError(http.StatusNotFound, "Detail not found")
	}
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(detailFor(row))
}

func usageProviders(r *web.Request) *web.Response {
	rows, err := database.UsageProviders(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	providers := make([]map[string]string, 0, len(rows))
	for _, provider := range rows {
		name := provider
		if provider == "openai-compatible" {
			name = "OpenAI-compatible"
		}
		providers = append(providers, map[string]string{"id": provider, "name": name})
	}
	return web.JSON(map[string]any{"providers": providers})
}

func pageParam(value string, fallback, maximum int) (int, error) {
	if value == "" {
		return fallback, nil
	}
	number, err := strconv.Atoi(value)
	if err != nil || number < 1 || number > maximum {
		return 0, strconv.ErrRange
	}
	return number, nil
}

func usageDate(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	date, err := time.Parse(time.RFC3339, value)
	if err != nil {
		date, err = time.ParseInLocation("2006-01-02T15:04", value, time.Local)
	}
	if err != nil {
		return "", err
	}
	return date.UTC().Format(usageTimestamp), nil
}
