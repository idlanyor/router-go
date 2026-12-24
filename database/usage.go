package database

import (
	"context"
	"strings"

	"go.laravel.com/db"
)

var Migrations = []db.Migration{keysMigration, usageMigration, legacyImportMigration, providerRoutingMigration, comboRoutingMigration, oauthMigration, managedComboMigration, modelCatalogMigration, oauthOwnershipMigration, oauthFlowMigration, oauthManagementMigration, accountHealthMigration, providerAdminMigration}

var usageMigration = db.Migration{
	Name: "0002_create_gateway_usage",
	Run: func(ctx context.Context) error {
		_, err := db.Unprepared(ctx, `
			CREATE TABLE gateway_usage (
				id INTEGER PRIMARY KEY,
				timestamp TEXT NOT NULL,
				provider TEXT NOT NULL,
				model TEXT NOT NULL,
				endpoint TEXT NOT NULL,
				client_ip TEXT NOT NULL,
				api_key_id TEXT NOT NULL,
				api_key_name TEXT NOT NULL,
				status TEXT NOT NULL,
				duration_ms INTEGER NOT NULL,
				prompt_tokens INTEGER NOT NULL,
				completion_tokens INTEGER NOT NULL,
				cached_tokens INTEGER NOT NULL
			);
			CREATE INDEX gateway_usage_timestamp_idx ON gateway_usage(timestamp);
		`)
		return err
	},
}

type TokenCounts struct {
	PromptTokens     int64 `json:"promptTokens" db:"prompt_tokens"`
	CompletionTokens int64 `json:"completionTokens" db:"completion_tokens"`
	CachedTokens     int64 `json:"cachedTokens" db:"cached_tokens"`
}

func (tokens *TokenCounts) Add(other TokenCounts) {
	tokens.PromptTokens += other.PromptTokens
	tokens.CompletionTokens += other.CompletionTokens
	tokens.CachedTokens += other.CachedTokens
}

type UsageEntry struct {
	TokenCounts
	ID          int64   `json:"id"`
	Timestamp   string  `json:"timestamp"`
	Provider    string  `json:"provider"`
	Model       string  `json:"model"`
	Endpoint    string  `json:"endpoint"`
	ClientIP    string  `json:"clientIp" db:"client_ip"`
	APIKeyID    string  `json:"-" db:"api_key_id"`
	APIKeyName  string  `json:"apiKeyName" db:"api_key_name"`
	Status      string  `json:"status"`
	DurationMS  int64   `json:"durationMs" db:"duration_ms"`
	Cost        float64 `json:"cost"`
	AccountID   string  `json:"-"`
	AccountName string  `json:"-"`
}

// The key's current name wins, so a renamed key shows its new name in old rows.
const usageColumns = "id, timestamp, provider, model, endpoint, client_ip, status, duration_ms, prompt_tokens, completion_tokens, cached_tokens, cost, " +
	"COALESCE((SELECT k.name FROM api_keys AS k WHERE k.id = gateway_usage.api_key_id), api_key_name) AS api_key_name"

func RecordUsage(ctx context.Context, entry UsageEntry) error {
	_, err := db.Exec(ctx, `INSERT INTO gateway_usage
		(timestamp, provider, model, endpoint, client_ip, api_key_id, api_key_name, status, duration_ms, account_id, account_name,
		 prompt_tokens, completion_tokens, cached_tokens)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, entry.Timestamp, entry.Provider,
		entry.Model, entry.Endpoint, entry.ClientIP, entry.APIKeyID, entry.APIKeyName, entry.Status, entry.DurationMS, entry.AccountID, entry.AccountName,
		entry.PromptTokens, entry.CompletionTokens, entry.CachedTokens)
	return err
}

func RecentUsage(ctx context.Context, limit int) ([]UsageEntry, error) {
	rows, err := db.Select[UsageEntry](ctx, `
		SELECT `+usageColumns+` FROM gateway_usage ORDER BY id DESC LIMIT ?`, limit)
	if rows == nil {
		rows = []UsageEntry{}
	}
	return rows, err
}

type UsageFilters struct {
	Provider, Model, Status, Since, Until string
}

func UsagePage(ctx context.Context, filters UsageFilters, limit, offset int) ([]UsageEntry, int64, error) {
	var conditions []string
	var args []any
	for _, filter := range []struct{ condition, value string }{
		{"provider = ?", filters.Provider},
		{"model = ?", filters.Model},
		{"status = ?", filters.Status},
		{"timestamp >= ?", filters.Since},
		{"timestamp <= ?", filters.Until},
	} {
		if filter.value != "" {
			conditions = append(conditions, filter.condition)
			args = append(args, filter.value)
		}
	}
	from := " FROM gateway_usage"
	if len(conditions) != 0 {
		from += " WHERE " + strings.Join(conditions, " AND ")
	}
	total, err := db.SelectOne[int64](ctx, "SELECT COUNT(*)"+from, args...)
	if err != nil {
		return nil, 0, err
	}
	rows, err := db.Select[UsageEntry](ctx, "SELECT "+usageColumns+from+" ORDER BY id DESC LIMIT ? OFFSET ?", append(args, limit, offset)...)
	return rows, total, err
}

func UsageByID(ctx context.Context, id int64) (UsageEntry, error) {
	return db.SelectOne[UsageEntry](ctx, "SELECT "+usageColumns+" FROM gateway_usage WHERE id = ?", id)
}

func UsageProviders(ctx context.Context) ([]string, error) {
	return db.Select[string](ctx, "SELECT DISTINCT provider FROM gateway_usage ORDER BY provider")
}

type UsageGroup struct {
	TokenCounts
	Provider    string
	Model       string
	Endpoint    string
	ClientIP    string `db:"client_ip"`
	APIKeyID    string `db:"api_key_id"`
	APIKeyName  string `db:"api_key_name"`
	AccountID   string `db:"account_id"`
	AccountName string `db:"account_name"`
	LastUsed    string `db:"last_used"`
	Requests    int64
	Cost        float64
}

func UsageGroups(ctx context.Context, since string) ([]UsageGroup, error) {
	return db.Select[UsageGroup](ctx, `
		SELECT u.provider, u.model, u.endpoint, u.client_ip, u.api_key_id,
			COALESCE(k.name, MAX(u.api_key_name)) AS api_key_name, MAX(u.timestamp) AS last_used,
			u.account_id, MAX(u.account_name) AS account_name, SUM(u.cost) AS cost,
			COUNT(*) AS requests, SUM(u.prompt_tokens) AS prompt_tokens,
			SUM(u.completion_tokens) AS completion_tokens, SUM(u.cached_tokens) AS cached_tokens
		FROM gateway_usage AS u LEFT JOIN api_keys AS k ON k.id = u.api_key_id
		WHERE u.timestamp >= ?
		GROUP BY u.provider, u.model, u.endpoint, u.client_ip, u.api_key_id, u.account_id`, since)
}

type UsageBucket struct {
	Bucket int
	Tokens int64
	Cost   float64
}

func UsageBuckets(ctx context.Context, since, until string, seconds int64) ([]UsageBucket, error) {
	return db.Select[UsageBucket](ctx, `
		SELECT (UNIXEPOCH(timestamp) - UNIXEPOCH(?)) / ? AS bucket,
			SUM(prompt_tokens + completion_tokens) AS tokens, SUM(cost) AS cost
		FROM gateway_usage WHERE timestamp >= ? AND timestamp < ? GROUP BY bucket`,
		since, seconds, since, until)
}
