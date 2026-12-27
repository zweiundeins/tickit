package api

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"strings"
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
	ClassCreate              // creating projects and issues: 30 at once, then 1 a second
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
	// Err is the failure of the server behind a 500, for the log alone.
	Err error
	// RetryAfter is an error's Retry-After (Error.RetryAfter).
	RetryAfter time.Duration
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

// Request is a write as FR-151.9 compares it: the JSON route's method
// and path, such as "PATCH /api/v1/issues/WEB-1", the JSON body it takes,
// and the version If-Match names ("" for none).
type Request struct {
	Route   string
	Body    []byte
	IfMatch string
	// KeyName names the key in errors: "Idempotency-Key" when empty, MCP's
	// "idempotency_key".
	KeyName string
}

// hash is the request's hash: its body compared canonically
// (CanonicalHash), so a key sent to the route and to an MCP tool
// matches, and its If-Match without quotes.
func (r Request) hash() [32]byte {
	body := CanonicalHash(r.Body)
	m := strings.TrimSpace(r.IfMatch)
	if len(m) >= 2 && m[0] == '"' && m[len(m)-1] == '"' {
		m = m[1 : len(m)-1]
	}
	return sha256.Sum256(append(append(body[:], 0), m...))
}

// Once runs a write once per token, person and Idempotency-Key
// (FR-151.9), the key being c.Op. Without one it runs fn with a fresh op
// id. With one, a call whose successful answer is kept gets it again
// without running fn, when its request is the kept call's, and a 422
// idempotency_mismatch (an *Error) otherwise. Only a 2xx answer is kept,
// so a refused or failed call may be sent again, corrected, with its key;
// fn runs on when the client leaves, so a committed write keeps its
// answer. Two calls with one key at once run one after the other.
func (g *Guard) Once(ctx context.Context, c Caller, req Request, fn func(context.Context, Caller) Reply) (Reply, error) {
	if c.At.IsZero() {
		c.At = g.now()
	}
	name := cmp.Or(req.KeyName, "Idempotency-Key")
	key := c.Op
	if key == "" {
		c.Op = NewOp()
		return fn(ctx, c), nil
	}
	if !ValidKey(key) {
		return Reply{}, invalid(name, "The "+name+" has 1 to 64 printable characters.")
	}
	slot := c.Token.ID + "\x00" + c.Token.Person.ID + "\x00" + key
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
	sum := req.hash()
	kept, ok, err := g.kept(ctx, c.Token, key)
	if err != nil {
		return Reply{}, err
	}
	if ok {
		if kept.route != req.Route || string(kept.hash) != string(sum[:]) {
			return Reply{}, &Error{Status: http.StatusUnprocessableEntity, Code: CodeIdempotencyMismatch, Field: name,
				Message: "This " + name + " was used for another request in the last 24 hours."}
		}
		if kept.status == 0 {
			return Reply{}, &Error{Status: http.StatusConflict, Code: CodeConflict, Field: name,
				Message: "This request was written, but its answer was lost: read what it changed instead of sending it again."}
		}
		return Reply{Status: kept.status, Body: kept.body, Replayed: true}, nil
	}
	ctx = context.WithValue(context.WithoutCancel(ctx), onceKey{}, onceMark{c.Token.ID, c.Token.Person.ID, key, req.Route, sum[:], g.now})
	r := fn(ctx, c)
	if r.Status < 200 || r.Status > 299 {
		return r, nil
	}
	store := writer.Func(func(tx *writer.Tx) error {
		_, err := tx.Exec(`INSERT INTO api_idempotency (token, person, key, route, body_hash, status, response, at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (token, person, key) DO UPDATE SET route = excluded.route, body_hash = excluded.body_hash, status = excluded.status,
			response = excluded.response, at = excluded.at`, c.Token.ID, c.Token.Person.ID, key, req.Route, sum[:], r.Status, r.Body, g.now().UnixMilli())
		return err
	})
	sctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := g.w.Do(sctx, store); err != nil {
		return r, err
	}
	return r, nil
}

type onceKey struct{}

// onceMark is the key of a call in Once, which its write keeps with
// status 0 in its own transaction (markOnce), so a write whose answer is
// then not kept still never runs twice.
type onceMark struct {
	token, person, key, route string
	hash                      []byte
	now                       func() time.Time
}

// markOnce keeps, in tx, that the write of ctx's Once call committed.
func markOnce(ctx context.Context, tx *writer.Tx) error {
	m, ok := ctx.Value(onceKey{}).(onceMark)
	if !ok {
		return nil
	}
	_, err := tx.Exec(`INSERT INTO api_idempotency (token, person, key, route, body_hash, status, response, at) VALUES (?, ?, ?, ?, ?, 0, x'', ?)
		ON CONFLICT (token, person, key) DO UPDATE SET route = excluded.route, body_hash = excluded.body_hash, status = 0,
		response = x'', at = excluded.at`, m.token, m.person, m.key, m.route, m.hash, m.now().UnixMilli())
	return err
}

type keptReply struct {
	route  string
	hash   []byte
	status int
	body   []byte
}

func (g *Guard) kept(ctx context.Context, t Token, key string) (keptReply, bool, error) {
	var k keptReply
	var at int64
	err := g.db.R.QueryRowContext(ctx, `SELECT route, body_hash, status, response, at FROM api_idempotency WHERE token = ? AND person = ? AND key = ?`,
		t.ID, t.Person.ID, key).Scan(&k.route, &k.hash, &k.status, &k.body, &at)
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
	if err := d.Decode(&v); err == nil && trailing(d) == io.EOF {
		if b, err := json.Marshal(v); err == nil {
			return sha256.Sum256(b)
		}
	}
	return sha256.Sum256(body)
}

func trailing(d *json.Decoder) error {
	_, err := d.Token()
	return err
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
	if err == nil {
		var b []byte
		if b, err = json.Marshal(v); err == nil {
			return Reply{Status: ok, Body: b}
		}
	}
	e := asError(err)
	r := Reply{Status: e.Status, Body: errorBody(e), RetryAfter: e.RetryAfter}
	if e.Status == http.StatusInternalServerError {
		r.Err = err
	}
	return r
}

// asError is err as a client is told of it: an *Error as it is, any other
// error as a 500.
func asError(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	if u := unavailable(err); u != nil {
		return u
	}
	return &Error{Status: http.StatusInternalServerError, Code: CodeInternal, Message: "Something went wrong on the server."}
}

// Restarting is how long a client waits for a server that stops.
const Restarting = 5 * time.Second

// unavailable is the 503 of a write the server did not take as it stops:
// the writer closed or full, or the shutdown's deadline; nil for another.
func unavailable(err error) *Error {
	if errors.Is(err, writer.ErrClosed) || errors.Is(err, writer.ErrQueueFull) || errors.Is(err, context.DeadlineExceeded) {
		return &Error{Status: http.StatusServiceUnavailable, Code: CodeInternal, Message: "The server is restarting: try again in a moment.", RetryAfter: Restarting}
	}
	return nil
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

// Prune forgets the answers of writes kept longer than Keep, and the
// upload URLs an hour after they expired: the hourly sweep sends it.
func Prune(now time.Time) writer.Command {
	return writer.Func(func(tx *writer.Tx) error {
		if _, err := tx.Exec(`DELETE FROM api_idempotency WHERE at < ?`, now.Add(-Keep).UnixMilli()); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM api_uploads WHERE expires_at < ?`, now.Add(-time.Hour).UnixMilli())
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
