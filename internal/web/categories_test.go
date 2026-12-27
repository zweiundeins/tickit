package web_test

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/tracker/trackertest"
	"github.com/zweiundeins/tickit/internal/web/webtest"
)

// FR-159.1: a site admin creates, renames and deletes categories on the
// admin page's tab, live; a name taken in any case is refused beside its
// field; others get 403.
func TestAdminCategories(t *testing.T) {
	e, _ := boardEnv(t, 2)
	guest := webtest.Client(t)
	if code, _ := webtest.Get(t, guest, e.URL+"/admin/categories"); code != http.StatusForbidden {
		t.Errorf("a guest's categories tab: %d", code)
	}
	if code, _ := webtest.Post(t, guest, e.URL+"/cmd/admin/categories/create", `{"tab":"t","op":"o1","name":"Mine"}`); code != http.StatusForbidden {
		t.Errorf("a guest's create: %d", code)
	}
	e.Account(t, "ada@example.com", "correct horse battery", people.Admin)
	c := webtest.Client(t)
	e.Login(t, c, "ada@example.com", "correct horse battery")
	code, page := webtest.Get(t, c, e.URL+"/admin/categories")
	if code != http.StatusOK || !strings.Contains(page, "No categories yet") || !strings.Contains(page, `href="/admin/categories"`) {
		t.Fatalf("the tab: %d", code)
	}
	events := webtest.Listen(t, c, e.URL+"/stream?tab=tab1&v=admin-categories:", nil)
	webtest.Next(t, events, `id="admin-categories"`)
	post := func(path, body string) {
		t.Helper()
		if code, msg := webtest.Post(t, c, e.URL+path, body); code != http.StatusNoContent {
			t.Fatalf("%s: %d %s", path, code, msg)
		}
	}
	post("/cmd/admin/categories/create", `{"tab":"tab1","op":"op1","name":"acme","description":"The agency"}`)
	if f := webtest.Next(t, events, `>acme</td>`); !strings.Contains(f, `aria-label="Edit acme"`) { // FR-159.1: the name and the description
		t.Errorf("the edit button is not named Edit:\n%s", f)
	} else if strings.Contains(f, `href="/projects?category=`) { // FR-159.3: an empty category's 0 leads nowhere
		t.Errorf("the 0 of an empty category links:\n%s", f)
	}
	post("/cmd/admin/categories/create", `{"tab":"tab1","op":"op2","name":"ACME"}`)
	webtest.Next(t, events, `"op2":{"ok":false,"msg":"A category named \"acme\" exists.","field":"name"}`)
	var id string
	if err := e.DB.R.QueryRow(`SELECT id FROM project_categories`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	post("/cmd/admin/categories/edit", `{"tab":"tab1","op":"op3","category":"`+id+`","name":"Acme","description":""}`)
	webtest.Next(t, events, `>Acme</td>`)
	post("/cmd/admin/categories/delete", `{"tab":"tab1","op":"op4","category":"`+id+`"}`)
	webtest.Next(t, events, "No categories yet")
}

// FR-159.2, FR-159.3: a project's Admin sets its category in the details;
// the projects page groups by category with the uncategorised last, a
// change reaches an open list, and ?category= opens it filtered.
func TestProjectsByCategory(t *testing.T) {
	e, _ := boardEnv(t, 2)
	trackertest.Board(t, e.W, "APP", 1)
	e.Account(t, "ada@example.com", "correct horse battery", people.Admin)
	c := webtest.Client(t)
	e.Login(t, c, "ada@example.com", "correct horse battery")
	if _, page := webtest.Get(t, c, e.URL+"/projects"); strings.Contains(page, "projects-category") || strings.Contains(page, "No category") {
		t.Error("a site without categories shows the filter or a group")
	}
	webtest.Post(t, c, e.URL+"/cmd/admin/categories/create", `{"tab":"tab1","op":"op1","name":"acme"}`)
	var id string
	if err := e.DB.R.QueryRow(`SELECT id FROM project_categories`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, page := webtest.Get(t, c, e.URL+"/projects/WEB/settings"); !strings.Contains(page, `id="pd-category"`) || !strings.Contains(page, `category: &#34;&#34;`) {
		t.Error("the details have no category")
	}
	events := webtest.Listen(t, c, e.URL+"/stream?tab=tab1&v=projects:", nil)
	webtest.Next(t, events, `id="projects-list"`)
	if code, msg := webtest.Post(t, c, e.URL+"/cmd/projects/edit", `{"tab":"tab1","op":"op2","project":"WEB","name":"Website","description":"","lead":"","category":"`+id+`"}`); code != http.StatusNoContent {
		t.Fatalf("edit: %d %s", code, msg)
	}
	frame := webtest.Next(t, events, `id="pg-`+id+`"`)
	if order := regexp.MustCompile(`id="pg-([^"]+)"`).FindAllStringSubmatch(frame, -1); len(order) != 2 || order[0][1] != id || order[1][1] != "none" {
		t.Errorf("the groups %v", order)
	}
	if i, n, j := strings.Index(frame, ">WEB</span>"), strings.Index(frame, "No category"), strings.Index(frame, ">APP</span>"); i < 0 || n < i || j < n {
		t.Errorf("WEB is not under acme before APP under No category")
	}
	if p, _ := tracker.ProjectByKey(t.Context(), e.DB.R, "WEB"); p.Category != id {
		t.Errorf("WEB's category %q", p.Category)
	}
	_, page := webtest.Get(t, c, e.URL+"/projects?category="+id)
	if !strings.Contains(page, `_pcat: &#34;`+id+`&#34;`) || !strings.Contains(page, `<option value="`+id+`" selected`) {
		t.Errorf("?category= does not choose the filter")
	}
	if _, page := webtest.Get(t, c, e.URL+"/projects?category=nope"); !strings.Contains(page, `_pcat: &#34;&#34;`) {
		t.Errorf("an unknown category filters")
	}
	missing := tracker.NewID()
	webtest.Post(t, c, e.URL+"/cmd/projects/edit", `{"tab":"tab1","op":"op3","project":"WEB","name":"Website","description":"","lead":"","category":"`+missing+`"}`)
	webtest.Next(t, events, `"op3":{"ok":false,"msg":"That category does not exist.","field":"category"}`)
}
