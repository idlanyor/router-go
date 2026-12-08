package commands

import (
	"context"
	"errors"

	laravel "go.laravel.com"
	"go.laravel.com/console"

	"irengrouter/gateway/database"
)

type TakeOverOAuth struct{}

func (TakeOverOAuth) Name() string { return "oauth:take-over" }
func (TakeOverOAuth) Description() string {
	return "Let the gateway refresh imported OAuth accounts. Run only after Bun has stopped."
}
func (TakeOverOAuth) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "confirmation", Description: "Type bun-stopped to confirm Bun no longer refreshes these accounts.", Required: true}}
}
func (TakeOverOAuth) Run(ctx context.Context, c *console.Console) error {
	if c.Args[0] != "bun-stopped" {
		return errors.New("stop Bun, import a final snapshot, then run: oauth:take-over bun-stopped")
	}
	count, err := database.TakeOverOAuthRefresh(ctx)
	if err != nil {
		return err
	}
	c.Successf("The gateway now refreshes %d imported OAuth accounts.", count)
	return nil
}
