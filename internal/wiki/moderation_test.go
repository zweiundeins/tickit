package wiki

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/docnodes"
)

// DM-07.1: a moderator hides a page's version, never its newest, and shows
// it again; nobody else does, and nobody but staff restores a hidden one.
func TestHideVersion(t *testing.T) {
	e := newEnv(t)
	sp, _ := e.space("ENG", true)
	p := e.page(sunny, CreatePage{Space: sp, Title: "Notes", Doc: paras("One")})
	e.must(SetDocument{By: e.by(rainy), Page: p, Doc: paras("Spam spam")})
	e.must(SetDocument{By: e.by(sunny), Page: p, Doc: paras("One again")})
	var denial *access.Denial
	if err := e.do(HideVersion{By: e.by(member), Page: p, Number: 2, Hidden: true}); !errors.As(err, &denial) {
		t.Errorf("a member hides a version: %v", err)
	}
	if msg := refusal(t, e.do(HideVersion{By: e.by(moderator), Page: p, Number: 3, Hidden: true})); msg == "" {
		t.Error("the newest version was hidden")
	}
	e.must(HideVersion{By: e.by(moderator), Page: p, Number: 2, Hidden: true, Reason: "spam"})
	hidden := func() map[int]bool {
		var vs []VersionInfo
		e.View(t, func(tx *sql.Tx) (err error) {
			vs, _, err = Versions(context.Background(), tx, p, MaxShown, true)
			return err
		})
		m := map[int]bool{}
		for _, v := range vs {
			m[v.Number] = v.Hidden
		}
		return m
	}
	if h := hidden(); !h[2] || h[1] || h[3] {
		t.Errorf("hidden versions %v", h)
	}
	if r := e.row(`SELECT hidden_reason FROM page_versions WHERE page_id = ? AND number = 2`, p); r != "spam" {
		t.Errorf("reason %q", r)
	}
	if msg := refusal(t, e.do(RestoreVersion{By: e.by(member), Page: p, Number: 2})); msg != "A moderator hid this version." {
		t.Errorf("a member restores a hidden version: %q", msg)
	}
	e.must(HideVersion{By: e.by(moderator), Page: p, Number: 2, Hidden: false})
	if h := hidden(); h[2] {
		t.Errorf("shown again: %v", h)
	}
}

// DM-07.1: a hidden image renders as its place without it, wherever a
// document shows it.
func TestHideImage(t *testing.T) {
	e := newEnv(t)
	img := Images()[0].ID
	if err := e.do(HideImage{By: e.by(member), Image: img, Hidden: true}); err == nil {
		t.Error("a member hid an image")
	}
	if err := e.do(HideImage{By: e.by(moderator), Image: "no-such-image", Hidden: true}); !errors.Is(err, access.ErrNotFound) {
		t.Errorf("an unknown image: %v", err)
	}
	d, err := docnodes.ParseDoc([]byte(`{"type":"doc","content":[{"type":"image","attrs":{"imageId":"` + img + `","alt":"A diagram"}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	render := func() string {
		var html string
		e.View(t, func(tx *sql.Tx) error {
			res, err := Resolve(context.Background(), tx, docnodes.References(d), func(string) bool { return true })
			html = docnodes.RenderHTML(d, res)
			return err
		})
		return html
	}
	e.must(HideImage{By: e.by(moderator), Image: img, Hidden: true, Reason: "not for here"})
	if html := render(); html != `<figure class="doc-image doc-image--hidden"><p>Image hidden by a moderator</p></figure>` {
		t.Errorf("hidden: %s", html)
	}
	e.must(HideImage{By: e.by(moderator), Image: img, Hidden: false})
	if html := render(); html == "" || !strings.Contains(html, `/img/lib/`+img) {
		t.Errorf("shown again: %s", html)
	}
}

// F9 (security scan), DM-07.1: a moderator hides and deletes a page in an
// archived space, where nobody trashes one; others still may not hide.
func TestHidePageInArchivedSpace(t *testing.T) {
	e := newEnv(t)
	sp, _ := e.space("ENG", true)
	spam := e.page(sunny, CreatePage{Space: sp, Title: "Spam", Doc: paras("Buy now")})
	more := e.page(sunny, CreatePage{Space: sp, Title: "More spam", Doc: paras("Buy more")})
	e.must(writer.Func(func(tx *writer.Tx) error { return access.SetArchived(tx, access.SpaceScope(sp), true) }))
	if msg := refusal(t, e.do(TrashPage{By: e.by(moderator), Page: spam})); msg != "This space is archived." {
		t.Errorf("trash in an archived space: %q", msg)
	}
	var denial *access.Denial
	if err := e.do(HidePage{By: e.by(admin), Page: spam}); !errors.As(err, &denial) {
		t.Errorf("the space's admin hides a page: %v", err)
	}
	e.must(HidePage{By: e.by(moderator), Page: spam})
	if s := e.pageState(spam); s.State != Trashed || e.row(`SELECT trashed_by FROM pages WHERE id = ?`, spam) != moderator.ID {
		t.Errorf("hidden: %s by %s", s.State, e.row(`SELECT trashed_by FROM pages WHERE id = ?`, spam))
	}
	e.must(RemovePage{By: e.by(moderator), Page: more})
	if state := e.row(`SELECT state FROM pages WHERE id = ?`, more); state != "deleted" {
		t.Errorf("deleted: %s", state)
	}
}

// F12 (security scan), DM-07.1: a moderator's hide of a page its author
// trashed makes it the moderator's, which only staff restore.
func TestHideTrashedPage(t *testing.T) {
	e := newEnv(t)
	sp, home := e.space("ENG", true)
	p := e.page(sunny, CreatePage{Space: sp, Parent: home, Title: "Spam", Doc: paras("Buy now")})
	e.must(TrashPage{By: e.by(sunny), Page: p})
	was := e.row(`SELECT trash_parent || '/' || trash_rank FROM pages WHERE id = ?`, p)
	e.must(HidePage{By: e.by(moderator), Page: p})
	if by := e.row(`SELECT trashed_by FROM pages WHERE id = ?`, p); by != moderator.ID {
		t.Errorf("trashed by %s", by)
	}
	if now := e.row(`SELECT trash_parent || '/' || trash_rank FROM pages WHERE id = ?`, p); now != was {
		t.Errorf("where it was: %s, then %s", was, now)
	}
	n := e.row(`SELECT count(*) FROM lith_events WHERE stream_id = ?`, p)
	e.must(HidePage{By: e.by(moderator), Page: p})
	if again := e.row(`SELECT count(*) FROM lith_events WHERE stream_id = ?`, p); again != n {
		t.Errorf("a second hide appended: %s, then %s events", n, again)
	}
	var denial *access.Denial
	if err := e.do(RestorePage{By: e.by(admin), Page: p, Demo: true}); !errors.As(err, &denial) {
		t.Errorf("the space's admin restores a hidden page: %v", err)
	}
}
