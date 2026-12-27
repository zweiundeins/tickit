package web

import (
	"context"
	"database/sql"
	"net/http"
	"net/url"

	"github.com/zweiundeins/lith/live"
	"github.com/zweiundeins/lith/sqlite"
	"github.com/zweiundeins/lith/sse"

	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/views"
)

// Without the demo every page needs a login (DM-14.1): a request whose
// actor is a people.Visitor reaches only the login page and its action,
// the privacy page, robots.txt and what keeps their stream going. Every
// other request gets
//
//   - a document: 303 to /login?next=<path>;
//   - a stream: one frame that loads the page again ($_revoked), which
//     then gets the 303;
//   - an action: 401, after which the page opens its stream again
//     (static/ops.js), whose frame does the same.
//
// The login and privacy pages' streams name the view "public:" alone, the
// only stream a visitor opens. /static/, /healthz and /readyz are outside
// the handler (Handler, cmd/tickit).

// PublicView is the view of the pages a visitor may open: their streams
// name it, and it renders nothing.
const PublicView = "public:"

// publicRoutes answer a visitor.
var publicRoutes = map[string]bool{
	"GET /login": true, "HEAD /login": true, "GET /privacy": true, "HEAD /privacy": true, "GET /robots.txt": true, "HEAD /robots.txt": true,
	"POST /cmd/login": true, "POST /pace": true, "POST /ack": true, "POST /alive": true,
}

// loginGate puts the request's render out of the demo's parts, and turns
// a visitor away from every route but publicRoutes (DM-14.1).
func (s *Server) loginGate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = r.WithContext(views.WithoutDemo(r.Context()))
		if people.Actor(r.Context()).Kind != people.Visitor || publicRoutes[r.Method+" "+r.URL.Path] {
			next.ServeHTTP(w, r)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/stream":
			if r.URL.Query().Get("v") == PublicView {
				next.ServeHTTP(w, r)
				return
			}
			toLogin(w)
		case r.Method == http.MethodGet || r.Method == http.MethodHead:
			path := r.URL.Path
			if r.URL.RawQuery != "" {
				path += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, "/login?next="+url.QueryEscape(path), http.StatusSeeOther)
		default:
			w.WriteHeader(http.StatusUnauthorized)
		}
	})
}

// loginFrame loads the page again, as a view the person may no longer
// read does (rescope.go): the document then goes to the login page.
var loginFrame = sse.PatchSignals([]byte(`{"_revoked":true}`), false)

// toLogin answers a visitor's stream with loginFrame alone.
func toLogin(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	w.Write(loginFrame)
}

// publicView is PublicView's: the login and privacy pages have no view
// of their own, and a visitor's stream must name one (loginGate).
func publicView(context.Context, sqlite.Querier, people.Person, string) (live.View, error) {
	return live.View{Key: "public", Render: func(context.Context, *sql.Tx) (any, error) { return nil, nil }}, nil
}
