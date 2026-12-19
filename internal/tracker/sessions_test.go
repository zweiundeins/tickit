package tracker

import (
	"errors"
	"net/url"
	"strings"
	"testing"
)

// FR-157.7, FR-157.8: a new issue without a session gets its project's
// default in the creating command, one with a session keeps it; a
// malformed session or "none" is refused; SetSession and UpdateIssue
// change it with MP-08's conflict check and its history; a change of the
// default changes no issue.
func TestSessions(t *testing.T) {
	e := newEnv(t)
	id := e.result(CreateProject{By: e.by(admin), Key: "OPS", Name: "Ops", Open: true, DefaultSession: " tickit "})["id"]
	if p, err := ProjectByID(ctx, e.DB.R, id); err != nil || p.DefaultSession != "tickit" {
		t.Fatalf("the default session %q %v", p.DefaultSession, err)
	}
	def := e.issue(admin, CreateIssue{Project: id})
	own := e.issue(admin, CreateIssue{Project: id, Session: "libretto"})
	if s, o := e.state(def), e.state(own); s.Session != "tickit" || o.Session != "libretto" {
		t.Errorf("FR-157.8: the sessions %q and %q", s.Session, o.Session)
	}
	for _, bad := range []string{"with space", "none", strings.Repeat("x", MaxSession+1), "a/b"} {
		if err := e.do(CreateIssue{By: e.by(admin), Project: id, Type: Task, Summary: "Bad", Session: bad}); refusal(t, err) != SessionRefusal {
			t.Errorf("FR-157.7: the session %q: %v", bad, err)
		}
		if err := e.do(EditProject{By: e.by(admin), Project: id, DefaultSession: &bad}); refusal(t, err) != SessionRefusal {
			t.Errorf("FR-157.8: the default session %q: %v", bad, err)
		}
	}
	if _, ok := NormalizeSession("a.b_c:d-9"); !ok {
		t.Error("FR-157.7: a session of every allowed character is refused")
	}
	other := "tower"
	e.must(EditProject{By: e.by(admin), Project: id, DefaultSession: &other})
	if s := e.state(def); s.Session != "tickit" {
		t.Errorf("FR-157.8: a new default changed an issue: %q", s.Session)
	}
	if n := e.state(e.issue(admin, CreateIssue{Project: id})); n.Session != "tower" {
		t.Errorf("FR-157.8: the new default %q", n.Session)
	}
	none := ""
	e.must(EditProject{By: e.by(admin), Project: id, DefaultSession: &none})
	if n := e.state(e.issue(admin, CreateIssue{Project: id})); n.Session != "" {
		t.Errorf("FR-157.8: a cleared default gave %q", n.Session)
	}

	seen := e.state(def).Version
	e.must(SetSession{By: e.by(rainy), Issue: def, Seen: seen, Session: "sessel"})
	var c *Conflict
	if err := e.do(SetSession{By: e.by(sunny), Issue: def, Seen: seen, Session: "other"}); !errors.As(err, &c) || c.Field != FieldSession {
		t.Errorf("MP-08: a stale session change: %v", err)
	}
	if err := e.do(UpdateIssue{By: e.by(sunny), Issue: def, Seen: seen, Strict: true, Edits: []FieldEdit{{Field: FieldSession, Text: "other"}}}); !errors.As(err, &c) || c.Field != FieldSession {
		t.Errorf("FR-151.7: a stale session update: %v", err)
	}
	e.must(UpdateIssue{By: e.by(sunny), Issue: def, Seen: AnyVersion, Edits: []FieldEdit{{Field: FieldSession}}})
	if s := e.state(def); s.Session != "" {
		t.Errorf("a cleared session %q", s.Session)
	}
	h, err := History(ctx, e.DB.R, def)
	if err != nil {
		t.Fatal(err)
	}
	var changes []string
	for _, x := range h {
		if x.Field == FieldSession {
			changes = append(changes, x.OldRaw+">"+x.NewRaw)
		}
	}
	if strings.Join(changes, " ") != "tickit>sessel sessel>" {
		t.Errorf("FR-157.7: the session's history %v", changes)
	}
}

// FR-157.9: the list filters by session exactly, several names by commas
// or repeated, "none" the issues without one; FR-157.7: the page shows
// the field once an issue of the project has a session.
func TestSessionFilter(t *testing.T) {
	e := newEnv(t)
	web, app := e.project("WEB", true), e.project("APP", true)
	e.issue(admin, CreateIssue{Project: web, Session: "tickit"})
	e.issue(admin, CreateIssue{Project: app, Session: "libretto"})
	plain := e.issue(admin, CreateIssue{Project: app})
	found := func(v url.Values) string {
		t.Helper()
		res, err := Search(ctx, e.DB.R, Query{Readable: []string{web, app}, Filter: ParseFilter(v)})
		if err != nil {
			t.Fatal(err)
		}
		var keys []string
		for _, i := range res.Issues {
			keys = append(keys, i.Key+"="+i.Session)
		}
		return strings.Join(keys, " ")
	}
	for _, c := range []struct {
		v    url.Values
		want string
	}{
		{url.Values{"session": {"tickit"}}, "WEB-1=tickit"},
		{url.Values{"session": {"tickit,libretto"}}, "APP-1=libretto WEB-1=tickit"},
		{url.Values{"session": {"tickit", "libretto"}}, "APP-1=libretto WEB-1=tickit"},
		{url.Values{"session": {"none"}}, "APP-2="},
		{url.Values{"session": {"tick"}}, ""},
	} {
		if got := found(c.v); got != c.want {
			t.Errorf("%v: %s, want %s", c.v, got, c.want)
		}
	}
	if f := ParseFilter(url.Values{"session": {"a,b"}}); f.Values().Encode() != "session=a&session=b" {
		t.Errorf("the filter's values %s", f.Values().Encode())
	}
	d, err := IssueDetail(ctx, e.DB.R, plain)
	if err != nil || !d.Sessions {
		t.Errorf("FR-157.7: a project with a session shows the field: %v %v", d.Sessions, err)
	}
	bare := e.project("BAR", true)
	d, err = IssueDetail(ctx, e.DB.R, e.issue(admin, CreateIssue{Project: bare}))
	if err != nil || d.Sessions {
		t.Errorf("FR-157.7: a project without sessions shows the field: %v %v", d.Sessions, err)
	}
}
