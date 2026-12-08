package database

import (
	"context"
	"net/http"

	"go.laravel.com/db"
)

var accountHealthMigration = db.Migration{
	Name: "0012_create_account_health",
	Run: func(ctx context.Context) error {
		_, err := db.Unprepared(ctx, `CREATE TABLE account_health (
			account_id TEXT PRIMARY KEY, status_code INTEGER NOT NULL, failed_at TEXT NOT NULL)`)
		return err
	},
}

// RecordAccountStatus remembers that an upstream rejected an account, until it succeeds again.
// Other failures, such as rate limits or bad requests, say nothing about the account itself.
func RecordAccountStatus(ctx context.Context, accountID string, status int) error {
	var err error
	switch {
	case status >= 200 && status < 300:
		_, err = db.Exec(ctx, "DELETE FROM account_health WHERE account_id = ?", accountID)
	case status == http.StatusUnauthorized || status == http.StatusPaymentRequired || status == http.StatusForbidden:
		_, err = db.Exec(ctx, `INSERT INTO account_health (account_id, status_code, failed_at) VALUES (?, ?, ?)
			ON CONFLICT(account_id) DO UPDATE SET status_code = excluded.status_code, failed_at = excluded.failed_at`,
			accountID, status, timestamp())
	}
	return err
}

// addHealth fills in the status fields the dashboard shows for each account.
func addHealth(ctx context.Context, connections []Connection) error {
	rows, err := db.Select[struct {
		AccountID  string `db:"account_id"`
		StatusCode int    `db:"status_code"`
		FailedAt   string `db:"failed_at"`
	}](ctx, "SELECT account_id, status_code, failed_at FROM account_health")
	if err != nil {
		return err
	}
	for i := range connections {
		connections[i].TestStatus = "active"
		for _, row := range rows {
			if row.AccountID == connections[i].ID {
				connections[i].TestStatus, connections[i].ErrorCode, connections[i].LastErrorAt = "error", row.StatusCode, row.FailedAt
			}
		}
	}
	return nil
}
