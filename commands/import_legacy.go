package commands

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/console"

	"irengrouter/gateway/database"
)

type ImportLegacy struct{}

func (ImportLegacy) Name() string { return "legacy:import" }

func (ImportLegacy) Description() string {
	return "Import API keys, usage, and supported custom providers from an IrengRouter Bun SQLite snapshot."
}

func (ImportLegacy) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "snapshot", Description: "Path to a consistent Bun SQLite backup.", Required: true}}
}

func (ImportLegacy) Run(ctx context.Context, c *console.Console) error {
	counts, err := database.ImportLegacy(ctx, c.Args[0])
	if err != nil {
		return err
	}
	c.Successf("Imported %d API keys, %d usage records, %d custom provider accounts, %d combos, and %d OAuth accounts (refresh off).", counts.Keys, counts.Usage, counts.ProviderAccounts, counts.Combos, counts.OAuthAccounts)
	return nil
}
