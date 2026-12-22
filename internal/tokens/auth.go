package tokens

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/zweiundeins/lith/sqlite"
	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/api"
	"github.com/zweiundeins/tickit/internal/people"
)

// ErrBlocked is Check's answer to a bad token from an address that failed
// too often: the transport answers 429 (FR-153.8).
var ErrBlocked = api.ErrBlocked

var _ api.Checker = (*Auth)(nil)

// Auth resolves bearer tokens (api.Authenticator) from the read pool, and
// keeps in memory what a call may not write: each token's last use and
// the failures of each address. One Auth serves the server; the hourly
// sweep stores its last uses (Uses).
type Auth struct {
	q    sqlite.Querier
	fail *people.Lockout
	demo bool

	mu   sync.Mutex
	used map[int64]time.Time
}

var _ api.Authenticator = (*Auth)(nil)

// NewAuth returns the Auth of a database's read pool; demo is whether
// the server runs the demo, without which a moderator acts with no site
// role (DM-12.5). Failures lock an address as NFR-09.2 locks failed
// logins: 5 within 15 minutes, then 15 minutes of waiting.
func NewAuth(q sqlite.Querier, demo bool) *Auth {
	return &Auth{q: q, fail: people.NewLockout(), demo: demo, used: map[int64]time.Time{}}
}

// Authenticate resolves bearer, the token of an Authorization header, at
// now: a token that is malformed, unknown, expired or revoked, or whose
// account is deactivated or gone, is api.ErrUnauthorized. The person is
// as people.Lookup gives them now, so a role changed since applies. The
// lookup goes by the token's SHA-256, so its time tells nothing of the
// token. It writes nothing: the last use stays in memory.
func (a *Auth) Authenticate(ctx context.Context, bearer string, now time.Time) (api.Token, error) {
	if !WellFormed(bearer) {
		return api.Token{}, api.ErrUnauthorized
	}
	var id int64
	var person string
	var write bool
	err := a.q.QueryRowContext(ctx, `SELECT t.id, t.person_id, t.write FROM api_tokens t JOIN accounts a ON a.person_id = t.person_id
		WHERE t.hash = ? AND a.status = 'active' AND (t.expires_at IS NULL OR t.expires_at > ?)`, Hash(bearer), now.Unix()).Scan(&id, &person, &write)
	if errors.Is(err, sql.ErrNoRows) {
		return api.Token{}, api.ErrUnauthorized
	}
	if err != nil {
		return api.Token{}, err
	}
	p, err := people.Get(ctx, a.q, person)
	if err != nil {
		return api.Token{}, err
	}
	if p.Kind != people.Account {
		return api.Token{}, api.ErrUnauthorized
	}
	if !a.demo {
		p = p.OffDemo()
	}
	a.mu.Lock()
	if now.After(a.used[id]) {
		a.used[id] = now
	}
	a.mu.Unlock()
	return api.Token{ID: strconv.FormatInt(id, 10), Person: p, Write: write}, nil
}

// Check is Authenticate for a call from addr (edge.ClientKey): a valid
// token passes whatever the address did; a token that does not
// authenticate is counted against the address, and answers ErrBlocked
// while the address waits, else api.ErrUnauthorized (FR-153.8).
func (a *Auth) Check(ctx context.Context, bearer, addr string, now time.Time) (api.Token, error) {
	t, err := a.Authenticate(ctx, bearer, now)
	if !errors.Is(err, api.ErrUnauthorized) {
		return t, err
	}
	if a.Blocked(addr, now) {
		return api.Token{}, ErrBlocked
	}
	a.Failed(addr, now)
	return t, err
}

// Blocked reports whether addr must wait before its next call.
func (a *Auth) Blocked(addr string, now time.Time) bool { return a.fail.Locked(addr, now) }

// Failed counts a call from addr whose token did not authenticate.
func (a *Auth) Failed(addr string, now time.Time) { a.fail.Fail(addr, now) }

// LastUsed is a token's last use that the database does not hold yet.
func (a *Auth) LastUsed(id int64) time.Time {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.used[id]
}

// Follow subscribes to the tokens that go (Gone) and returns the loop
// that forgets their last uses until ctx ends or the writer stops. The
// subscription starts before Follow returns, so no Gone committed after
// it is missed. Should one be missed, Uses drops it: its row is gone.
func (a *Auth) Follow(ctx context.Context, w *writer.Writer) func() {
	gone := w.Subscribe[Gone](ctx, 64)
	return func() {
		for g := range gone {
			a.mu.Lock()
			for _, id := range g.Tokens {
				delete(a.used, id)
			}
			a.mu.Unlock()
		}
	}
}

// Uses takes the last uses kept in memory and returns the command that
// stores them. Should the command fail, they are lost: they say when, not
// whether.
func (a *Auth) Uses() writer.Command {
	a.mu.Lock()
	used := a.used
	a.used = map[int64]time.Time{}
	a.mu.Unlock()
	return storeUses(used)
}

type storeUses map[int64]time.Time

func (u storeUses) Apply(tx *writer.Tx) error {
	persons := map[string]bool{}
	for id, at := range u {
		var person string
		err := tx.QueryRow(`UPDATE api_tokens SET last_used_at = ? WHERE id = ? AND coalesce(last_used_at, 0) < ? RETURNING person_id`,
			at.Unix(), id, at.Unix()).Scan(&person)
		switch {
		case errors.Is(err, sql.ErrNoRows): // revoked meanwhile, or older
		case err != nil:
			return err
		default:
			persons[person] = true
		}
	}
	for p := range persons {
		tx.Touch(Topic(p))
	}
	return nil
}
