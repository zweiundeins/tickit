package people

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/zweiundeins/lith/edge"
	"github.com/zweiundeins/lith/sqlite"
)

// Middleware resolves the actor of every request from its session
// (Resolve, or ResolveLogin without guests) and puts it in the request's
// context for Actor. It goes inside edge.Sessions, which gives the request
// its session id. It only reads. Without guests (DM-12), a session without
// a login is a Visitor.
func Middleware(db *sqlite.DB, log *slog.Logger, guests bool) func(http.Handler) http.Handler {
	resolve := ResolveLogin
	if guests {
		resolve = Resolve
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			p, err := resolve(ctx, db.R, edge.SessionID(ctx), time.Now())
			if err != nil {
				if ctx.Err() == nil {
					log.Error("resolve the actor", "err", err)
				}
				w.WriteHeader(http.StatusServiceUnavailable) // a status carries no words (lith v0.5.0)
				return
			}
			next.ServeHTTP(w, r.WithContext(WithActor(ctx, p)))
		})
	}
}
