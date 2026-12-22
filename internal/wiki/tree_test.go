package wiki

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"testing"
)

// FR-78.1, TICK-24: a page's tree reads the top level, its ancestors'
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

// TICK-24: the tree's reads go through indexes.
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
