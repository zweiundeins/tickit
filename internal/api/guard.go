package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"sync"
	"time"
	"unicode"

	"github.com/zweiundeins/lith/edge"
	"github.com/zweiundeins/lith/sqlite"
	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/people"
)

// Guard holds what the JSON routes and the MCP tools share around the
// Service: the limits per token (FR-151.11) and the idempotency of writes
// (FR-151.9). MCP calls Limit before a tool and Once around a write tool.
type Guard struct {
	db  *sqlite.DB
	w   *writer.Writer
	now func() time.Time

	limits map[Class]*edge.Limiter

	mu       sync.Mutex
	inFlight map[string]chan struct{} // token and key of the writes running now
}

// Class is a limit class of FR-151.11.
type Class int

const (
	ClassRead   Class = iota // reads: 40 at once, then 20 a second
	ClassCreate              // creating issues: 30 at once, then 1 a second
	ClassWrite               // field changes, transitions, comments and links: 60 at once, then 5 a second
)

// classRates are each class's rate a second and burst.
var classRates = map[Class]struct {
	rate  float64
	burst int
}{
	ClassRead:   {20, 40},
	ClassCreate: {1, 30},
	ClassWrite:  {5, 60},
}

// NewGuard returns the guard of a database and its writer; now is the
// clock, time.Now when nil.
func NewGuard(db *sqlite.DB, w *writer.Writer, now func() time.Time) *Guard {
	if now == nil {
		now = time.Now
	}
	g := &Guard{db: db, w: w, now: now, limits: map[Class]*edge.Limiter{}, inFlight: map[string]chan struct{}{}}
	for c, r := range classRates {
		g.limits[c] = edge.NewLimiter(r.rate, r.burst)
	}
	return g
}

// Limit counts a call of class against the token's limit: nil when it
// may go on, else the 429 to answer, with its RetryAfter.
func (g *Guard) Limit(t Token, c Class) *Error {
	l, ok := g.limits[c]
	if !ok {
		panic("api: no limit class")
	}
	if l.Allow(t.ID, 1, g.now()) {
		return nil
	}
	wait := time.Duration(math.Ceil(1/classRates[c].rate)) * time.Second
	return &Error{Status: http.StatusTooManyRequests, Code: CodeRateLimited, Message: "Too many requests. Wait a moment.", RetryAfter: wait}
}

// Allow is Limit as a wait: ok, or how long to wait.
func (g *Guard) Allow(t Token, c Class) (time.Duration, bool) {
	if e := g.Limit(t, c); e != nil {
		return e.RetryAfter, false
	}
	return 0, true
}

// Reply is an answer as the API sends it: a status and a JSON body.
type Reply struct {
	Status int
	Body   []byte
	// Replayed: the answer kept for an earlier call with its key.
	Replayed bool
}

// MaxKey is how long an Idempotency-Key may be (FR-151.9).
const MaxKey = 64

// Keep is how long a write's answer is kept for its key.
const Keep = 24 * time.Hour

// ValidKey reports whether s may be an Idempotency-Key: 1 to MaxKey
// printable ASCII characters.
func ValidKey(s string) bool {
	if s == "" || len(s) > MaxKey {
		return false
	}
	for _, r := range s {
		if r > unicode.MaxASCII || !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}

// Once runs a write once per token and Idempotency-Key (FR-151.9), the
// key being c.Op. Without one it runs fn with a fresh op id. With one, a
// call whose answer is kept gets it again without running fn, when its
// route and body are those of the kept call, and a 422
// idempotency_mismatch (an *Error) otherwise. The answer of fn is kept
// unless it is a 429 or a 5xx, which say nothing ran. Two calls with one
// key at once run one after the other. route is the JSON route's method
// and path, such as "PATCH /api/v1/issues/WEB-1"; body is the JSON that
// route takes, compared canonically (CanonicalHash), so a key sent to
// the route and to an MCP tool matches.
func (g *Guard) Once(ctx context.Context, c Caller, route string, body []byte, fn func(context.Context, Caller) Reply) (Reply, error) {
	if c.At.IsZero() {
		c.At = g.now()
	}
	key := c.Op
	if key == "" {
		c.Op = NewOp()
		return fn(ctx, c), nil
	}
	if !ValidKey(key) {
		return Reply{}, invalid("Idempotency-Key", "The Idempotency-Key has 1 to 64 printable characters.")
	}
	slot := c.Token.ID + "\x00" + key
	for {
		g.mu.Lock()
		wait, busy := g.inFlight[slot]
		if !busy {
			g.inFlight[slot] = make(chan struct{})
		}
		g.mu.Unlock()
		if !busy {
			break
		}
		select {
		case <-wait:
		case <-ctx.Done():
			return Reply{}, ctx.Err()
		}
	}
	defer func() {
		g.mu.Lock()
		close(g.inFlight[slot])
		delete(g.inFlight, slot)
		g.mu.Unlock()
	}()
	sum := CanonicalHash(body)
	kept, ok, err := g.kept(ctx, c.Token.ID, key)
	if err != nil {
		return Reply{}, err
	}
	if ok {
		if kept.route != route || string(kept.hash) != string(sum[:]) {
			return Reply{}, &Error{Status: http.StatusUnprocessableEntity, Code: CodeIdempotencyMismatch, Field: "Idempotency-Key",
				Message: "This Idempotency-Key was used for another request in the last 24 hours."}
		}
		return Reply{Status: kept.status, Body: kept.body, Replayed: true}, nil
	}
	r := fn(ctx, c)
	if r.Status >= 500 || r.Status == http.StatusTooManyRequests {
		return r, nil
	}
	store := writer.Func(func(tx *writer.Tx) error {
		_, err := tx.Exec(`INSERT OR IGNORE INTO api_idempotency (token, key, person, route, body_hash, status, response, at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, c.Token.ID, key, c.Token.Person.ID, route, sum[:], r.Status, r.Body, g.now().UnixMilli())
		return err
	})
	// The write went through: keep its answer even when the client left.
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := g.w.Do(sctx, store); err != nil {
		return r, err
	}
	return r, nil
}

type keptReply struct {
	route  string
	hash   []byte
	status int
	body   []byte
}

func (g *Guard) kept(ctx context.Context, token, key string) (keptReply, bool, error) {
	var k keptReply
	var at int64
	err := g.db.R.QueryRowContext(ctx, `SELECT route, body_hash, status, response, at FROM api_idempotency WHERE token = ? AND key = ?`,
		token, key).Scan(&k.route, &k.hash, &k.status, &k.body, &at)
	if errors.Is(err, sql.ErrNoRows) || err == nil && g.now().Sub(time.UnixMilli(at)) > Keep {
		return k, false, nil
	}
	return k, err == nil, err
}

// CanonicalHash is the SHA-256 of a JSON body with its objects' keys
// sorted and no spaces, so bodies that say the same hash the same; a body
// that is not JSON hashes as it is.
func CanonicalHash(body []byte) [32]byte {
	d := json.NewDecoder(bytes.NewReader(body))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err == nil && !d.More() {
		if b, err := json.Marshal(v); err == nil {
			return sha256.Sum256(b)
		}
	}
	return sha256.Sum256(body)
}

// NewOp is a fresh operation id, for a write without a key.
func NewOp() string {
	b := make([]byte, 16)
	rand.Read(b)
	return "api-" + base64.RawURLEncoding.EncodeToString(b)
}

// ReplyOf is a Service call's answer: its error as FR-151.8 says, a
// failure of the server as a bare 500, else v as JSON with status ok.
func ReplyOf(ok int, v any, err error) Reply {
	if err != nil {
		e := asError(err)
		return Reply{Status: e.Status, Body: errorBody(e)}
	}
	b, err := json.Marshal(v)
	if err != nil {
		e := asError(err)
		return Reply{Status: e.Status, Body: errorBody(e)}
	}
	return Reply{Status: ok, Body: b}
}

// asError is err as a client is told of it: an *Error as it is, any other
// error as a 500.
func asError(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return &Error{Status: http.StatusInternalServerError, Code: CodeInternal, Message: "Something went wrong on the server."}
}

// errorBody is the body of an error (FR-151.8), with a conflict's issue
// beside it.
func errorBody(e *Error) []byte {
	out := struct {
		Error *Error `json:"error"`
		Issue *Issue `json:"issue,omitempty"`
	}{e, nil}
	if e.Status == http.StatusConflict {
		out.Issue = e.Issue
	}
	b, _ := json.Marshal(out)
	return b
}

// Prune forgets the answers of writes kept longer than Keep: the hourly
// sweep sends it.
func Prune(now time.Time) writer.Command {
	return writer.Func(func(tx *writer.Tx) error {
		_, err := tx.Exec(`DELETE FROM api_idempotency WHERE at < ?`, now.Add(-Keep).UnixMilli())
		return err
	})
}

func init() {
	// An erased account's kept answers go with it (NFR-27).
	people.RegisterEraser(func(tx *writer.Tx, person string) error {
		_, err := tx.Exec(`DELETE FROM api_idempotency WHERE person = ?`, person)
		return err
	})
}

// Failures limits the calls of a client address whose token does not
// authenticate (FR-153.8), as NFR-09 limits failed logins. internal/tokens
// gives one; LockoutFailures makes one of people.Lockout.
type Failures interface {
	// Wait is how long addr must wait before it may call again, 0 for none.
	Wait(addr string, now time.Time) time.Duration
	// Fail counts a call from addr whose token did not authenticate.
	Fail(addr string, now time.Time)
}

// LockoutFailures is Failures by a people.Lockout: its Tries failures
// within its Window make an address wait its Wait.
func LockoutFailures(l *people.Lockout) Failures { return lockoutFailures{l} }

type lockoutFailures struct{ l *people.Lockout }

func (f lockoutFailures) Wait(addr string, now time.Time) time.Duration {
	if f.l.Locked("api\x00"+addr, now) {
		return f.l.Wait
	}
	return 0
}

func (f lockoutFailures) Fail(addr string, now time.Time) { f.l.Fail("api\x00"+addr, now) }
