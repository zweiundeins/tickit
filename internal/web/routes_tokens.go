package web

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/zweiundeins/lith/live"
	"github.com/zweiundeins/lith/sqlite"
	"github.com/zweiundeins/lith/sse"

	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tokens"
	"github.com/zweiundeins/tickit/internal/views"
)

// routesTokens registers personal API tokens (FR-153), with Config.API
// only: an account's list on /account (the view api-tokens:), creating
// and revoking one, and a site admin's revoke of every token of an
// account. The API itself authenticates with s.Tokens().
func (s *Server) routesTokens() {
	s.post("POST /cmd/tokens/create", s.createToken)
	s.post("POST /cmd/tokens/revoke", s.revokeToken)
	s.post("POST /cmd/admin/tokens", s.adminRevokeTokens)
	s.views.Register("api-tokens", s.tokensView)
	s.probes = append(s.probes, "/stream?tab=probe&v=api-tokens:")
}

// tokensOf is an account's tokens with the last uses Auth keeps in memory.
func (s *Server) tokensOf(ctx context.Context, q sqlite.Querier, person string) (*views.AccountTokens, error) {
	list, err := tokens.List(ctx, q, person)
	for i, t := range list {
		if at := s.tokens.LastUsed(t.ID); at.After(t.LastUsed) {
			list[i].LastUsed = at
		}
	}
	return &views.AccountTokens{List: list, Now: time.Now()}, err
}

// tokensView is an account's list of tokens. It renders again when one
// is created, revoked or used (the sweep), and every minute for the last
// uses in memory and the expiries.
func (s *Server) tokensView(ctx context.Context, q sqlite.Querier, actor people.Person, arg string) (live.View, error) {
	if actor.Kind != people.Account {
		return live.View{}, errForbidden
	}
	if arg != "" {
		return live.View{}, fmt.Errorf("%w: api-tokens takes no argument", errBadView)
	}
	return live.View{
		Key:    "api-tokens:" + actor.ID,
		Topics: []string{tokens.Topic(actor.ID)},
		Every:  time.Minute,
		Render: func(ctx context.Context, tx *sql.Tx) (any, error) {
			t, err := s.tokensOf(ctx, querier(ctx, tx), actor.ID)
			if err != nil {
				return nil, err
			}
			return patch(ctx, views.TokenList(*t))
		},
	}, nil
}

// createToken makes a token (FR-153.1). The token reaches this answer
// alone, as the signal $_tok.secret, never the writer, the tab's row or a
// frame (FR-153.3); the same op sent again gets $_tok.again instead.
func (s *Server) createToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Payload
		Name   string `json:"name"`
		Write  bool   `json:"write"`
		Expiry string `json:"expiry"`
	}
	a, ok := s.decode(w, r, classField, &req)
	if !ok {
		return
	}
	if a.By.Actor.Kind != people.Account {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	days, ok := map[string]int{"30": 30, "90": 90, "365": 365, "none": 0}[req.Expiry]
	if !ok {
		days = -1 // the command refuses it at the field
	}
	token, hash := tokens.New()
	res, ok := s.run(w, r, a, tokens.Create{By: a.By, Name: req.Name, Write: req.Write, Days: days, Hash: hash})
	switch {
	case !ok:
	case res.Denied:
		w.WriteHeader(http.StatusForbidden)
	case !res.OK:
		w.WriteHeader(http.StatusNoContent)
	case res.replayed:
		tokenAnswer(w, "", true)
	default:
		tokenAnswer(w, token, false)
	}
}

// tokenAnswer patches $_tok with a new token, or with again for an op
// sent again. A page with the token is neither stored nor compressed
// (BREACH: it sits beside the name the request reflects).
func tokenAnswer(w http.ResponseWriter, token string, again bool) {
	b, err := json.Marshal(map[string]any{"_tok": map[string]any{"secret": token, "again": again}})
	if err != nil {
		panic(err) // strings and a bool
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store, no-transform")
	w.Write(sse.PatchSignals(b, false))
}

// revokeToken revokes one of the account's own tokens (FR-153.4).
func (s *Server) revokeToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Payload
		Token int64 `json:"token"`
	}
	a, ok := s.decode(w, r, classField, &req)
	if !ok {
		return
	}
	if a.By.Actor.Kind != people.Account {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	s.act(w, r, a, tokens.Revoke{By: a.By, Token: req.Token})
}

// adminRevokeTokens is a site admin's revoke of every token of an
// account (FR-153.7).
func (s *Server) adminRevokeTokens(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Payload
		Account string `json:"account"`
	}
	a, ok := s.decode(w, r, classField, &req)
	if !ok {
		return
	}
	s.act(w, r, a, tokens.RevokeAll{Admin: a.By.Actor, Account: req.Account, At: a.By.At})
}
