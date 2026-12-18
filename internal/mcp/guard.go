package mcp

import (
	"context"
	"time"

	"github.com/zweiundeins/tickit/internal/api"
)

// APIGuard is the JSON routes' guard as a Guard, so a token has one budget
// per class and one set of kept answers on both (FR-154.3).
func APIGuard(g *api.Guard) Guard { return apiGuard{g} }

type apiGuard struct{ g *api.Guard }

func (a apiGuard) Limit(t api.Token, c api.Class) (time.Duration, bool) {
	return a.g.Allow(t, c)
}

func (a apiGuard) Once(ctx context.Context, c api.Caller, req api.Request, fn func(context.Context) api.Reply) (api.Reply, error) {
	return a.g.Once(ctx, c, req, func(ctx context.Context, _ api.Caller) api.Reply { return fn(ctx) })
}
