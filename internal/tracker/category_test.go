package tracker

import (
	"errors"
	"testing"

	"github.com/zweiundeins/tickit/internal/access"
)

// FR-159.1: a site admin creates, renames and deletes categories; names
// have 1 to 50 characters and are unique in any case; nobody else may.
func TestProjectCategories(t *testing.T) {
	e := newEnv(t)
	moxi := e.result(CreateProjectCategory{By: e.by(siteAdmin), Name: " moxi ", Description: "The agency's clients"})["id"]
	e.result(CreateProjectCategory{By: e.by(siteAdmin), Name: "zwei und eins"})
	list, err := ProjectCategories(ctx, e.DB.R)
	if err != nil || len(list) != 2 || list[0].Name != "moxi" || list[0].Description != "The agency's clients" || list[1].Name != "zwei und eins" {
		t.Fatalf("categories %+v %v", list, err)
	}
	for _, c := range []struct {
		cmd CreateProjectCategory
		msg string
	}{
		{CreateProjectCategory{Name: "MOXI"}, `A category named "moxi" exists.`},
		{CreateProjectCategory{Name: " "}, "A category's name has 1 to 50 characters."},
		{CreateProjectCategory{Name: string(make([]rune, 51))}, "A category's name has 1 to 50 characters."},
		{CreateProjectCategory{Name: "Ok", Description: string(make([]byte, 501))}, "A category's description has at most 500 characters."},
	} {
		c.cmd.By = e.by(siteAdmin)
		if err := e.do(c.cmd); err == nil || refusal(t, err) != c.msg {
			t.Errorf("%+v: %v, want %q", c.cmd, err, c.msg)
		}
	}
	for _, cmd := range []func() error{
		func() error { return e.do(CreateProjectCategory{By: e.by(admin), Name: "Mine"}) },
		func() error { return e.do(CreateProjectCategory{By: e.by(moderator), Name: "Mine"}) },
		func() error { n := "x"; return e.do(EditProjectCategory{By: e.by(admin), Category: moxi, Name: &n}) },
		func() error { return e.do(DeleteProjectCategory{By: e.by(moderator), Category: moxi}) },
	} {
		var d *access.Denial
		if err := cmd(); !errors.As(err, &d) {
			t.Errorf("a person without the site admin's right: %v", err)
		}
	}
	name, desc := "Moxi", ""
	e.must(EditProjectCategory{By: e.by(siteAdmin), Category: moxi, Name: &name, Description: &desc})
	if c, err := ProjectCategoryByRef(ctx, e.DB.R, "MOXI"); err != nil || c.ID != moxi || c.Name != "Moxi" || c.Description != "" {
		t.Errorf("renamed %+v %v", c, err)
	}
	taken := "Zwei und Eins"
	if err := e.do(EditProjectCategory{By: e.by(siteAdmin), Category: moxi, Name: &taken}); err == nil || refusal(t, err) != `A category named "zwei und eins" exists.` {
		t.Errorf("a rename to a taken name: %v", err)
	}
	if _, err := ProjectCategoryByRef(ctx, e.DB.R, "nope"); !errors.Is(err, access.ErrNotFound) {
		t.Errorf("an unknown category: %v", err)
	}
}

// FR-159.2: a project has at most one category, set at creation or by its
// Admin or a site admin, and refused when it does not exist; deleting a
// category leaves its projects uncategorised through their streams.
func TestProjectCategory(t *testing.T) {
	e := newEnv(t)
	moxi := e.result(CreateProjectCategory{By: e.by(siteAdmin), Name: "moxi"})["id"]
	personal := e.result(CreateProjectCategory{By: e.by(siteAdmin), Name: "personal"})["id"]
	bbz := e.result(CreateProject{By: e.by(admin), Key: "BBZ", Name: "moxi: bbz", Category: moxi})["id"]
	if err := e.do(CreateProject{By: e.by(admin), Key: "BAD", Name: "Bad", Category: NewID()}); err == nil || refusal(t, err) != "That category does not exist." {
		t.Errorf("a missing category at creation: %v", err)
	}
	web := e.project("WEB", false)
	e.must(EditProject{By: e.by(admin), Project: web, Category: &personal})
	e.must(EditProject{By: e.by(siteAdmin), Project: web, Category: &moxi})
	var d *access.Denial
	if err := e.do(EditProject{By: e.by(member), Project: web, Category: &personal}); !errors.As(err, &d) {
		t.Errorf("a member set the category: %v", err)
	}
	missing := NewID()
	if err := e.do(EditProject{By: e.by(admin), Project: web, Category: &missing}); err == nil || refusal(t, err) != "That category does not exist." {
		t.Errorf("a missing category: %v", err)
	}
	p, err := ProjectByID(ctx, e.DB.R, web)
	if err != nil || p.Category != moxi || p.CategoryName != "moxi" {
		t.Fatalf("the project's category %q %q %v", p.Category, p.CategoryName, err)
	}
	if list, _ := ProjectCategories(ctx, e.DB.R); list[0].Projects != 2 || list[1].Projects != 0 {
		t.Errorf("counts %+v", list)
	}
	e.must(DeleteProjectCategory{By: e.by(siteAdmin), Category: moxi})
	for _, id := range []string{web, bbz} {
		if p, _ := ProjectByID(ctx, e.DB.R, id); p.Category != "" || p.CategoryName != "" {
			t.Errorf("%s keeps the deleted category %q", p.Key, p.Category)
		}
		if got := e.row(`SELECT data FROM lith_events WHERE stream = 'project' AND stream_id = ? AND type = 'project.edited' ORDER BY position DESC LIMIT 1`, id); got != `{"category":""}` {
			t.Errorf("the last edit of %s: %s", id, got)
		}
	}
	if n := e.row(`SELECT count(*) FROM project_categories`); n != "1" {
		t.Errorf("%s categories left", n)
	}
	if err := e.do(DeleteProjectCategory{By: e.by(siteAdmin), Category: moxi}); !errors.Is(err, access.ErrNotFound) {
		t.Errorf("deleting it again: %v", err)
	}
}
