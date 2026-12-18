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

var apiClasses = map[Class]api.Class{ClassRead: api.ClassRead, ClassCreate: api.ClassCreate, ClassWrite: api.ClassWrite}

func (a apiGuard) Limit(t api.Token, c Class) (time.Duration, bool) {
	return a.g.Allow(t, apiClasses[c])
}

func (a apiGuard) Once(ctx context.Context, c api.Caller, req api.Request, fn func(context.Context) Answer) (Answer, error) {
	r, err := a.g.Once(ctx, c, req, func(ctx context.Context, _ api.Caller) api.Reply {
		an := fn(ctx)
		return api.Reply{Status: an.Status, Body: an.Body}
	})
	return Answer{Status: r.Status, Body: r.Body}, err
}
