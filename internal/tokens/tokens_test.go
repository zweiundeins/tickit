package tokens_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/api"
	"github.com/zweiundeins/tickit/internal/dbtest"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tabs"
	"github.com/zweiundeins/tickit/internal/tokens"
)

var n int

func by(p people.Person, at time.Time) tabs.By {
	n++
	return tabs.By{Actor: p, Op: fmt.Sprint("op", n), At: at}
}

func account(t *testing.T, e *dbtest.Env, name string, role people.SiteRole) people.Person {
	t.Helper()
	id := people.NewAccountID()
	e.Do(t, people.CreateAccount{ID: id, Email: name + "@example.com", Username: name, FullName: name, Role: role, PasswordHash: "$argon2id$x", At: time.Now()})
	return people.Person{ID: id, Kind: people.Account, Name: name, Role: role}
}

// create makes a token of p and returns it with its id.
func create(t *testing.T, e *dbtest.Env, p people.Person, name string, write bool, days int, at time.Time) (string, int64) {
	t.Helper()
	tok, hash := tokens.New()
	var id int64
	e.Do(t, writer.Func(func(tx *writer.Tx) error {
		b, err := tokens.Create{By: by(p, at), Name: name, Write: write, Days: days, Hash: hash}.ApplyResult(tx)
		fmt.Sscan(string(b), &id)
		return err
	}))
	return tok, id
}

func refusal(err error) string {
	var r *writer.Refusal
	if errors.As(err, &r) {
		return r.Msg
	}
	return ""
}

// FR-153.1, FR-153.2, FR-153.5, FR-153.7: a token is tk_ and 43
// base64url characters; the database holds its SHA-256 alone; names,
// expiries and the 10 live tokens have their limits; the security log
// names it and its permission, never the token.
func TestCreate(t *testing.T) {
	e := dbtest.Open(t)
	ctx, now := context.Background(), time.Now()
	ada := account(t, e, "ada", people.NoRole)
	tok, id := create(t, e, ada, "  my   script ", true, 90, now)
	if !tokens.WellFormed(tok) || len(tok) != 46 || !strings.HasPrefix(tok, "tk_") {
		t.Errorf("token %q", tok)
	}
	if got := e.Touched(); !slices.Contains(got, tokens.Topic(ada.ID)) {
		t.Errorf("create touched %v", got)
	}
	list, err := tokens.List(ctx, e.DB.R, ada.ID)
	if err != nil || len(list) != 1 {
		t.Fatalf("list %v %v", list, err)
	}
	if l := list[0]; l.ID != id || l.Name != "my script" || !l.Write || l.Expires.Unix() != now.Add(90*24*time.Hour).Unix() || !l.LastUsed.IsZero() {
		t.Errorf("listed %+v", l)
	}
	e.View(t, func(tx *sql.Tx) error {
		var hash []byte
		if err := tx.QueryRow(`SELECT hash FROM api_tokens WHERE id = ?`, id).Scan(&hash); err != nil {
			return err
		}
		if !bytes.Equal(hash, tokens.Hash(tok)) {
			t.Error("NFR-08: the row does not hold the token's SHA-256")
		}
		var detail string
		if err := tx.QueryRow(`SELECT detail FROM security_log WHERE kind = ? AND person_id = ?`, people.EventToken, ada.ID).Scan(&detail); err != nil {
			return err
		}
		if detail != `created "my script", read and write` {
			t.Errorf("FR-153.7: the security log says %q", detail)
		}
		return nil
	})
	dump := ""
	e.View(t, func(tx *sql.Tx) error {
		rows, err := tx.Query(`SELECT name || detail FROM (SELECT name, '' AS detail FROM api_tokens UNION ALL SELECT '', detail FROM security_log)`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var s string
			rows.Scan(&s)
			dump += s
		}
		return rows.Err()
	})
	if strings.Contains(dump, tok[3:]) {
		t.Error("NFR-11: a row holds the token")
	}

	do := func(c tokens.Create) error {
		_, c.Hash = tokens.New()
		return e.W.Do(ctx, c)
	}
	for _, c := range []struct {
		name  string
		days  int
		field string
	}{{"", 30, "name"}, {strings.Repeat("x", 51), 30, "name"}, {"tab\there", 0, ""}, {"ok", 7, "expiry"}} {
		err := do(tokens.Create{By: by(ada, now), Name: c.name, Days: c.days})
		var f *tabs.FieldRefusal
		if c.field == "" {
			if err != nil {
				t.Errorf("%q: %v", c.name, err) // tabs fold into a space
			}
			continue
		}
		if !errors.As(err, &f) || f.Field != c.field {
			t.Errorf("%q, %d days: %v, want a refusal of %s", c.name, c.days, err, c.field)
		}
	}
	if err := do(tokens.Create{By: by(ada, now), Name: strings.Repeat("é", 50), Days: 365}); err != nil {
		t.Errorf("50 characters: %v", err)
	}
	// FR-153.5: 10 live tokens; an expired one does not count.
	create(t, e, ada, "old", false, 30, now.Add(-31*24*time.Hour))
	for i := 4; i <= 10; i++ {
		create(t, e, ada, fmt.Sprint("t", i), false, 0, now)
	}
	if err := do(tokens.Create{By: by(ada, now), Name: "eleventh"}); !strings.Contains(refusal(err), "at most 10") {
		t.Errorf("an 11th token: %v", err)
	}
	// Guests have none.
	guest := people.Person{ID: "g-aaaaaaaaaaaaaaaaaaaa", Kind: people.Guest}
	var d *access.Denial
	if err := do(tokens.Create{By: by(guest, now), Name: "x"}); !errors.As(err, &d) {
		t.Errorf("a guest's token: %v", err)
	}
}

// FR-153.4, FR-153.6, FR-151.2: a token authenticates as its account,
// with its permission, until it expires, is revoked, or the account is
// deactivated or erased; a role changed since applies at the next call.
func TestAuthenticate(t *testing.T) {
	e := dbtest.Open(t)
	ctx, now := context.Background(), time.Now()
	root := account(t, e, "root", people.Admin)
	ada := account(t, e, "ada", people.NoRole)
	bo := account(t, e, "bo", people.NoRole)
	auth := tokens.NewAuth(e.DB.R, false)
	rw, rwID := create(t, e, ada, "rw", true, 0, now)
	ro, _ := create(t, e, ada, "ro", false, 30, now)
	got, err := auth.Authenticate(ctx, rw, now)
	if err != nil || got.Person.ID != ada.ID || got.Person.Kind != people.Account || !got.Write || got.ID != fmt.Sprint(rwID) {
		t.Fatalf("rw: %+v %v", got, err)
	}
	if got, err := auth.Authenticate(ctx, ro, now); err != nil || got.Write {
		t.Errorf("ro: %+v %v", got, err)
	}
	unauthorized := func(what, tok string, at time.Time) {
		t.Helper()
		if _, err := auth.Authenticate(ctx, tok, at); !errors.Is(err, api.ErrUnauthorized) {
			t.Errorf("%s: %v, want ErrUnauthorized", what, err)
		}
	}
	unknown, _ := tokens.New()
	unauthorized("unknown", unknown, now)
	unauthorized("empty", "", now)
	unauthorized("malformed", rw[:45], now)
	unauthorized("no prefix", "xx_"+rw[3:], now)
	unauthorized("expired", ro, now.Add(31*24*time.Hour))

	e.Do(t, people.SetRole{Admin: root, Account: ada.ID, Role: people.Admin, At: now})
	if got, _ := auth.Authenticate(ctx, rw, now); got.Person.Role != people.Admin {
		t.Errorf("FR-153.6: the role at the next call is %q", got.Person.Role)
	}
	// DM-12.5: the moderator role is the demo's.
	e.Do(t, people.SetRole{Admin: root, Account: ada.ID, Role: people.Moderator, At: now})
	if got, _ := auth.Authenticate(ctx, rw, now); got.Person.Role != people.NoRole {
		t.Errorf("DM-12.5: without the demo a moderator's token has the role %q", got.Person.Role)
	}
	if got, _ := tokens.NewAuth(e.DB.R, true).Authenticate(ctx, rw, now); got.Person.Role != people.Moderator {
		t.Errorf("on the demo a moderator's token has the role %q", got.Person.Role)
	}

	// Revoke: one's own only, at once.
	if err := e.W.Do(ctx, tokens.Revoke{By: by(bo, now), Token: rwID}); refusal(err) == "" {
		t.Errorf("another account revoked the token: %v", err)
	}
	e.Do(t, tokens.Revoke{By: by(ada, now), Token: rwID})
	unauthorized("revoked", rw, now)
	if err := e.W.Do(ctx, tokens.Revoke{By: by(ada, now), Token: rwID}); refusal(err) == "" {
		t.Errorf("revoked twice: %v", err)
	}

	// FR-153.6: deactivating revokes for good; reactivating gives none back.
	bt, _ := create(t, e, bo, "bo's", true, 0, now)
	e.Do(t, people.SetActive{Admin: root, Account: bo.ID, Active: false, At: now})
	unauthorized("deactivated", bt, now)
	e.Do(t, people.SetActive{Admin: root, Account: bo.ID, Active: true, At: now})
	unauthorized("reactivated", bt, now)
	if list, _ := tokens.List(ctx, e.DB.R, bo.ID); len(list) != 0 {
		t.Errorf("a deactivation kept %v", list)
	}
	var revoked int
	e.DB.R.QueryRow(`SELECT count(*) FROM security_log WHERE kind = ? AND person_id = ? AND actor_id = ? AND detail LIKE 'revoked %'`, people.EventToken, bo.ID, root.ID).Scan(&revoked)
	if revoked != 1 {
		t.Errorf("FR-153.7: %d revocations logged for the deactivation", revoked)
	}

	// NFR-27.1: erasing deletes them.
	bt, _ = create(t, e, bo, "again", false, 0, now)
	e.Do(t, people.EraseAccount{Admin: root, Account: bo.ID, At: now})
	unauthorized("erased", bt, now)
	var left int
	e.DB.R.QueryRow(`SELECT count(*) FROM api_tokens WHERE person_id = ?`, bo.ID).Scan(&left)
	if left != 0 {
		t.Errorf("NFR-27.1: %d tokens left after the erase", left)
	}
}

// FR-153.7: a site admin revokes every token of an account; nobody else
// may.
func TestRevokeAll(t *testing.T) {
	e := dbtest.Open(t)
	ctx, now := context.Background(), time.Now()
	root := account(t, e, "root", people.Admin)
	mod := account(t, e, "mod", people.Moderator)
	ada := account(t, e, "ada", people.NoRole)
	a1, _ := create(t, e, ada, "one", true, 0, now)
	create(t, e, ada, "two", false, 90, now)
	var d *access.Denial
	if err := e.W.Do(ctx, tokens.RevokeAll{Admin: mod, Account: ada.ID, At: now}); !errors.As(err, &d) {
		t.Errorf("a moderator: %v", err)
	}
	if err := e.W.Do(ctx, tokens.RevokeAll{Admin: root, Account: "a-nobody", At: now}); !errors.Is(err, people.ErrNoAccount) {
		t.Errorf("no such account: %v", err)
	}
	e.Touched()
	e.Do(t, tokens.RevokeAll{Admin: root, Account: ada.ID, At: now})
	if got := e.Touched(); !slices.Contains(got, tokens.Topic(ada.ID)) {
		t.Errorf("touched %v", got)
	}
	if _, err := tokens.NewAuth(e.DB.R, false).Authenticate(ctx, a1, now); !errors.Is(err, api.ErrUnauthorized) {
		t.Errorf("after RevokeAll: %v", err)
	}
	var details []string
	rows, _ := e.DB.R.Query(`SELECT detail FROM security_log WHERE kind = ? AND actor_id = ? ORDER BY id`, people.EventToken, root.ID)
	for rows.Next() {
		var s string
		rows.Scan(&s)
		details = append(details, s)
	}
	rows.Close()
	slices.Sort(details)
	if !slices.Equal(details, []string{`revoked "one", read and write`, `revoked "two", read`}) {
		t.Errorf("FR-153.7: logged %q", details)
	}
}

// FR-151.14: a call writes nothing; its last use waits in memory for the
// sweep, which stores the newest.
func TestLastUse(t *testing.T) {
	e := dbtest.Open(t)
	ctx, now := context.Background(), time.Now().Truncate(time.Second)
	ada := account(t, e, "ada", people.NoRole)
	tok, id := create(t, e, ada, "s", false, 0, now)
	auth := tokens.NewAuth(e.DB.R, false)
	e.Touched()
	for _, at := range []time.Time{now.Add(time.Minute), now.Add(3 * time.Minute), now.Add(2 * time.Minute)} {
		if _, err := auth.Authenticate(ctx, tok, at); err != nil {
			t.Fatal(err)
		}
	}
	if got := auth.LastUsed(id); !got.Equal(now.Add(3 * time.Minute)) {
		t.Errorf("in memory: %v", got)
	}
	if list, _ := tokens.List(ctx, e.DB.R, ada.ID); !list[0].LastUsed.IsZero() {
		t.Error("NFR-06: a call wrote its last use")
	}
	e.Do(t, auth.Uses())
	if list, _ := tokens.List(ctx, e.DB.R, ada.ID); !list[0].LastUsed.Equal(now.Add(3 * time.Minute)) {
		t.Errorf("stored %v", list[0].LastUsed)
	}
	if got := e.Touched(); !slices.Contains(got, tokens.Topic(ada.ID)) {
		t.Errorf("touched %v", got)
	}
	if !auth.LastUsed(id).IsZero() {
		t.Error("Uses kept the use in memory")
	}
	e.Do(t, auth.Uses()) // nothing to store
}

// FR-153.8: an address whose tokens fail 5 times within 15 minutes waits
// 15 minutes with its bad tokens; a valid token passes, and another
// address does not wait.
func TestFailuresLimited(t *testing.T) {
	e := dbtest.Open(t)
	ctx, now := context.Background(), time.Now()
	ada := account(t, e, "ada", people.NoRole)
	tok, _ := create(t, e, ada, "s", false, 0, now)
	auth := tokens.NewAuth(e.DB.R, false)
	bad, _ := tokens.New()
	for i := range 5 {
		if _, err := auth.Check(ctx, bad, "1.2.3.4", now.Add(time.Duration(i)*time.Minute)); !errors.Is(err, api.ErrUnauthorized) {
			t.Fatalf("failure %d: %v", i, err)
		}
	}
	at := now.Add(5 * time.Minute)
	if _, err := auth.Check(ctx, bad, "1.2.3.4", at); !errors.Is(err, tokens.ErrBlocked) {
		t.Errorf("a bad token from the blocked address: %v", err)
	}
	if _, err := auth.Check(ctx, tok, "1.2.3.4", at); err != nil {
		t.Errorf("a valid token from the blocked address: %v", err)
	}
	if _, err := auth.Check(ctx, tok, "5.6.7.8", at); err != nil {
		t.Errorf("another address: %v", err)
	}
	if _, err := auth.Check(ctx, tok, "1.2.3.4", now.Add(20*time.Minute)); err != nil {
		t.Errorf("after the wait: %v", err)
	}
}

// Tokens that expired more than 30 days ago go with the sweep.
func TestSweep(t *testing.T) {
	e := dbtest.Open(t)
	ctx, now := context.Background(), time.Now()
	ada := account(t, e, "ada", people.NoRole)
	create(t, e, ada, "long gone", false, 30, now.Add(-61*24*time.Hour))
	create(t, e, ada, "just expired", false, 30, now.Add(-31*24*time.Hour))
	create(t, e, ada, "forever", false, 0, now.Add(-400*24*time.Hour))
	e.Do(t, tokens.Sweep{At: now})
	list, _ := tokens.List(ctx, e.DB.R, ada.ID)
	var names []string
	for _, l := range list {
		names = append(names, l.Name)
	}
	if !slices.Equal(names, []string{"forever", "just expired"}) {
		t.Errorf("after the sweep: %v", names)
	}
	if !list[1].Expired(now) || list[0].Expired(now) {
		t.Error("Expired")
	}
}

// FR-153.4, FR-153.6, FR-151.9: a token that goes (revoked, deactivated,
// erased or swept) leaves no kept answer and no last use behind, and its
// id is never given to another token.
func TestGoneTokens(t *testing.T) {
	e := dbtest.Open(t)
	ctx, now := context.Background(), time.Now()
	root := account(t, e, "root", people.Admin)
	auth := tokens.NewAuth(e.DB.R, false)
	fctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go auth.Follow(fctx, e.W)()
	keep := func(id int64, person string) {
		e.Do(t, writer.Func(func(tx *writer.Tx) error {
			_, err := tx.Exec(`INSERT INTO api_idempotency (token, person, key, route, body_hash, status, response, at) VALUES (?, ?, 'k', 'POST /x', x'00', 200, x'7b7d', ?)`,
				fmt.Sprint(id), person, now.UnixMilli())
			return err
		}))
	}
	var seen []int64
	for _, way := range []string{"revoke", "deactivate", "erase", "sweep"} {
		p := account(t, e, "p-"+way, people.NoRole)
		days, at := 0, now
		if way == "sweep" {
			days, at = 30, now.Add(-61*24*time.Hour)
		}
		tok, id := create(t, e, p, way, true, days, at)
		if slices.Contains(seen, id) {
			t.Errorf("%s: the id %d of a gone token again", way, id)
		}
		seen = append(seen, id)
		used := now
		if way == "sweep" {
			used = at.Add(time.Hour) // before it expired, so the sweep has a last use to forget
		}
		if _, err := auth.Authenticate(ctx, tok, used); err != nil || auth.LastUsed(id).IsZero() {
			t.Fatalf("%s: %v, last use %v", way, err, auth.LastUsed(id))
		}
		keep(id, p.ID)
		switch way {
		case "revoke":
			e.Do(t, tokens.Revoke{By: by(p, now), Token: id})
		case "deactivate":
			e.Do(t, people.SetActive{Admin: root, Account: p.ID, Active: false, At: now})
		case "erase":
			e.Do(t, people.EraseAccount{Admin: root, Account: p.ID, At: now})
		case "sweep":
			e.Do(t, tokens.Sweep{At: now})
		}
		var kept int
		e.DB.R.QueryRow(`SELECT count(*) FROM api_idempotency WHERE token = ?`, fmt.Sprint(id)).Scan(&kept)
		if kept != 0 {
			t.Errorf("%s: %d kept answers of the gone token", way, kept)
		}
		deadline := time.Now().Add(2 * time.Second)
		for !auth.LastUsed(id).IsZero() && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		if !auth.LastUsed(id).IsZero() {
			t.Errorf("%s: the gone token's last use stays in memory", way)
		}
	}
	// The newest id gone, the next token still gets a new one.
	p := account(t, e, "last", people.NoRole)
	_, id := create(t, e, p, "last", true, 0, now)
	e.Do(t, tokens.Revoke{By: by(p, now), Token: id})
	if _, again := create(t, e, p, "again", true, 0, now); again == id {
		t.Errorf("a new token got the revoked token's id %d", id)
	}
}
