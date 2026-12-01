package web_test

import (
	"context"
	"database/sql"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/web/webtest"
	"github.com/zweiundeins/tickit/internal/wiki"
)

// FR-77: a space's Admin edits its name and description, manages its
// members as a project's (FR-05) and archives it; an archived space is
// read-only, and its Admin still reaches its settings and unarchives it.
func TestSpaceSettings(t *testing.T) {
	e := startWiki(t)
	admin, other := webtest.Client(t), webtest.Client(t)
	webtest.Get(t, admin, e.URL+"/")
	webtest.Get(t, other, e.URL+"/")
	space, home := wikiSpace(t, e, admin, "ENG")
	events := webtest.Listen(t, admin, e.URL+"/stream?tab=tab1&v=spacesettings:ENG", nil)
	webtest.Listen(t, other, e.URL+"/stream?tab=tab2", nil)

	if code, page := webtest.Get(t, admin, e.URL+"/spaces/ENG/settings"); code != http.StatusOK || !strings.Contains(page, `id="space-settings"`) || !strings.Contains(page, `href="/spaces/ENG/settings"`) {
		t.Fatalf("the admin's settings: %d", code)
	}
	if code, page := webtest.Get(t, other, e.URL+"/spaces/ENG/settings"); code != http.StatusForbidden || strings.Contains(page, `href="/spaces/ENG/settings"`) {
		t.Errorf("a member's settings: %d", code)
	}
	if code, _ := act(t, e, other, "/cmd/spaces/edit", "tab2", map[string]any{"space": "ENG", "name": "Mine"}); code != http.StatusForbidden {
		t.Errorf("a member's edit: %d", code)
	}

	if code, _ := act(t, e, admin, "/cmd/spaces/edit", "tab1", map[string]any{"space": "ENG", "name": "Engineering", "description": "How we build", "op": "ed1"}); code != http.StatusNoContent {
		t.Fatalf("edit: %d", code)
	}
	webtest.Next(t, events, `"ed1":{"ok":true`)
	sp := spaceOf(t, e, "ENG")
	if sp.Name != "Engineering" || sp.Description != "How we build" {
		t.Errorf("edited: %+v", sp)
	}

	// Members, as a project's: added with a role, which shows in the open
	// settings; the last Admin keeps the role.
	o := guestOf(t, e, other)
	act(t, e, other, "/cmd/pages/watch", "tab2", map[string]any{"page": home, "watch": true}) // the guest's row
	if code, _ := act(t, e, admin, "/cmd/spaces/member", "tab1", map[string]any{"space": "ENG", "person": o.ID, "role": "viewer", "op": "m1"}); code != http.StatusNoContent {
		t.Fatalf("add a member: %d", code)
	}
	webtest.Next(t, events, `Role of `+o.Name)
	if r, _ := access.RoleOf(context.Background(), e.DB.R, o.ID, access.SpaceScope(space)); r != access.Viewer {
		t.Errorf("the role is %q", r)
	}
	a := guestOf(t, e, admin)
	act(t, e, admin, "/cmd/spaces/member", "tab1", map[string]any{"space": "ENG", "person": a.ID, "role": "member", "op": "m2"})
	webtest.Next(t, events, `"m2":{"ok":false,"msg":"Every space needs an admin: make someone else admin first."`)
	if code, _ := act(t, e, admin, "/cmd/spaces/member/remove", "tab1", map[string]any{"space": "ENG", "person": o.ID, "op": "m3"}); code != http.StatusNoContent {
		t.Fatalf("remove a member: %d", code)
	}
	webtest.Next(t, events, `"m3":{"ok":true`)

	// The archive: read-only for everyone, its settings still the admin's,
	// its templates' Rename and Delete gone.
	act(t, e, admin, "/cmd/pages/template", "tab1", map[string]any{"page": home, "name": "Kept", "op": "t1"})
	webtest.Next(t, events, `Rename Kept`)
	if code, _ := act(t, e, admin, "/cmd/spaces/archive", "tab1", map[string]any{"space": "ENG", "archived": true, "op": "a1"}); code != http.StatusNoContent {
		t.Fatalf("archive: %d", code)
	}
	webtest.Next(t, events, `"a1":{"ok":true`)
	if code, _ := act(t, e, other, "/cmd/pages/create", "tab2", map[string]any{"space": space, "parent": home, "title": "Late"}); code != http.StatusForbidden {
		t.Errorf("a page in an archived space: %d", code)
	}
	if code, _ := act(t, e, admin, "/cmd/spaces/edit", "tab1", map[string]any{"space": "ENG", "name": "Renamed", "op": "ed2"}); code != http.StatusForbidden {
		t.Errorf("an archived space's edit: %d", code)
	}
	webtest.Next(t, events, `"ed2":{"ok":false,"msg":"This space is archived."`)
	if code, page := webtest.Get(t, admin, e.URL+"/spaces/ENG/settings"); code != http.StatusOK || !strings.Contains(page, "Unarchive") || strings.Contains(page, "Rename Kept") || !strings.Contains(page, "Kept") {
		t.Errorf("an archived space's settings: %d", code)
	}
	if code, page := webtest.Get(t, other, e.URL+"/spaces/ENG"); code != http.StatusOK || !strings.Contains(page, "This space is archived") || strings.Contains(page, "Create child page") ||
		strings.Contains(page, "wk-tree__create") || strings.Contains(page, `id="create-page"`) { // US-79: no Create page in an archived space
		t.Errorf("an archived space's page: %d", code)
	}
	if code, _ := act(t, e, admin, "/cmd/spaces/archive", "tab1", map[string]any{"space": "ENG", "archived": false, "op": "a2"}); code != http.StatusNoContent {
		t.Fatalf("unarchive: %d", code)
	}
	webtest.Next(t, events, `"a2":{"ok":true`)
	if code, _ := act(t, e, other, "/cmd/pages/create", "tab2", map[string]any{"space": space, "parent": home, "title": "Again"}); code != http.StatusOK {
		t.Errorf("a page after the unarchive: %d", code)
	}
}

func spaceOf(t *testing.T, e *webtest.Env, key string) wiki.Space {
	t.Helper()
	var sp wiki.Space
	e.DB.View(context.Background(), func(tx *sql.Tx) (err error) {
		sp, err = wiki.SpaceByKey(context.Background(), tx, key)
		return err
	})
	return sp
}

// FR-92: creating a page offers the seeded templates and the space's own;
// the space's Admin saves a page as a template, which the settings list,
// and a page made from it starts with its text. A template of another
// space is not offered or taken.
func TestPageTemplates(t *testing.T) {
	e := startWiki(t)
	admin, other := webtest.Client(t), webtest.Client(t)
	webtest.Get(t, admin, e.URL+"/")
	webtest.Get(t, other, e.URL+"/")
	space, home := wikiSpace(t, e, admin, "ENG")
	ops, opsHome := wikiSpace(t, e, other, "OPS")
	page := wikiPage(t, e, admin, space, home, "Weekly sync")
	events := webtest.Listen(t, admin, e.URL+"/stream?tab=tab1&v=spacesettings:ENG", nil)
	webtest.Listen(t, other, e.URL+"/stream?tab=tab2", nil)
	url := wiki.PageURL("ENG", page, "Weekly sync")

	_, view := webtest.Get(t, admin, e.URL+url)
	for _, seeded := range []string{"Meeting notes", "Decision log", "How-to", "Retrospective", "Product requirements"} {
		if !strings.Contains(view, `<option value="`+seeded+`"`) {
			t.Errorf("the create dialog lacks %q", seeded)
		}
	}
	if !strings.Contains(view, `id="save-template"`) {
		t.Error("the Admin has no Save as template")
	}
	if _, v := webtest.Get(t, other, e.URL+url); strings.Contains(v, `id="save-template"`) {
		t.Error("a Member is offered Save as template")
	}
	if code, _ := act(t, e, other, "/cmd/pages/template", "tab2", map[string]any{"page": page, "name": "Mine"}); code != http.StatusForbidden {
		t.Errorf("a Member's save: %d", code)
	}
	if code, _ := act(t, e, admin, "/cmd/pages/template", "tab1", map[string]any{"page": page, "name": "Sync notes", "op": "tp1"}); code != http.StatusNoContent {
		t.Fatalf("save: %d", code)
	}
	webtest.Next(t, events, `Sync notes`)
	var id string
	e.DB.R.QueryRow(`SELECT id FROM space_templates WHERE space_id = ?`, space).Scan(&id)
	if _, v := webtest.Get(t, other, e.URL+url); !strings.Contains(v, `<option value="space:`+id+`">Sync notes (this space&#39;s)</option>`) {
		t.Error("the create dialog does not offer the space's template")
	}
	code, body := act(t, e, other, "/cmd/pages/create", "tab2", map[string]any{"space": space, "parent": home, "title": "Sync 2", "template": "space:" + id})
	m := regexp.MustCompile(`"_goto":"/pages/([^/]+)/edit"`).FindStringSubmatch(body)
	if code != http.StatusOK || m == nil {
		t.Fatalf("a page from the template: %d %s", code, body)
	}
	if _, v := webtest.Get(t, other, e.URL+wiki.PageURL("ENG", m[1], "Sync 2")); !strings.Contains(v, "Attendees") {
		t.Error("the page from the space's template lacks its text")
	}
	if code, _ := act(t, e, other, "/cmd/pages/create", "tab2", map[string]any{"space": ops, "parent": opsHome, "title": "Borrowed", "template": "space:" + id}); code != http.StatusNotFound {
		t.Errorf("another space's template: %d", code)
	}
	if code, _ := act(t, e, admin, "/cmd/spaces/template/rename", "tab1", map[string]any{"template": id, "name": "Sync", "op": "tp2"}); code != http.StatusNoContent {
		t.Errorf("rename: %d", code)
	}
	webtest.Next(t, events, `data-name="Sync"`)
	if code, _ := act(t, e, admin, "/cmd/spaces/template/delete", "tab1", map[string]any{"template": id, "op": "tp3"}); code != http.StatusNoContent {
		t.Errorf("delete: %d", code)
	}
	webtest.Next(t, events, `No templates of this space`)
}
