package e2e

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/browsertest"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tabs"
	"github.com/zweiundeins/tickit/internal/tracker"
)

// FR-159.1, FR-159.3, US-170, US-172: a site admin creates and renames a
// category on the admin tab; the projects page shows it as a heading over
// its projects, the others last under "No category", takes a project
// moved into it live, and its filter shows one group and goes into the
// address. CATEGORY_SHOTS names a folder for screenshots.
func TestProjectCategoriesInBrowser(t *testing.T) {
	e, ids := seededDemo(t)
	b := browsertest.Start(t)
	p := staffPage(t, e, b, "ada@example.com", 1280)
	p.Navigate(t, e.URL+"/admin/categories")
	p.Wait(t, `document.getElementById('reconnecting')?.hidden && document.getElementById('cat-name')`, 10*time.Second)
	p.Eval(t, `((i) => (i.value = 'Client', i.dispatchEvent(new Event('input', {bubbles: true})), i.form.querySelector('button[type=submit]').click(), true))(document.getElementById('cat-name'))`, nil)
	p.Wait(t, `document.querySelector('#admin-categories .tk-admin__name')?.textContent === 'Client'`, 5*time.Second)
	p.Eval(t, `(document.querySelector('#admin-categories [data-category][data-name]').click(), true)`, nil)
	p.Wait(t, `document.getElementById('category-edit').open && document.getElementById('cated-name').value === 'Client'`, 5*time.Second)
	p.Eval(t, `((i) => (i.value = 'Clients', i.dispatchEvent(new Event('input', {bubbles: true})), document.querySelector('[form=category-edit-form]').click(), true))(document.getElementById('cated-name'))`, nil)
	p.Wait(t, `!document.getElementById('category-edit').open && document.querySelector('#admin-categories .tk-admin__name')?.textContent === 'Clients'`, 5*time.Second)
	shot := func(name string) {
		if dir := os.Getenv("CATEGORY_SHOTS"); dir != "" {
			p.Screenshot(t, filepath.Join(dir, name+".png"), true)
		}
	}
	time.Sleep(400 * time.Millisecond) // the dialog's backdrop fades
	shot("admin-categories")
	staffAxe(t, p)

	ada := people.Person{ID: ids["ada"], Kind: people.Account, Role: people.Admin, Name: "ada"}
	n := 0
	categorise := func(key string) {
		t.Helper()
		n++
		by := tabs.By{Actor: ada, Op: "cat" + string(rune('a'+n)), At: time.Now()}
		e.Do(t, writer.Func(func(tx *writer.Tx) error {
			c, err := tracker.ProjectCategoryByRef(context.Background(), tx, "clients")
			if err != nil {
				return err
			}
			pr, err := tracker.ProjectByKey(context.Background(), tx, key)
			if err != nil {
				return err
			}
			return tracker.EditProject{By: by, Project: pr.ID, Category: &c.ID}.Apply(tx)
		}))
	}
	categorise("WEB")
	p.Navigate(t, e.URL+"/projects")
	p.Wait(t, `document.getElementById('reconnecting')?.hidden && document.querySelector('.tk-projects__group')`, 10*time.Second)
	var groups [][]string
	groupsJS := `[...document.querySelectorAll('.tk-projects__group')].map((g) => [g.querySelector('h2').firstChild.textContent.trim(), ...[...g.querySelectorAll('.tk-key')].map((k) => k.textContent)])`
	p.Eval(t, groupsJS, &groups)
	if len(groups) != 2 || groups[0][0] != "Clients" || len(groups[0]) != 2 || groups[0][1] != "WEB" || groups[1][0] != "No category" || len(groups[1]) != 3 {
		t.Errorf("the groups %v", groups)
	}
	categorise("OPS") // FR-159.3: live
	p.Wait(t, `[...document.querySelectorAll('.tk-projects__group')][0].querySelectorAll('.tk-key').length === 2`, 5*time.Second)
	staffAxe(t, p)
	shot("projects-grouped")
	p.Eval(t, `((s) => (s.value = s.options[1].value, s.dispatchEvent(new Event('change', {bubbles: true})), true))(document.getElementById('projects-category'))`, nil)
	p.Wait(t, `location.search.startsWith('?category=') && !document.getElementById('pg-none').checkVisibility() && document.querySelector('.tk-projects__group').checkVisibility()`, 5*time.Second)
	p.Navigate(t, e.URL+"/projects?category=none")
	p.Wait(t, `document.getElementById('pg-none')?.checkVisibility() && ![...document.querySelectorAll('.tk-projects__group')][0].checkVisibility()`, 10*time.Second)
	noErrors(t, p)
}
