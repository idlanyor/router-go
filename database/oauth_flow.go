package database

import (
	"context"
	"time"

	"go.laravel.com/db"
)

var oauthFlowMigration = db.Migration{
	Name: "0010_create_dashboard_oauth_flows",
	Run: func(ctx context.Context) error {
		_, err := db.Unprepared(ctx, `
			CREATE TABLE dashboard_oauth_flows (
				state_hash TEXT PRIMARY KEY,
				provider TEXT NOT NULL,
				session_hash TEXT NOT NULL,
				challenge TEXT NOT NULL,
				redirect_uri TEXT NOT NULL,
				expires_at INTEGER NOT NULL
			);
			CREATE INDEX dashboard_oauth_flows_expiry ON dashboard_oauth_flows(expires_at);
		`)
		return err
	},
}

type OAuthFlow struct {
	StateHash, Provider, SessionHash, Challenge, RedirectURI string
}

func SaveOAuthFlow(ctx context.Context, flow OAuthFlow, expires time.Time) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		if _, err := db.Exec(ctx, `DELETE FROM dashboard_oauth_flows WHERE expires_at <= UNIXEPOCH()`); err != nil {
			return err
		}
		_, err := db.Exec(ctx, `INSERT INTO dashboard_oauth_flows
			(state_hash, provider, session_hash, challenge, redirect_uri, expires_at)
			VALUES (?, ?, ?, ?, ?, ?)`, flow.StateHash, flow.Provider, flow.SessionHash, flow.Challenge, flow.RedirectURI, expires.Unix())
		return err
	})
}

func ConsumeOAuthFlow(ctx context.Context, flow OAuthFlow) (bool, error) {
	result, err := db.Exec(ctx, `DELETE FROM dashboard_oauth_flows
		WHERE state_hash = ? AND provider = ? AND session_hash = ? AND challenge = ? AND redirect_uri = ?
		AND expires_at > UNIXEPOCH()`, flow.StateHash, flow.Provider, flow.SessionHash, flow.Challenge, flow.RedirectURI)
	if err != nil {
		return false, err
	}
	removed, err := result.RowsAffected()
	return removed == 1, err
}
