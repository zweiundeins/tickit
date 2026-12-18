// Package tokens keeps the personal API tokens of accounts (FR-153): an
// account creates one with a name, a permission and an expiry, sees it
// once, and revokes it. The database holds each token's SHA-256 only
// (NFR-08); no event, log line or tab row holds the token (NFR-11). Auth
// resolves a bearer token for the API (api.Authenticator), limits the
// failures of an address and keeps each token's last use in memory until
// the hourly sweep stores it, since a GET writes nothing (FR-151.14).
package tokens

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/zweiundeins/lith/sqlite"
	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tabs"
)

// Limits of FR-153.
const (
	Prefix  = "tk_"
	MaxName = 50
	MaxLive = 10 // per account, neither expired nor revoked (FR-153.5)
	// Kept is how long an expired token's row stays, so its account sees
	// why it stopped working.
	Kept = 30 * 24 * time.Hour
)

// Expiries are the days a token may last, 0 for none (FR-153.1).
var Expiries = []int{30, 90, 365, 0}

// Topic is an account's tokens: its list on the account page.
func Topic(person string) string { return "api-tokens:" + person }

// New returns a new token, "tk_" and 43 base64url characters of 256
// random bits, and its hash, which is what the database keeps.
func New() (token string, hash []byte) {
	b := make([]byte, 32)
	rand.Read(b) // never fails (crypto/rand)
	token = Prefix + base64.RawURLEncoding.EncodeToString(b)
	return token, Hash(token)
}

// Hash is a token's SHA-256.
func Hash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// WellFormed reports whether s looks like a token: the prefix and 43
// base64url characters.
func WellFormed(s string) bool {
	if len(s) != len(Prefix)+43 || !strings.HasPrefix(s, Prefix) {
		return false
	}
	_, err := base64.RawURLEncoding.Strict().DecodeString(s[len(Prefix):])
	return err == nil
}

// Info is a token as its account's list shows it.
type Info struct {
	ID       int64
	Name     string
	Write    bool
	Created  time.Time
	Expires  time.Time // zero: never
	LastUsed time.Time // zero: never
}

// Expired reports whether the token has expired at now.
func (t Info) Expired(now time.Time) bool { return !t.Expires.IsZero() && !now.Before(t.Expires) }

// Permission names the token's permission as pages and the security log
// say it.
func Permission(write bool) string {
	if write {
		return "read and write"
	}
	return "read"
}

// List is a person's tokens, the newest first.
func List(ctx context.Context, q sqlite.Querier, person string) ([]Info, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, name, write, created_at, coalesce(expires_at, 0), coalesce(last_used_at, 0)
		FROM api_tokens WHERE person_id = ? ORDER BY id DESC`, person)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Info
	for rows.Next() {
		var t Info
		var created, expires, used int64
		if err := rows.Scan(&t.ID, &t.Name, &t.Write, &created, &expires, &used); err != nil {
			return nil, err
		}
		t.Created = time.Unix(created, 0)
		if expires > 0 {
			t.Expires = time.Unix(expires, 0)
		}
		if used > 0 {
			t.LastUsed = time.Unix(used, 0)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

var errNotAccount = &access.Denial{Refusal: writer.Refusal{Msg: "Only accounts have API tokens. Log in first."}}

// activeAccount refuses an actor that is not an active account now.
func activeAccount(tx *writer.Tx, p people.Person) error {
	if p.Kind != people.Account {
		return errNotAccount
	}
	var status string
	err := tx.QueryRow(`SELECT status FROM accounts WHERE person_id = ?`, p.ID).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) || err == nil && status != "active" {
		return errNotAccount
	}
	return err
}

// Create makes a token for its actor's account (FR-153.1): Hash is
// New's, the token itself never reaches the writer. Its result is the
// token's id.
type Create struct {
	By    tabs.By
	Name  string
	Write bool
	Days  int // one of Expiries
	Hash  []byte
}

func (c Create) Validate() error {
	if c.By.Actor.IsZero() || c.By.At.IsZero() || len(c.Hash) != sha256.Size {
		return errors.New("tokens: a token needs an actor, a time and a hash")
	}
	return nil
}

func (c Create) Apply(tx *writer.Tx) error {
	_, err := c.ApplyResult(tx)
	return err
}

func (c Create) ApplyResult(tx *writer.Tx) ([]byte, error) {
	if err := activeAccount(tx, c.By.Actor); err != nil {
		return nil, err
	}
	name := strings.Join(strings.Fields(c.Name), " ")
	if n := utf8.RuneCountInString(name); n < 1 || n > MaxName || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return nil, tabs.Refuse("name", "A token's name has 1 to 50 characters.")
	}
	var expires any
	switch c.Days {
	case 0:
	case 30, 90, 365:
		expires = c.By.At.Add(time.Duration(c.Days) * 24 * time.Hour).Unix()
	default:
		return nil, tabs.Refuse("expiry", "Pick an expiry: 30, 90 or 365 days, or none.")
	}
	now := c.By.At.Unix()
	var live int
	if err := tx.QueryRow(`SELECT count(*) FROM api_tokens WHERE person_id = ? AND (expires_at IS NULL OR expires_at > ?)`, c.By.Actor.ID, now).Scan(&live); err != nil {
		return nil, err
	}
	if live >= MaxLive {
		return nil, &writer.Refusal{Msg: "An account has at most 10 tokens. Revoke one first."}
	}
	var id int64
	if err := tx.QueryRow(`INSERT INTO api_tokens (person_id, hash, name, write, created_at, expires_at) VALUES (?, ?, ?, ?, ?, ?) RETURNING id`,
		c.By.Actor.ID, c.Hash, name, c.Write, now, expires).Scan(&id); err != nil {
		return nil, err
	}
	tx.Touch(Topic(c.By.Actor.ID))
	err := people.LogSecurity{Kind: people.EventToken, Outcome: people.OutcomeOK, Person: c.By.Actor.ID,
		Detail: fmt.Sprintf("created %q, %s", name, Permission(c.Write)), At: c.By.At}.Apply(tx)
	return []byte(strconv.FormatInt(id, 10)), err
}

// Revoke deletes one of its actor's own tokens (FR-153.4): its next call
// answers 401. Another account's token is as gone as a revoked one.
type Revoke struct {
	By    tabs.By
	Token int64
}

func (c Revoke) Apply(tx *writer.Tx) error {
	if c.By.Actor.Kind != people.Account {
		return errNotAccount
	}
	var name string
	var write bool
	err := tx.QueryRow(`DELETE FROM api_tokens WHERE id = ? AND person_id = ? RETURNING name, write`, c.Token, c.By.Actor.ID).Scan(&name, &write)
	if errors.Is(err, sql.ErrNoRows) {
		return &writer.Refusal{Msg: "This token is revoked already."}
	}
	if err != nil {
		return err
	}
	if err := gone(tx, c.Token); err != nil {
		return err
	}
	tx.Touch(Topic(c.By.Actor.ID))
	return logRevoked(tx, c.By.Actor.ID, "", name, write, c.By.At)
}

// RevokeAll is a site admin's revoke of every token of an account
// (FR-153.7).
type RevokeAll struct {
	Admin   people.Person
	Account string
	At      time.Time
}

func (c RevokeAll) Apply(tx *writer.Tx) error {
	if err := access.Require(tx, c.Admin, access.Administer, access.Scope{}); err != nil {
		return err
	}
	var one int
	err := tx.QueryRow(`SELECT 1 FROM accounts WHERE person_id = ?`, c.Account).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: %s", people.ErrNoAccount, c.Account)
	}
	if err != nil {
		return err
	}
	return revokeAll(tx, c.Account, c.Admin.ID, c.At)
}

// revokeAll deletes every token of person, each with its entry in the
// security log.
func revokeAll(tx *writer.Tx, person, admin string, at time.Time) error {
	rows, err := tx.Query(`DELETE FROM api_tokens WHERE person_id = ? RETURNING id, name, write`, person)
	if err != nil {
		return err
	}
	type revoked struct {
		id    int64
		name  string
		write bool
	}
	var all []revoked
	var ids []int64
	for rows.Next() {
		var g revoked
		if err := rows.Scan(&g.id, &g.name, &g.write); err != nil {
			rows.Close()
			return err
		}
		all = append(all, g)
		ids = append(ids, g.id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if err := gone(tx, ids...); err != nil {
		return err
	}
	if len(all) > 0 {
		tx.Touch(Topic(person))
	}
	for _, g := range all {
		if err := logRevoked(tx, person, admin, g.name, g.write, at); err != nil {
			return err
		}
	}
	return nil
}

func logRevoked(tx *writer.Tx, person, admin, name string, write bool, at time.Time) error {
	return people.LogSecurity{Kind: people.EventToken, Outcome: people.OutcomeOK, Person: person, Actor: admin,
		Detail: fmt.Sprintf("revoked %q, %s", name, Permission(write)), At: at}.Apply(tx)
}

// Sweep deletes the tokens that expired more than Kept ago. Run it every
// hour.
type Sweep struct{ At time.Time }

func (c Sweep) Apply(tx *writer.Tx) error {
	ids, err := deleted(tx.Query(`DELETE FROM api_tokens WHERE expires_at IS NOT NULL AND expires_at < ? RETURNING id`, c.At.Add(-Kept).Unix()))
	if err != nil {
		return err
	}
	return gone(tx, ids...)
}

// Gone names tokens whose rows went: Auth.Follow forgets their last uses.
type Gone struct{ Tokens []int64 }

// gone deletes what the API keeps of tokens whose rows went, their kept
// answers (FR-151.9), and tells Auth.Follow after the commit.
func gone(tx *writer.Tx, ids ...int64) error {
	if len(ids) == 0 {
		return nil
	}
	for _, id := range ids {
		if _, err := tx.Exec(`DELETE FROM api_idempotency WHERE token = ?`, strconv.FormatInt(id, 10)); err != nil {
			return err
		}
	}
	tx.Publish(Gone{Tokens: ids})
	return nil
}

// deleted are the ids a DELETE ... RETURNING id gave.
func deleted(rows *sql.Rows, err error) ([]int64, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func init() {
	// FR-153.6, NFR-27.1: deactivating an account revokes its tokens,
	// erasing it deletes them.
	people.RegisterDeactivator(revokeAll)
	people.RegisterEraser(func(tx *writer.Tx, person string) error {
		ids, err := deleted(tx.Query(`DELETE FROM api_tokens WHERE person_id = ? RETURNING id`, person))
		if err != nil {
			return err
		}
		return gone(tx, ids...)
	})
}
