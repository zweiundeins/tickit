package wiki

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/zweiundeins/lith/writer"
)

// FR-78.1, NFR-39: a page's tree reads the top level, its ancestors'
// children and the home page's, and of the closed branches only whether
// they have pages; the revision follows every change to the tree.
func TestTreeOf(t *testing.T) {
	e := newEnv(t)
	sp, home := e.space("ENG", true)
	a := e.page(sunny, CreatePage{Space: sp, Parent: home, Title: "A"})
	b := e.page(sunny, CreatePage{Space: sp, Parent: home, Title: "B"})
	top := e.page(sunny, CreatePage{Space: sp, Title: "Top"})
	topChild := e.page(sunny, CreatePage{Space: sp, Parent: top, Title: "Top child"})
	a1 := e.page(sunny, CreatePage{Space: sp, Parent: a, Title: "A1"})
	a11 := e.page(sunny, CreatePage{Space: sp, Parent: a1, Title: "A11"})
	e.page(sunny, CreatePage{Space: sp, Parent: b, Title: "B1"})
	e.page(sunny, CreatePage{Space: sp, Parent: a11, Title: "A111"})

	tree := func(page string) (tr OpenTree) {
		e.View(t, func(tx *sql.Tx) (err error) { tr, err = TreeOf(context.Background(), tx, sp, page); return err })
		return tr
	}
	titles := func(items []TreeItem) (out []string) {
		for _, it := range items {
			out = append(out, it.Title)
		}
		return out
	}
	tr := tree(a1)
	if !slices.Equal(tr.Path, []string{home, a, a1}) {
		t.Errorf("path %v", tr.Path)
	}
	if got := titles(tr.Children[""]); !slices.Equal(got, []string{"ENG space", "Top"}) {
		t.Errorf("top level %v", got)
	}
	if got := titles(tr.Children[home]); !slices.Equal(got, []string{"A", "B"}) {
		t.Errorf("under home %v", got)
	}
	if got := titles(tr.Children[a]); !slices.Equal(got, []string{"A1"}) || !tr.Children[a][0].HasChildren {
		t.Errorf("under A %+v", tr.Children[a])
	}
	if len(tr.Children) != 3 {
		t.Errorf("read the branches %v", tr.Children) // the top, home, A: not A1's, B's or Top's
	}
	for _, it := range append(tr.Children[""], tr.Children[home]...) {
		if it.HasChildren != (it.ID == home || it.ID == top || it.ID == a || it.ID == b) {
			t.Errorf("%s has children: %v", it.Title, it.HasChildren)
		}
	}
	if tr := tree(""); len(tr.Path) != 0 || len(tr.Children) != 2 {
		t.Errorf("no page: %v %v", tr.Path, tr.Children)
	}
	var children []TreeItem
	e.View(t, func(tx *sql.Tx) (err error) {
		children, err = TreeChildren(context.Background(), tx, sp, top)
		return err
	})
	if len(children) != 1 || children[0].ID != topChild || children[0].HasChildren {
		t.Errorf("Top's children %+v", children)
	}

	rev := tr.Rev
	step := func(what string, changes bool, f func()) {
		t.Helper()
		f()
		now := tree(a1).Rev
		if (now != rev) != changes {
			t.Errorf("%s: rev %d, was %d", what, now, rev)
		}
		rev = now
	}
	step("a label", false, func() { e.must(SetPageLabels{By: e.by(sunny), Page: a, Add: []string{"ops"}}) })
	step("a rename", true, func() { e.must(RenamePage{By: e.by(sunny), Page: a11, Title: "A11 renamed"}) })
	step("a move", true, func() { e.must(MovePage{By: e.by(sunny), Page: topChild, Parent: b}) })
	step("the trash", true, func() { e.must(TrashPage{By: e.by(admin), Page: top}) })
	step("a restore", true, func() { e.must(RestorePage{By: e.by(admin), Page: top}) })
	step("a new page", true, func() { e.page(sunny, CreatePage{Space: sp, Parent: a11, Title: "A112"}) })
}

// FR-78, NFR-39: the tree's reads go through indexes.
func TestTreePlans(t *testing.T) {
	e := newEnv(t)
	sp, home := e.space("ENG", true)
	for _, c := range []struct {
		query string
		args  []any
	}{
		{treeSQL, []any{sp, `["", "` + home + `"]`}},
		{`SELECT rev FROM page_tree_revs WHERE space_id = ?`, []any{sp}},
	} {
		plan := e.Plan(t, c.query, c.args...)
		if !strings.Contains(plan, "pages_children") && strings.Contains(c.query, "FROM pages") {
			t.Errorf("no index: %s", plan)
		}
		for _, part := range strings.Split(plan, "; ") {
			if strings.HasPrefix(part, "SCAN ") && !strings.Contains(part, "json_each") || strings.Contains(part, "TEMP B-TREE") {
				t.Errorf("%s: %s", c.query, plan)
			}
		}
	}
}

// FR-87.2, FR-90.2: a page's history and comments read their newest
// Shown and say there are more; ClampShown keeps a count to steps of
// Shown.
func TestShown(t *testing.T) {
	e := newEnv(t)
	sp, _ := e.space("ENG", true)
	p := e.page(sunny, CreatePage{Space: sp, Title: "Notes", Doc: paras("One")})
	e.Do(t, writer.Func(func(tx *writer.Tx) error {
		for n := 2; n <= Shown+5; n++ {
			hidden := any(nil)
			if n == Shown+5 {
				hidden = 1
			}
			if _, err := tx.Exec(`INSERT INTO page_versions (page_id, number, upto, title, doc, reason, created_by, created_at, hidden_at)
				VALUES (?, ?, 1, 'Notes', '{"type":"doc"}', 'save', ?, ?, ?)`, p, n, sunny.ID, n, hidden); err != nil {
				return err
			}
		}
		return nil
	}))
	versions := func(n int, hidden bool) (vs []VersionInfo, more bool) {
		e.View(t, func(tx *sql.Tx) (err error) {
			vs, more, err = Versions(context.Background(), tx, p, n, hidden)
			return err
		})
		return vs, more
	}
	if vs, more := versions(Shown, true); len(vs) != Shown || !more || vs[0].Number != Shown+5 || !vs[0].Hidden {
		t.Errorf("staff: %d, more %v, first %+v", len(vs), more, vs[0])
	}
	if vs, more := versions(Shown, false); len(vs) != Shown || !more || vs[0].Number != Shown+4 {
		t.Errorf("readers: %d, more %v, first %d", len(vs), more, vs[0].Number)
	}
	if vs, more := versions(2*Shown, false); len(vs) != Shown+4 || more || vs[len(vs)-1].Number != 1 {
		t.Errorf("all: %d, more %v", len(vs), more)
	}

	var first, last string
	for i := range Shown + 3 {
		id := e.result(AddComment{By: e.by(viewer), Page: p, Body: paras(fmt.Sprint("Comment ", i))})["id"]
		if i == 0 {
			first = id
		}
		last = id
	}
	e.result(AddComment{By: e.by(member), Page: p, Parent: last, Body: paras("A reply")})
	e.result(AddComment{By: e.by(member), Page: p, Parent: first, Body: paras("An old reply")})
	comments := func(n int) (list []Comment, more bool) {
		e.View(t, func(tx *sql.Tx) (err error) { list, more, err = Comments(context.Background(), tx, p, n); return err })
		return list, more
	}
	list, more := comments(Shown)
	if len(list) != Shown || !more || list[len(list)-1].ID != last || len(list[len(list)-1].Replies) != 1 {
		t.Fatalf("the newest: %d, more %v", len(list), more)
	}
	if !list[0].CreatedAt.Before(list[1].CreatedAt) && list[0].CreatedAt != list[1].CreatedAt {
		t.Errorf("not in the order they came")
	}
	if list, more := comments(2 * Shown); len(list) != Shown+3 || more || list[0].ID != first || len(list[0].Replies) != 1 {
		t.Errorf("all: %d, more %v", len(list), more)
	}
	for in, want := range map[int]int{0: Shown, 1: Shown, Shown + 1: 2 * Shown, 1 << 30: MaxShown} {
		if got := ClampShown(in); got != want {
			t.Errorf("ClampShown(%d) = %d, want %d", in, got, want)
		}
	}
}

// FR-87.2, FR-90.2, NFR-39: the reads of a page's history and comments
// go through indexes.
func TestShownPlans(t *testing.T) {
	e := newEnv(t)
	for _, c := range []struct {
		query string
		args  []any
	}{
		{commentsSQL, []any{"p", 51}},
		{repliesSQL, []any{`["a", "b"]`}},
		{versionsSQL, []any{"p", false, 51}},
	} {
		plan := e.Plan(t, c.query, c.args...)
		for _, part := range strings.Split(plan, "; ") {
			if strings.HasPrefix(part, "SCAN ") && !strings.Contains(part, "json_each") || strings.Contains(part, "TEMP B-TREE") {
				t.Errorf("%s: %s", c.query, plan)
			}
		}
	}
}
