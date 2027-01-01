package web

import (
	"net/http"
	"time"

	"github.com/zweiundeins/lith/edge"
)

// Unlimited lifts the rate limits of actions, sign-ins and streams, for
// the security tests that send every action as every kind of person: a
// 429 would hide the 403 they look for (DM-04 has tests of its own).
func Unlimited(s *Server) {
	free := func() *edge.Limiter { return edge.NewLimiter(1e6, 1e6) }
	l := &limits{site: free(), classes: map[string]limiter{}}
	for _, c := range classes {
		l.classes[c.name] = limiter{byAddr: free(), bySession: free()}
	}
	s.limits, s.signIn, s.streams = l, free(), &streamLimits{opens: free()}
}

// HandleForTest adds a route to the server, for a test's own handler.
func (s *Server) HandleForTest(pattern string, h http.HandlerFunc) { s.mux.HandleFunc(pattern, h) }

// SlowLoginCheck makes an account's stream check its login only once an
// hour on its own, for tests that its routes ask it to check at once.
func SlowLoginCheck(s *Server) { s.loginGap = time.Hour }
