package routes

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"

	"irengrouter/gateway/database"
)

var errComboUnavailable = errors.New("combo requires a supported strategy and models on compatible native providers")

type modelRoute struct {
	provider, model string
	accounts        []providerTarget
	bridge          bool // the client's API differs from the provider's
}

// servedRoute describes the upstream request that produced the response.
type servedRoute struct {
	provider string
	bridge   *bridge
	body     []byte // the Chat request, when the response needs translating
}

type comboRotation struct {
	mu    sync.Mutex
	state map[string]comboPosition
}

type comboPosition struct {
	models                   string
	stickyLimit, index, used int
}

func (rotation *comboRotation) next(combo *database.ComboRoute, count int) int {
	rotation.mu.Lock()
	defer rotation.mu.Unlock()
	state := rotation.state[combo.Name]
	limit := max(1, combo.StickyLimit)
	if state.models != combo.Models || state.stickyLimit != limit {
		state = comboPosition{models: combo.Models, stickyLimit: limit}
	}
	index := state.index % count
	state.index = index
	state.used++
	if state.used >= limit {
		state.index = (index + 1) % count
		state.used = 0
	}
	rotation.state[combo.Name] = state
	return index
}

func (rotation *comboRotation) resolve(ctx context.Context, gateway Gateway, model, path string, fallback Upstream) ([]modelRoute, error) {
	combo, err := database.ComboByName(ctx, model)
	if err != nil {
		return nil, err
	}
	if combo == nil {
		route, err := gateway.resolveModelRoute(ctx, model, path, fallback)
		return []modelRoute{route}, err
	}
	if combo.Strategy != "fallback" && combo.Strategy != "round-robin" {
		return nil, errComboUnavailable
	}
	var members []string
	if err := json.Unmarshal([]byte(combo.Models), &members); err != nil {
		return nil, errComboUnavailable
	}
	plans := make([]modelRoute, 0, len(members))
	for _, member := range members {
		route, err := gateway.resolveModelRoute(ctx, strings.TrimSpace(member), path, Upstream{})
		switch {
		case route.provider == "" && (err == nil || errors.Is(err, errProviderUnavailable)):
			return nil, errComboUnavailable
		case errors.Is(err, errProviderUnavailable):
			// A known model with no eligible account can fall through to the next member.
			continue
		case err != nil:
			return nil, err
		}
		plans = append(plans, route)
	}
	if len(plans) == 0 {
		return nil, errProviderUnavailable
	}
	if combo.Strategy == "round-robin" && len(plans) > 1 {
		index := rotation.next(combo, len(plans))
		plans = append(plans[index:len(plans):len(plans)], plans[:index]...)
	}
	return plans, nil
}
