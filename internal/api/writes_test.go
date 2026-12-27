package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zweiundeins/lith/events"
	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/dbtest"
	"github.com/zweiundeins/tickit/internal/notify"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tabs"
	"github.com/zweiundeins/tickit/internal/tracker"
)

var t0 = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

var (
	mia  = people.Person{ID: "a-0192a000-0000-7000-8000-00000000000b", Kind: people.Account, Name: "Mia Member"}
	vera = people.Person{ID: "a-0192a000-0000-7000-8000-00000000000a", Kind: people.Account, Name: "Vera Viewer"}
	otto = people.Person{ID: "a-0192a000-0000-7000-8000-00000000000f", Kind: people.Account, Name: "Otto Outsider"}
	adam = people.Person{ID: "a-0192a000-0000-7000-8000-00000000000c", Kind: people.Account, Name: "Adam Admin"}
)

// wenv is a database with the tracker's and notify's parts, Writes on it
// and a fake of the reads' Issue: the key, the summary and the version.
type wenv struct {
	*dbtest.Env
	t      *testing.T
	runner *events.Runner
	w      *Writes
	ops    int
	now    time.Time
	loads  []string
	open   string // WEB, open
	closed string // SEC, closed: Mia a Member, Vera a Viewer
}

func newWenv(t *testing.T) *wenv {
	t.Helper()
	e := &wenv{Env: dbtest.Open(t), t: t, now: t0}
	st := events.Must(events.New(append(tracker.Parts(), notify.Parts()...)...))
	tracker.Bind(st)
	notify.Bind(e.W)
	t.Cleanup(func() { tracker.Bind(nil); notify.Bind(nil) })
	e.Do(t, people.SeedPeople{At: t0})
	e.Do(t, writer.Func(func(tx *writer.Tx) error {
		for _, p := range []people.Person{mia, vera, otto, adam} {
			if _, err := tx.Exec(`INSERT INTO people (id, kind, display_name, hue, created_at, last_seen_at) VALUES (?, 'account', ?, 0, 0, 0)`, p.ID, p.Name); err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT INTO accounts (person_id, email, username, full_name, password_hash, site_role) VALUES (?, ?, ?, ?, 'x', 'none')`,
				p.ID, p.ID+"@example.com", p.ID, p.Name); err != nil {
				return err
			}
		}
		return nil
	}))
	e.runner = e.Run(t, st)
	e.w = NewWrites(e.DB, e.W, e.load)
	e.open = e.result(tracker.CreateProject{By: e.by(adam), Key: "WEB", Name: "Website", Open: true})["id"]
	e.closed = e.result(tracker.CreateProject{By: e.by(adam), Key: "SEC", Name: "Security"})["id"]
	e.Do(t, writer.Func(func(tx *writer.Tx) error {
		if err := access.SetMember(tx, access.ProjectScope(e.closed), mia.ID, access.Member, adam.ID, t0); err != nil {
			return err
		}
		return access.SetMember(tx, access.ProjectScope(e.closed), vera.ID, access.Viewer, adam.ID, t0)
	}))
	return e
}

func (e *wenv) by(p people.Person) tabs.By {
	e.ops++
	e.now = e.now.Add(time.Second)
	return tabs.By{Actor: p, Op: fmt.Sprint("op", e.ops), At: e.now}
}

// caller is p's token, read and write unless ro.
func (e *wenv) caller(p people.Person, ro ...bool) Caller {
	e.ops++
	e.now = e.now.Add(time.Second)
	return Caller{Token: Token{ID: "t-" + p.ID, Person: p, Write: len(ro) == 0}, Op: fmt.Sprint("api", e.ops), At: e.now}
}

func (e *wenv) result(cmd writer.ResultCommand) map[string]string {
	e.t.Helper()
	b, err := e.W.DoValue(context.Background(), func(tx *writer.Tx) ([]byte, error) { return cmd.ApplyResult(tx) })
	if err != nil {
		e.t.Fatalf("%T: %v", cmd, err)
	}
	var m map[string]string
	json.Unmarshal(b, &m)
	return m
}

// load is the fake of the reads: the issue's key, summary and versions.
func (e *wenv) load(ctx context.Context, c Caller, key string) (Issue, error) {
	e.loads = append(e.loads, key)
	var is Issue
	err := e.DB.View(ctx, func(tx *sql.Tx) error {
		l, err := tracker.IssueByKey(ctx, tx, key)
		if err != nil {
			return err
		}
		d, err := tracker.IssueDetail(ctx, tx, l.Issue)
		if err != nil {
			return err
		}
		var dv int64
		if h, err := tracker.DescriptionHead(ctx, tx, l.Issue); err == nil {
			dv = h.Version
		}
		is.Key, is.Summary = d.Key, d.Summary
		is.Version = fmt.Sprintf("%d.%d", d.Version, dv)
		return nil
	})
	return is, err
}

// state is an issue's state by key.
func (e *wenv) state(key string) tracker.IssueState {
	e.t.Helper()
	var s tracker.IssueState
	e.View(e.t, func(tx *sql.Tx) error {
		l, err := tracker.IssueByKey(context.Background(), tx, key)
		if err != nil {
			return err
		}
		s, _, err = tracker.StateAt(context.Background(), tx, l.Issue, 0)
		return err
	})
	return s
}

// settle waits until the reactions have handled every event.
func (e *wenv) settle() {
	e.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for calm := 0; calm < 3; {
		calm++
		for _, p := range e.runner.Stats().Projectors {
			if p.CatchUp && (p.Lag > 0 || p.Status != "live") {
				calm = 0
			}
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("reactions behind after 5s")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// apiErr returns err as an *Error, failing the test otherwise.
func apiErr(t *testing.T, err error) *Error {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("want an *api.Error, got %v", err)
	}
	return e
}

func patch(fields string) IssuePatch {
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(fields), &m); err != nil {
		panic(err)
	}
	return IssuePatch{Fields: m}
}

// FR-151.3: a read-only token writes nothing (403); a project the person
// may not read is not found (404); a Viewer may not write (403).
func TestWritesRights(t *testing.T) {
	e := newWenv(t)
	ctx := context.Background()
	web, err := e.w.CreateIssue(ctx, e.caller(mia), NewIssue{Project: "WEB", Type: "Task", Summary: "Open"})
	if err != nil {
		t.Fatal(err)
	}
	sec, err := e.w.CreateIssue(ctx, e.caller(mia), NewIssue{Project: "sec", Type: "task", Summary: "Closed"})
	if err != nil {
		t.Fatal(err)
	}
	ro := e.caller(mia, true)
	for name, err := range map[string]error{
		"create":     second(e.w.CreateIssue(ctx, ro, NewIssue{Project: "WEB", Type: "Task", Summary: "No"})),
		"update":     second(e.w.UpdateIssue(ctx, ro, web.Key, patch(`{"summary":"No"}`))),
		"transition": second(e.w.Transition(ctx, ro, web.Key, TransitionIn{Status: "Done"})),
		"comment":    second(e.w.AddComment(ctx, ro, web.Key, CommentIn{Body: "No"})),
		"link":       second(e.w.Link(ctx, ro, web.Key, LinkIn{Kind: "blocks", Issue: sec.Key})),
	} {
		if a := apiErr(t, err); a.Status != http.StatusForbidden || a.Code != CodeForbidden {
			t.Errorf("%s with a read-only token: %+v", name, a)
		}
	}
	if s := e.state(web.Key); s.Summary != "Open" || s.Version != 1 {
		t.Errorf("a read-only token changed %+v", s)
	}
	// Otto may not read SEC: every call is 404, as for a key that names nothing.
	for name, err := range map[string]error{
		"create":     second(e.w.CreateIssue(ctx, e.caller(otto), NewIssue{Project: "SEC", Type: "Task", Summary: "No"})),
		"parent":     second(e.w.CreateIssue(ctx, e.caller(otto), NewIssue{Project: "SEC", Type: "Task", Summary: "No", Parent: "NOPE-1"})),
		"update":     second(e.w.UpdateIssue(ctx, e.caller(otto), sec.Key, patch(`{"summary":"No"}`))),
		"transition": second(e.w.Transition(ctx, e.caller(otto), sec.Key, TransitionIn{Status: "Done"})),
		"comment":    second(e.w.AddComment(ctx, e.caller(otto), sec.Key, CommentIn{Body: "No"})),
		"link":       second(e.w.Link(ctx, e.caller(otto), sec.Key, LinkIn{Kind: "blocks", Issue: web.Key})),
		"no project": second(e.w.CreateIssue(ctx, e.caller(otto), NewIssue{Project: "NOPE", Type: "Task", Summary: "No"})),
		"no issue":   second(e.w.UpdateIssue(ctx, e.caller(otto), "WEB-99", patch(`{"summary":"No"}`))),
	} {
		if a := apiErr(t, err); a.Status != http.StatusNotFound || a.Code != CodeNotFound {
			t.Errorf("%s by an outsider: %+v", name, a)
		}
	}
	// A link to an issue Otto may not read is refused as if it did not exist.
	a := apiErr(t, second(e.w.Link(ctx, e.caller(otto), web.Key, LinkIn{Kind: "blocks", Issue: sec.Key})))
	if a.Status != http.StatusUnprocessableEntity || a.Field != tracker.FieldLinks || a.Message != "No issue has the key SEC-1." {
		t.Errorf("a link to an unreadable issue: %+v", a)
	}
	// Vera reads SEC and may comment, but not edit (section 3.2).
	a = apiErr(t, second(e.w.UpdateIssue(ctx, e.caller(vera), sec.Key, patch(`{"summary":"No"}`))))
	if a.Status != http.StatusForbidden || a.Code != CodeForbidden || a.Message == "" {
		t.Errorf("a viewer's update: %+v", a)
	}
	if _, err := e.w.AddComment(ctx, e.caller(vera), sec.Key, CommentIn{Body: "Seen."}); err != nil {
		t.Errorf("a viewer's comment: %v", err)
	}
}

func second[T any](_ T, err error) error { return err }

// FR-151.5, FR-151.6, FR-151.10: create and patch by the token's person,
// in markup; null clears, labels replace, a refusal stores nothing, and
// history and notifications name the person.
func TestWritesCreateAndPatch(t *testing.T) {
	e := newWenv(t)
	ctx := context.Background()
	_, err := e.w.CreateIssue(ctx, e.caller(mia), NewIssue{Project: "WEB", Type: "Epic", Summary: "Login"})
	if err != nil {
		t.Fatal(err)
	}
	is, err := e.w.CreateIssue(ctx, e.caller(mia), NewIssue{Project: "WEB", Type: "Story", Summary: "Fix it",
		Description: "# Steps\n\n- open [[WEB-1]]\n- ask @" + adam.ID, Priority: "High", Labels: []string{"ui"}, Parent: "web-1", Assignee: adam.ID})
	if err != nil {
		t.Fatal(err)
	}
	if is.Key != "WEB-2" || e.loads[len(e.loads)-1] != "WEB-2" {
		t.Fatalf("the answer %+v, loads %v", is, e.loads)
	}
	s := e.state("WEB-2")
	if s.Reporter != mia.ID || s.Priority != tracker.High || s.Assignee != adam.ID || s.Parent == "" || !strings.Contains(string(s.Description), `"heading"`) ||
		!strings.Contains(string(s.Description), `"issue_chip"`) || !strings.Contains(string(s.Description), `"mention"`) {
		t.Errorf("the created issue: %+v", s)
	}
	e.settle()
	var n []notify.Notification
	e.View(t, func(tx *sql.Tx) (err error) { n, err = notify.List(ctx, tx, adam.ID, 10); return err })
	if len(n) == 0 || n[len(n)-1].Actor != mia.ID {
		t.Errorf("FR-151.10: adam's notifications %+v", n)
	}
	// A PATCH of several fields; nulls clear.
	p := patch(`{"summary":"Fix the login","priority":"critical","assignee":null,"parent":null,"due":"2026-12-24","estimate":2.5,"labels":["UI","auth"]}`)
	if _, err := e.w.UpdateIssue(ctx, e.caller(mia), "WEB-2", p); err != nil {
		t.Fatal(err)
	}
	s = e.state("WEB-2")
	if s.Summary != "Fix the login" || s.Priority != tracker.Critical || s.Assignee != "" || s.Parent != "" || s.Due != "2026-12-24" ||
		s.Estimate == nil || *s.Estimate != 150 || !slices.Equal(s.Labels, []string{"ui", "auth"}) {
		t.Errorf("after the patch: %+v", s)
	}
	var h []tracker.Entry
	e.View(t, func(tx *sql.Tx) error {
		l, err := tracker.IssueByKey(ctx, tx, "WEB-2")
		if err == nil {
			h, err = tracker.History(ctx, tx, l.Issue)
		}
		return err
	})
	for _, entry := range h {
		if entry.Actor != mia.ID {
			t.Errorf("FR-155: %s by %s", entry.Field, entry.Actor)
		}
	}
	// FR-151.6: one refused field stores none.
	v := e.state("WEB-2").Version
	a := apiErr(t, second(e.w.UpdateIssue(ctx, e.caller(mia), "WEB-2", patch(`{"priority":"low","summary":"`+strings.Repeat("x", 300)+`"}`))))
	if a.Status != http.StatusUnprocessableEntity || a.Code != CodeRefused || a.Field != "summary" || a.Message != "A summary has 1 to 255 characters." {
		t.Errorf("a long summary: %+v", a)
	}
	for body, want := range map[string]*Error{
		`{"summary":null}`:         {Status: 422, Code: CodeRefused, Field: "summary"},
		`{"status":"done"}`:        {Status: 400, Code: CodeInvalid, Field: "status"},
		`{"estimate":"2h"}`:        {Status: 400, Code: CodeInvalid, Field: "estimate"},
		`{"labels":"ui"}`:          {Status: 400, Code: CodeInvalid, Field: "labels"},
		`{"assignee":"nobody"}`:    {Status: 422, Code: CodeRefused, Field: "assignee"},
		`{"parent":"WEB-99"}`:      {Status: 422, Code: CodeRefused, Field: "parent"},
		`{"type":"subtask"}`:       {Status: 422, Code: CodeRefused, Field: "type"},
		`{"due":"24.12.2026"}`:     {Status: 422, Code: CodeRefused, Field: "due"},
		`{"labels":["has space"]}`: {Status: 422, Code: CodeRefused, Field: "labels"},
		`{"description":"` + strings.Repeat("x", 20001) + `"}`: {Status: 422, Code: CodeRefused, Field: "description"},
	} {
		a := apiErr(t, second(e.w.UpdateIssue(ctx, e.caller(mia), "WEB-2", patch(body))))
		if a.Status != want.Status || a.Code != want.Code || a.Field != want.Field || a.Message == "" {
			if len(body) > 60 {
				body = body[:60]
			}
			t.Errorf("%s: %+v", body, a)
		}
	}
	if got := e.state("WEB-2").Version; got != v {
		t.Errorf("refused patches stored: version %d, want %d", got, v)
	}
	if _, err := e.w.UpdateIssue(ctx, e.caller(mia), "WEB-2", IssuePatch{IfMatch: "7"}); apiErr(t, err).Code != CodeInvalid {
		t.Errorf("a malformed If-Match: %v", err)
	}
}

// FR-151.5: a plan's issue is one call: its due date and estimate, me as
// the assignee, type and priority in any case; a PATCH takes me too.
func TestWritesCreatePlanFields(t *testing.T) {
	e := newWenv(t)
	ctx := context.Background()
	est := 1.25
	is, err := e.w.CreateIssue(ctx, e.caller(mia), NewIssue{Project: "WEB", Type: "TASK", Priority: "High", Summary: "Plan step", Assignee: "me", Due: "2027-01-15", Estimate: &est})
	if err != nil {
		t.Fatal(err)
	}
	s := e.state(is.Key)
	if s.Type != tracker.Task || s.Priority != tracker.High || s.Assignee != mia.ID || s.Due != "2027-01-15" || s.Estimate == nil || *s.Estimate != 75 {
		t.Errorf("the created issue: %+v", s)
	}
	for in, field := range map[*NewIssue]string{
		{Project: "WEB", Type: "task", Summary: "x", Due: "15.01.2027"}:   "due",
		{Project: "WEB", Type: "task", Summary: "x", Estimate: new(-1.0)}: "estimate",
		{Project: "WEB", Type: "task", Summary: "x", Assignee: "you"}:     "assignee",
	} {
		if a := apiErr(t, second(e.w.CreateIssue(ctx, e.caller(mia), *in))); a.Field != field {
			t.Errorf("%+v: %+v", *in, a)
		}
	}
	if _, err := e.w.UpdateIssue(ctx, e.caller(mia), is.Key, patch(`{"assignee":null}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.w.UpdateIssue(ctx, e.caller(adam), is.Key, patch(`{"assignee":"ME"}`)); err != nil {
		t.Fatal(err)
	}
	if got := e.state(is.Key).Assignee; got != adam.ID {
		t.Errorf("assignee me: %q", got)
	}
}

// FR-151.5, FR-22: an unlink names the link as Link does, from either
// side; a link that is not there changes nothing.
func TestWritesUnlink(t *testing.T) {
	e := newWenv(t)
	ctx := context.Background()
	one, _ := e.w.CreateIssue(ctx, e.caller(mia), NewIssue{Project: "WEB", Type: "Task", Summary: "One"})
	two, _ := e.w.CreateIssue(ctx, e.caller(mia), NewIssue{Project: "WEB", Type: "Task", Summary: "Two"})
	if _, err := e.w.Link(ctx, e.caller(mia), one.Key, LinkIn{Kind: "blocks", Issue: two.Key}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.w.Unlink(ctx, e.caller(mia), two.Key, LinkIn{Kind: "is blocked by", Issue: one.Key}); err != nil {
		t.Fatal(err)
	}
	if l := e.state(one.Key).Links; len(l) != 0 || len(e.state(two.Key).Links) != 0 {
		t.Errorf("links after the unlink: %+v", l)
	}
	v := e.state(one.Key).Version
	if _, err := e.w.Unlink(ctx, e.caller(mia), one.Key, LinkIn{Kind: "blocks", Issue: two.Key}); err != nil || e.state(one.Key).Version != v {
		t.Errorf("a link that is not there: %v", err)
	}
	if a := apiErr(t, second(e.w.Unlink(ctx, e.caller(mia), one.Key, LinkIn{Kind: "fixes", Issue: two.Key}))); a.Status != 422 || a.Field != tracker.FieldLinks {
		t.Errorf("an unknown kind: %+v", a)
	}
}

// FR-151.7, MP-08: If-Match is checked per field and for the description;
// a 409 names the fields and carries the issue as it is now.
func TestWritesConflicts(t *testing.T) {
	e := newWenv(t)
	ctx := context.Background()
	is, err := e.w.CreateIssue(ctx, e.caller(mia), NewIssue{Project: "WEB", Type: "Task", Summary: "Fix it", Description: "Hello"})
	if err != nil {
		t.Fatal(err)
	}
	etag := is.Version
	if _, err := e.w.UpdateIssue(ctx, e.caller(adam), is.Key, patch(`{"priority":"high"}`)); err != nil {
		t.Fatal(err)
	}
	// Mia's patch from the old version: the priority conflicts, nothing is stored.
	p := patch(`{"priority":"low","summary":"Mine"}`)
	p.IfMatch = `"` + etag + `"`
	a := apiErr(t, second(e.w.UpdateIssue(ctx, e.caller(mia), is.Key, p)))
	if a.Status != http.StatusConflict || a.Code != CodeConflict || !slices.Equal(a.Fields, []string{"priority"}) ||
		!strings.HasPrefix(a.Message, "Adam Admin changed the priority to High") || a.Issue == nil || a.Issue.Version == etag {
		t.Errorf("the conflict: %+v", a)
	}
	if s := e.state(is.Key); s.Summary != "Fix it" || s.Priority != tracker.High {
		t.Errorf("a conflicting patch stored: %+v", s)
	}
	// A field nobody changed applies from the old version.
	p = patch(`{"summary":"Mine"}`)
	p.IfMatch = etag
	if _, err := e.w.UpdateIssue(ctx, e.caller(mia), is.Key, p); err != nil {
		t.Errorf("MP-08.2: %v", err)
	}
	// The description: Adam replaces it, Mia's from the old version conflicts.
	if _, err := e.w.UpdateIssue(ctx, e.caller(adam), is.Key, patch(`{"description":"Hello there"}`)); err != nil {
		t.Fatal(err)
	}
	p = patch(`{"description":"Mine"}`)
	p.IfMatch = etag
	a = apiErr(t, second(e.w.UpdateIssue(ctx, e.caller(mia), is.Key, p)))
	if a.Status != http.StatusConflict || !slices.Equal(a.Fields, []string{"description"}) || a.Issue == nil {
		t.Errorf("the description's conflict: %+v", a)
	}
	// With the issue's ETag now it applies.
	now, _ := e.load(ctx, e.caller(mia), is.Key)
	p.IfMatch = now.Version
	if _, err := e.w.UpdateIssue(ctx, e.caller(mia), is.Key, p); err != nil {
		t.Errorf("with the ETag now: %v", err)
	}
	if got := tracker.DocText(e.state(is.Key).Description); got != "Mine" {
		t.Errorf("the description %q", got)
	}
	// A transition from an old version whose status changed since conflicts.
	if _, err := e.w.Transition(ctx, e.caller(adam), is.Key, TransitionIn{Status: "In Progress"}); err != nil {
		t.Fatal(err)
	}
	a = apiErr(t, second(e.w.Transition(ctx, e.caller(mia), is.Key, TransitionIn{Status: "done", IfMatch: etag})))
	if a.Status != http.StatusConflict || !slices.Equal(a.Fields, []string{"status"}) || a.Issue == nil {
		t.Errorf("the transition's conflict: %+v", a)
	}
}

// FR-151.7: with If-Match, a field changed since that version conflicts
// whoever changed it, the caller too; without it nothing is checked.
func TestWritesStrictIfMatch(t *testing.T) {
	e := newWenv(t)
	ctx := context.Background()
	is, err := e.w.CreateIssue(ctx, e.caller(mia), NewIssue{Project: "WEB", Type: "Task", Summary: "Fix it"})
	if err != nil {
		t.Fatal(err)
	}
	etag := is.Version
	if _, err := e.w.UpdateIssue(ctx, e.caller(mia), is.Key, patch(`{"priority":"high"}`)); err != nil {
		t.Fatal(err)
	}
	p := patch(`{"priority":"low"}`)
	p.IfMatch = `"` + etag + `"`
	if a := apiErr(t, second(e.w.UpdateIssue(ctx, e.caller(mia), is.Key, p))); a.Status != http.StatusConflict || !slices.Equal(a.Fields, []string{"priority"}) {
		t.Errorf("the caller's own change since the ETag: %+v", a)
	}
	if _, err := e.w.Transition(ctx, e.caller(mia), is.Key, TransitionIn{Status: "In Progress"}); err != nil {
		t.Fatal(err)
	}
	if a := apiErr(t, second(e.w.Transition(ctx, e.caller(mia), is.Key, TransitionIn{Status: "done", IfMatch: etag}))); a.Status != http.StatusConflict {
		t.Errorf("the caller's own transition since the ETag: %+v", a)
	}
	if _, err := e.w.UpdateIssue(ctx, e.caller(mia), is.Key, patch(`{"priority":"low"}`)); err != nil {
		t.Errorf("without If-Match: %v", err)
	}
	if _, err := e.w.Transition(ctx, e.caller(mia), is.Key, TransitionIn{Status: "done"}); err != nil {
		t.Errorf("a transition without If-Match: %v", err)
	}
}

// FR-151.7: a description markup cannot say without loss is replaced
// only with description_replace.
func TestWritesDescriptionExact(t *testing.T) {
	e := newWenv(t)
	ctx := context.Background()
	if _, err := e.w.CreateIssue(ctx, e.caller(mia), NewIssue{Project: "WEB", Type: "Task", Summary: "Fix it"}); err != nil {
		t.Fatal(err)
	}
	// Text with a trailing space: markup trims it.
	lossy := json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Ends with a space "}]}]}`)
	if markupExact(ctx, e.DB.R, mia, lossy) {
		t.Fatal("a trailing space counts as exact")
	}
	var issue string
	e.View(t, func(tx *sql.Tx) error {
		l, err := tracker.IssueByKey(ctx, tx, "WEB-1")
		issue = l.Issue
		return err
	})
	e.Do(t, tracker.SetDescription{By: e.by(adam), Issue: issue, Description: lossy})
	a := apiErr(t, second(e.w.UpdateIssue(ctx, e.caller(mia), "WEB-1", patch(`{"description":"Mine","summary":"Also"}`))))
	if a.Status != http.StatusUnprocessableEntity || a.Field != "description" || !strings.Contains(a.Message, "description_replace") {
		t.Errorf("a lossy description: %+v", a)
	}
	if s := e.state("WEB-1"); s.Summary != "Fix it" {
		t.Errorf("the summary changed with a refused description")
	}
	// Other fields need no check, and description_replace replaces it.
	if _, err := e.w.UpdateIssue(ctx, e.caller(mia), "WEB-1", patch(`{"summary":"Also"}`)); err != nil {
		t.Error(err)
	}
	p := patch(`{"description":"Mine"}`)
	p.DescriptionReplace = true
	if _, err := e.w.UpdateIssue(ctx, e.caller(mia), "WEB-1", p); err != nil {
		t.Error(err)
	}
	// Exact documents: markup, mentions with their labels, chips, page links by id.
	for _, d := range []string{
		`{"type":"doc","content":[{"type":"paragraph"}]}`,
		`{"type":"doc","content":[{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"Steps"}]},{"type":"paragraph","content":[{"type":"text","text":"Ask "},{"type":"mention","attrs":{"personId":"` + adam.ID + `","label":"Adam Before"}},{"type":"text","text":" about "},{"type":"issue_chip","attrs":{"key":"WEB-1"}}]}]}`,
	} {
		if !markupExact(ctx, e.DB.R, mia, json.RawMessage(d)) {
			t.Errorf("not exact: %s", d)
		}
	}
}

// FR-151.4: exactness reads markup in the writes' mode, where a delimiter
// beside a space is text; mentions of one person under two labels are exact.
func TestMarkupExactAsWritesRead(t *testing.T) {
	e := newWenv(t)
	ctx := context.Background()
	for _, d := range []string{
		`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Fix "},{"type":"text","marks":[{"type":"strong"}],"text":"this "},{"type":"text","text":"now"}]}]}`,
		`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Fix"},{"type":"text","marks":[{"type":"strike"}],"text":" this"},{"type":"text","text":" now"}]}]}`,
	} {
		if markupExact(ctx, e.DB.R, mia, json.RawMessage(d)) {
			t.Errorf("a mark with a boundary space counts as exact: %s", d)
		}
	}
	two := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"mention","attrs":{"personId":"` + adam.ID + `","label":"Adam Before"}},{"type":"text","text":" and "},{"type":"mention","attrs":{"personId":"` + adam.ID + `","label":"Adam After"}}]}]}`
	if !markupExact(ctx, e.DB.R, mia, json.RawMessage(two)) {
		t.Error("two labels of one person are not exact")
	}
}

// FR-16, FR-65, FR-67, FR-22: transitions by status id or name, comments
// with mentions, links by the issue's wording.
func TestWritesTransitionCommentLink(t *testing.T) {
	e := newWenv(t)
	ctx := context.Background()
	one, _ := e.w.CreateIssue(ctx, e.caller(mia), NewIssue{Project: "WEB", Type: "Task", Summary: "One"})
	two, _ := e.w.CreateIssue(ctx, e.caller(mia), NewIssue{Project: "WEB", Type: "Task", Summary: "Two"})
	if _, err := e.w.Transition(ctx, e.caller(mia), one.Key, TransitionIn{Status: "in review"}); err != nil {
		t.Fatal(err)
	}
	if s := e.state(one.Key); s.Status != tracker.StatusInReview {
		t.Errorf("by name: %s", s.Status)
	}
	if _, err := e.w.Transition(ctx, e.caller(mia), one.Key, TransitionIn{Status: tracker.StatusDone}); err != nil || e.state(one.Key).Status != tracker.StatusDone {
		t.Errorf("by id: %v", err)
	}
	if a := apiErr(t, second(e.w.Transition(ctx, e.caller(mia), one.Key, TransitionIn{Status: "Shipped"}))); a.Status != 422 || a.Field != "status" {
		t.Errorf("an unknown status: %+v", a)
	}
	// A comment with a mention notifies, and answers the comment in markup.
	c, err := e.w.AddComment(ctx, e.caller(mia), two.Key, CommentIn{Body: "Could @" + adam.ID + " look at [[WEB-1]]?"})
	if err != nil {
		t.Fatal(err)
	}
	if c.ID == "" || c.Author != (Person{ID: mia.ID, Name: mia.Name}) || c.Body != "Could @"+adam.ID+" look at [[WEB-1]]?" ||
		!strings.Contains(c.Markdown, "Adam Admin") || !strings.Contains(c.Markdown, "WEB-1") || c.Created.Location() != time.UTC {
		t.Errorf("the comment %+v", c)
	}
	e.settle()
	var n []notify.Notification
	e.View(t, func(tx *sql.Tx) (err error) { n, err = notify.List(ctx, tx, adam.ID, 10); return err })
	if len(n) != 1 || n[0].Kind != notify.Mentioned || n[0].Actor != mia.ID {
		t.Errorf("FR-67: adam's notifications %+v", n)
	}
	for body, field := range map[string]string{"  ": "body", "# Heading\n\n| a | b |\n|---|---|\n| 1 | 2 |": ""} {
		_, err := e.w.AddComment(ctx, e.caller(mia), two.Key, CommentIn{Body: body})
		if field == "" {
			if err != nil {
				t.Errorf("headings and tables stay text in a comment: %v", err)
			}
			continue
		}
		if a := apiErr(t, err); a.Status != 422 || a.Field != field {
			t.Errorf("%q: %+v", body, a)
		}
	}
	// "is blocked by" stores the link the other way round.
	if _, err := e.w.Link(ctx, e.caller(mia), one.Key, LinkIn{Kind: "is blocked by", Issue: "web-2"}); err != nil {
		t.Fatal(err)
	}
	if l := e.state(two.Key).Links; len(l) != 1 || l[0].Type != tracker.Blocks || !l[0].Outward {
		t.Errorf("WEB-2's links %+v", l)
	}
	for in, msg := range map[LinkIn]string{
		{Kind: "blocks", Issue: "WEB-2"}: "These issues are linked so already.",
		{Kind: "blocks", Issue: "WEB-1"}: "An issue cannot link to itself.",
		{Kind: "fixes", Issue: "WEB-2"}:  "Pick blocks, is blocked by, relates to, duplicates or is duplicated by.",
		{Kind: "relates to", Issue: "X"}: "No issue has the key X.",
	} {
		a := apiErr(t, second(e.w.Link(ctx, e.caller(mia), one.Key, in)))
		if a.Status != 422 || a.Field != tracker.FieldLinks || a.Message != msg {
			t.Errorf("%+v: %+v", in, a)
		}
	}
}

// FR-151.8: the error mapping.
func TestWriteError(t *testing.T) {
	plain := errors.New("disk on fire")
	for err, want := range map[error]Error{
		access.ErrNotFound: {Status: 404, Code: CodeNotFound},
		&access.Denial{Refusal: writer.Refusal{Msg: "No."}}:                            {Status: 403, Code: CodeForbidden, Message: "No."},
		&tracker.Conflict{Field: "priority", Refusal: writer.Refusal{Msg: "Changed."}}: {Status: 409, Code: CodeConflict, Message: "Changed.", Fields: []string{"priority"}},
		tabs.Refuse("summary", "Too long."):                                            {Status: 422, Code: CodeRefused, Message: "Too long.", Field: "summary"},
		&writer.Refusal{Msg: "Deleted."}:                                               {Status: 422, Code: CodeRefused, Message: "Deleted."},
	} {
		got := apiErr(t, writeError(err))
		if got.Status != want.Status || got.Code != want.Code || want.Message != "" && got.Message != want.Message || got.Field != want.Field || !slices.Equal(got.Fields, want.Fields) {
			t.Errorf("%v: %+v", err, got)
		}
	}
	if writeError(plain) != plain || writeError(nil) != nil {
		t.Error("other errors pass through")
	}
}

// FR-151.8: a database that fails is a 500, not a project or an issue
// that is not there.
func TestLookupFailureIsNoNotFound(t *testing.T) {
	db, err := sql.Open("sqlite", "file::memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	r := &reader{ctx: context.Background(), q: db, can: map[string]bool{}}
	var e *Error
	if _, err := r.project("WEB"); err == nil || errors.As(err, &e) {
		t.Errorf("project: %v", err)
	}
	if _, err := r.issue("WEB-1"); err == nil || errors.As(err, &e) {
		t.Errorf("issue: %v", err)
	}
	if _, err := r.project("not a key!"); !errors.As(err, &e) || e.Status != http.StatusNotFound {
		t.Errorf("a malformed key: %v", err)
	}
}

// FR-07.5: a comment's answer names the issue's key now, after a rekey.
func TestAddCommentKeyNow(t *testing.T) {
	e := newWenv(t)
	ctx := context.Background()
	is, err := e.w.CreateIssue(ctx, e.caller(mia), NewIssue{Project: "WEB", Type: "Task", Summary: "Fix it"})
	if err != nil {
		t.Fatal(err)
	}
	e.Do(t, tracker.ChangeProjectKey{By: e.by(adam), Project: e.open, Key: "SITE"})
	cm, err := e.w.AddComment(ctx, e.caller(mia), is.Key, CommentIn{Body: "Done."})
	if err != nil || cm.Issue != "SITE-1" {
		t.Errorf("the comment's issue %q: %v", cm.Issue, err)
	}
}

// FR-151.5: a lookup that fails while a write parses its markup is an
// error, not a reference left as text or a refusal.
func TestParseLookupFailure(t *testing.T) {
	db, err := sql.Open("sqlite", "file::memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	r := &textResolver{ctx: context.Background(), q: db, me: mia}
	if r.Issue("WEB-1") || r.err == nil {
		t.Errorf("a closed database: %v", r.err)
	}
	e := newWenv(t)
	ctx := context.Background()
	e.Do(t, writer.Func(func(tx *writer.Tx) error {
		_, err := tx.Exec(`ALTER TABLE uploads RENAME TO uploads_gone`)
		return err
	}))
	_, err = e.w.CreateIssue(ctx, e.caller(mia), NewIssue{Project: "WEB", Type: "Task", Summary: "Fix it",
		Description: "![A diagram](lib:up-" + strings.Repeat("a", 26) + ")"})
	var ae *Error
	if err == nil || errors.As(err, &ae) {
		t.Errorf("a failed lookup: %v", err)
	}
	if res := (&textResolver{ctx: ctx, q: e.DB.R, me: mia}); res.Issue("WEB-9") || res.err != nil {
		t.Errorf("an unknown key is no failure: %v", res.err)
	}
}

// FR-151.7: If-Match is the strong ETag, quoted as HTTP sends it or bare
// as get_issue's version; a weak one or another form is refused.
func TestIfMatchStrongOnly(t *testing.T) {
	e := newWenv(t)
	ctx := context.Background()
	is, err := e.w.CreateIssue(ctx, e.caller(mia), NewIssue{Project: "WEB", Type: "Task", Summary: "Fix it"})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{`W/"` + is.Version + `"`, `W/` + is.Version, `"` + is.Version, `1`, `"1.x"`, `"-1.0"`} {
		p := patch(`{"summary":"Mine"}`)
		p.IfMatch = m
		if a := apiErr(t, second(e.w.UpdateIssue(ctx, e.caller(mia), is.Key, p))); a.Status != http.StatusBadRequest || a.Field != "If-Match" {
			t.Errorf("If-Match %s: %+v", m, a)
		}
		if a := apiErr(t, second(e.w.Transition(ctx, e.caller(mia), is.Key, TransitionIn{Status: "done", IfMatch: m}))); a.Status != http.StatusBadRequest {
			t.Errorf("a transition's If-Match %s: %+v", m, a)
		}
	}
	for _, m := range []string{`"` + is.Version + `"`, is.Version, "", "*"} {
		p := patch(`{"priority":"high"}`)
		p.IfMatch = m
		if _, err := e.w.UpdateIssue(ctx, e.caller(mia), is.Key, p); err != nil {
			t.Errorf("If-Match %q: %v", m, err)
		}
		is, _ = e.load(ctx, e.caller(mia), is.Key)
	}
}

// FR-151.8: the writer's ErrClosed and a shutdown's deadline are a 503.
func TestWriteErrorStopping(t *testing.T) {
	for _, err := range []error{writer.ErrClosed, writer.ErrQueueFull, context.DeadlineExceeded} {
		var e *Error
		if !errors.As(writeError(err), &e) || e.Status != http.StatusServiceUnavailable || e.RetryAfter == 0 {
			t.Errorf("%v: %v", err, writeError(err))
		}
	}
}
