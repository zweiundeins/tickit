package e2e

import (
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/browsertest"
)

// US-79, FR-81: the space's sidebar has Create page, which opens the
// create dialog: at the top level on the space's home and its trash,
// under the page in view elsewhere. At a phone's width too, from the menu.
func TestCreatePageFromSidebar(t *testing.T) {
	e, _ := seededDemo(t)
	var space, page, title string
	e.DB.R.QueryRow(`SELECT id FROM spaces WHERE key = 'ENG'`).Scan(&space)
	e.DB.R.QueryRow(`SELECT id, title FROM pages WHERE title = 'Deploy to production'`).Scan(&page, &title)
	b := browsertest.Start(t)
	p := staffPage(t, e, b, "ada@example.com", 1280)
	create := func(path, under, newTitle string) {
		t.Helper()
		p.Navigate(t, e.URL+path)
		p.Wait(t, `document.getElementById('reconnecting').hidden && document.querySelector('.wk-tree__create button')`, 5*time.Second)
		p.Eval(t, `(document.querySelector('.wk-tree__create button').click(), true)`, nil)
		p.Wait(t, `document.getElementById('create-page').open && document.getElementById('create-page-desc').textContent === `+jsQuote(under), 2*time.Second)
		typeKeys(t, p, newTitle)
		p.Eval(t, `(document.getElementById('create-page-form').requestSubmit(), true)`, nil)
		p.Wait(t, `location.pathname.endsWith('/edit')`, 5*time.Second)
	}
	create("/spaces/ENG", "It goes at the top level of Engineering handbook.", "Top of the space")
	create("/spaces/ENG/trash", "It goes at the top level of Engineering handbook.", "Top from the trash")
	create("/pages/"+page, "It goes under "+title+".", "Under deploy")
	for name, want := range map[string]string{"Top of the space": "", "Top from the trash": "", "Under deploy": page} {
		var parent string
		if err := e.DB.R.QueryRow(`SELECT coalesce(parent_id, '') FROM pages WHERE title = ? AND space_id = ?`, name, space).Scan(&parent); err != nil || parent != want {
			t.Errorf("%s: parent %q, want %q (%v)", name, parent, want, err)
		}
	}
	noErrors(t, p)

	// A phone: the sidebar is in the menu, the dialog in main.
	m := staffPage(t, e, b, "ada@example.com", 390)
	m.Navigate(t, e.URL+"/spaces/ENG")
	m.Wait(t, `document.getElementById('reconnecting').hidden`, 5*time.Second)
	m.Eval(t, `(document.querySelector('.tk-header__menu').click(), true)`, nil)
	m.Wait(t, `document.getElementById('tk-nav').open && document.querySelector('#tk-nav .wk-tree__create button')?.checkVisibility()`, 2*time.Second)
	m.Eval(t, `(document.querySelector('#tk-nav .wk-tree__create button').click(), true)`, nil)
	m.Wait(t, `document.getElementById('create-page').open && document.getElementById('create-page').checkVisibility() && document.activeElement?.id === 'page-new-title'`, 2*time.Second)
	staffAxe(t, m)
	noErrors(t, m)
}
