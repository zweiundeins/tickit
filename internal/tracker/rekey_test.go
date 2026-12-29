package tracker

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/search"
)

// FR-07.1, FR-07.2: a key change gives every issue the new key with its
// number, and the old keys keep naming the project and its issues.
func TestChangeProjectKey(t *testing.T) {
	e := newEnv(t)
	web := e.project("WEB", false)
	ops := e.project("OPS", true)
	one := e.issue(admin, CreateIssue{Project: web})
	two := e.issue(admin, CreateIssue{Project: web})
	gone := e.issue(admin, CreateIssue{Project: web})
	e.must(DeleteIssue{By: e.by(admin), Issue: gone})
	away := e.issue(admin, CreateIssue{Project: web}) // WEB-4, then OPS-1
	e.must(MoveToProject{By: e.by(admin), Issue: away, Project: ops})

	for _, c := range []struct {
		cmd  ChangeProjectKey
		want string
	}{
		{ChangeProjectKey{Key: "w"}, "A key has 2 to 6 letters A to Z."},
		{ChangeProjectKey{Key: "WEB2"}, "A key has 2 to 6 letters A to Z."},
		{ChangeProjectKey{Key: "ops"}, "The key OPS is taken."},
	} {
		c.cmd.By, c.cmd.Project = e.by(admin), web
		if got := refusal(t, e.do(c.cmd)); got != c.want {
			t.Errorf("%+v: %q", c.cmd, got)
		}
	}
	var denial *access.Denial
	if err := e.do(ChangeProjectKey{By: e.by(member), Project: web, Key: "SHOP"}); !errors.As(err, &denial) {
		t.Errorf("FR-07.1: a member changes the key: %v", err)
	}

	if n, err := IssueCount(ctx, e.DB.R, web); err != nil || n != 2 { // FR-07.1: the deleted and the moved one are not named
		t.Errorf("the confirmation's count: %d %v", n, err)
	}
	res := e.result(ChangeProjectKey{By: e.by(admin), Project: web, Key: " shop "})
	if res["key"] != "SHOP" {
		t.Fatalf("result %v", res)
	}
	p, err := ProjectByKey(ctx, e.DB.R, "web")
	if err != nil || p.ID != web || p.Key != "SHOP" {
		t.Fatalf("FR-07.2: the old key: %+v %v", p, err)
	}
	if keys, _ := ProjectKeys(ctx, e.DB.R, p); !slices.Equal(keys, []string{"SHOP", "WEB"}) {
		t.Errorf("keys %v", keys)
	}
	for key, want := range map[string]struct {
		issue, now string
		moved      bool
	}{
		"WEB-1": {one, "SHOP-1", true}, "shop-2": {two, "SHOP-2", false}, "SHOP-1": {one, "SHOP-1", false},
		"WEB-4": {away, "OPS-1", true}, "SHOP-4": {away, "OPS-1", true},
	} {
		l, err := IssueByKey(ctx, e.DB.R, key)
		if err != nil || l.Issue != want.issue || l.Key != want.now || l.Moved != want.moved {
			t.Errorf("FR-07.2: %s: %+v %v", key, l, err)
		}
	}
	if l, err := IssueByKey(ctx, e.DB.R, "WEB-3"); err != nil || !l.Deleted || l.Key != "SHOP-3" {
		t.Errorf("a deleted issue's old key: %+v %v", l, err)
	}
	if s := e.state(one); s.Key != "SHOP-1" || !slices.Equal(s.Keys, []string{"WEB-1", "SHOP-1"}) {
		t.Errorf("state %+v", s)
	}
	d, _ := IssueDetail(ctx, e.DB.R, two)
	if d.Key != "SHOP-2" || d.ProjectKey != "SHOP" {
		t.Errorf("FR-07.1: the projection: %+v", d)
	}
	h, _ := History(ctx, e.DB.R, one)
	if last := h[len(h)-1]; last.Field != FieldKey || last.Old != "WEB-1" || last.New != "SHOP-1" || last.Actor != admin.ID {
		t.Errorf("FR-07.3: history %+v", last)
	}

	// A new issue takes the new key, and the old one names it too.
	three := e.issue(admin, CreateIssue{Project: web})
	if l, err := IssueByKey(ctx, e.DB.R, "WEB-5"); err != nil || l.Issue != three || l.Key != "SHOP-5" {
		t.Errorf("FR-07.2: a new issue under the old key: %+v %v", l, err)
	}
	readable, _ := Readable(ctx, e.DB.R, admin)
	res2, err := Search(ctx, e.DB.R, Query{Readable: readable, Me: admin.ID, Filter: Filter{Projects: []string{"WEB"}}})
	if err != nil || res2.Total != 3 {
		t.Errorf("FR-07.2: a filter by the old key: %d %v", res2.Total, err)
	}
	res2, _ = Search(ctx, e.DB.R, Query{Readable: readable, Me: admin.ID, Filter: Filter{Text: "web-2"}})
	if res2.Total != 1 || res2.Issues[0].Key != "SHOP-2" {
		t.Errorf("FR-07.2: a search by the old key: %+v", res2)
	}

	hits, err := search.Search(ctx, e.DB.R, search.Query{Text: "web-2", Projects: readable})
	if err != nil || len(hits.Hits) == 0 || hits.Hits[0].Key != "SHOP-2" || hits.Hits[0].Href != "/SHOP-2" {
		t.Errorf("FR-07.2: the search index: %+v %v", hits, err)
	}

	// The old key stays the project's: no other project takes it, and
	// the project takes it back.
	if got := refusal(t, e.do(CreateProject{By: e.by(admin), Key: "WEB", Name: "x"})); got != "The key WEB is taken." {
		t.Errorf("FR-07.1: create with an old key: %q", got)
	}
	if got := refusal(t, e.do(ChangeProjectKey{By: e.by(admin), Project: ops, Key: "web"})); got != "The key WEB is taken." {
		t.Errorf("FR-07.1: another project's old key: %q", got)
	}
	e.must(ChangeProjectKey{By: e.by(siteAdmin), Project: web, Key: "WEB"}) // a site admin may
	if l, err := IssueByKey(ctx, e.DB.R, "SHOP-5"); err != nil || l.Key != "WEB-5" {
		t.Errorf("FR-07.1: taken back: %+v %v", l, err)
	}
	if keys, _ := ProjectKeys(ctx, e.DB.R, Project{ID: web, Key: "WEB"}); !slices.Equal(keys, []string{"WEB", "SHOP"}) {
		t.Errorf("keys after taking back %v", keys)
	}
	if s := e.state(one); s.Key != "WEB-1" || !slices.Equal(s.Keys, []string{"WEB-1", "SHOP-1"}) {
		t.Errorf("state %+v", s)
	}
	if old := e.row(`SELECT old_keys FROM issues WHERE id = ?`, one); old != "SHOP-1" {
		t.Errorf("FR-07.1: an issue lists its key now as old: %q", old)
	}
	if err := e.do(ChangeProjectKey{By: e.by(admin), Project: web, Key: "web"}); err != nil {
		t.Errorf("the key it has: %v", err)
	}

	e.must(ArchiveProject{By: e.by(admin), Project: ops, Archived: true})
	if got := refusal(t, e.do(ChangeProjectKey{By: e.by(admin), Project: ops, Key: "OPZ"})); got != "This project is archived." {
		t.Errorf("FR-07.1: archived: %q", got)
	}
}

// FR-07.1: a project keeps at most 10 old keys; taking one back adds none.
func TestOldKeysCap(t *testing.T) {
	e := newEnv(t)
	web := e.project("WEB", false)
	for _, k := range []string{"KA", "KB", "KC", "KD", "KE", "KF", "KG", "KH", "KI", "KJ"} {
		e.must(ChangeProjectKey{By: e.by(siteAdmin), Project: web, Key: k})
	}
	if got := refusal(t, e.do(ChangeProjectKey{By: e.by(siteAdmin), Project: web, Key: "KK"})); got != "This project has had 10 keys before; take one of them back." {
		t.Errorf("an 11th old key: %q", got)
	}
	e.must(ChangeProjectKey{By: e.by(siteAdmin), Project: web, Key: "WEB"})
	e.must(ChangeProjectKey{By: e.by(siteAdmin), Project: web, Key: "KA"})
	if keys, _ := ProjectKeys(ctx, e.DB.R, Project{ID: web, Key: "KA"}); len(keys) != 11 {
		t.Errorf("keys after taking back %v", keys)
	}
}

// F22, FR-07.1: a project's Admin changes its key 3 times a day, taking
// old keys back included, since each change writes an event on every
// issue; a site admin is not limited, and a day later the Admin may again.
func TestKeyChangesPerDay(t *testing.T) {
	e := newEnv(t)
	web := e.project("WEB", false)
	for _, k := range []string{"AB", "WEB", "AB"} {
		e.must(ChangeProjectKey{By: e.by(admin), Project: web, Key: k})
	}
	if got := refusal(t, e.do(ChangeProjectKey{By: e.by(admin), Project: web, Key: "WEB"})); got != "This project's key changed 3 times in the last day. Try again tomorrow." {
		t.Errorf("a fourth change: %q", got)
	}
	e.must(ChangeProjectKey{By: e.by(siteAdmin), Project: web, Key: "WEB"})
	e.now = e.now.Add(24 * time.Hour)
	e.must(ChangeProjectKey{By: e.by(admin), Project: web, Key: "AB"})
}
