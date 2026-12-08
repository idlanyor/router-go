package commands

import (
	"context"
	"encoding/json"
	"io"
	"os"

	laravel "go.laravel.com"
	"go.laravel.com/console"

	"irengrouter/gateway/database"
)

type ImportOAuth struct{}

func (ImportOAuth) Name() string { return "oauth:import" }
func (ImportOAuth) Description() string {
	return "Store a separately authorized Codex or Claude OAuth account for the native gateway."
}
func (ImportOAuth) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "account", Description: "Path to the private OAuth account JSON file.", Required: true}}
}
func (ImportOAuth) Run(ctx context.Context, c *console.Console) error {
	file, err := os.Open(c.Args[0])
	if err != nil {
		return err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 64<<10))
	if err != nil {
		return err
	}
	var account database.OAuthAccountInput
	if err := json.Unmarshal(data, &account); err != nil {
		return err
	}
	if err := database.SaveOAuthAccount(ctx, account); err != nil {
		return err
	}
	c.Success("Native OAuth account stored.")
	return nil
}
