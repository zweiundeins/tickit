package e2e

import (
	"testing"
	"time"

	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/browsertest"
	"github.com/zweiundeins/tickit/internal/wiki"
)

// FR-77: a space's Admin finds Settings in the space's sidebar, renames
// the space, archives it (its pages then say so and offer no Edit), and
// from the archived space's settings unarchives it.
func TestSpaceSettingsArchive(t *testing.T) {
	e, ids := seededDemo(t)
	var space, bea string
	e.DB.R.QueryRow(`SELECT id FROM spaces WHERE key = 'ENG'`).Scan(&space)
	e.DB.R.QueryRow(`SELECT person_id FROM accounts WHERE email = 'bea@example.com'`).Scan(&bea)
	e.Do(t, writer.Func(func(tx *writer.Tx) error {
		return access.SetMember(tx, access.SpaceScope(space), bea, access.Admin, ids["ada"], time.Now())
	}))
	p := staffPage(t, e, browsertest.Start(t), "bea@example.com", 1280)
	p.Navigate(t, e.URL+"/spaces/ENG")
	p.Wait(t, `document.getElementById('reconnecting')?.hidden && document.querySelector('a[href="/spaces/ENG/settings"]') !== null`, 10*time.Second)
	p.Eval(t, `(document.querySelector('a[href="/spaces/ENG/settings"]').click(), true)`, nil)
	p.Wait(t, `location.pathname === '/spaces/ENG/settings' && document.getElementById('reconnecting')?.hidden && document.getElementById('space-settings') !== null`, 10*time.Second)

	p.Eval(t, `(() => { const i = document.getElementById('sd-name'); i.value = 'Engineering handbook'; i.dispatchEvent(new Event('input', {bubbles: true})); i.form.requestSubmit(); return true })()`, nil)
	p.Wait(t, `[...document.querySelectorAll('.tk-settings .tk-outcome')].some(n => n.textContent === 'Saved.')`, 5*time.Second)
	var name string
	e.DB.R.QueryRow(`SELECT name FROM spaces WHERE id = ?`, space).Scan(&name)
	if name != "Engineering handbook" {
		t.Errorf("the name is %q", name)
	}

	p.Eval(t, `(document.querySelector('[data-archived=true]').click(), true)`, nil)
	p.Wait(t, `document.querySelector('[data-archived=false]') !== null && document.getElementById('reconnecting')?.hidden`, 10*time.Second)
	p.Navigate(t, e.URL+"/spaces/ENG")
	p.Wait(t, `document.querySelector('.wk-page .tk-notice')?.textContent.includes('This space is archived') && !document.querySelector('.wk-actions a[href$="/edit"]') && document.querySelector('a[href="/spaces/ENG/settings"]') !== null`, 10*time.Second)

	p.Navigate(t, e.URL+"/spaces/ENG/settings")
	p.Wait(t, `document.getElementById('reconnecting')?.hidden && document.querySelector('[data-archived=false]') !== null`, 10*time.Second)
	p.Eval(t, `(document.querySelector('[data-archived=false]').click(), true)`, nil)
	p.Wait(t, `document.querySelector('[data-archived=true]') !== null`, 10*time.Second)
	var archived bool
	e.DB.R.QueryRow(`SELECT archived FROM scopes WHERE id = ?`, space).Scan(&archived)
	if archived {
		t.Error("the space stayed archived")
	}
	for _, err := range p.Errors() {
		t.Errorf("the page reported: %q", err)
	}
}

// FR-92: the space's Admin saves a page as a template from the page's
// actions, a new child page starts from it, and the space's settings
// rename and delete it.
func TestSpaceTemplateLive(t *testing.T) {
	e, ids := seededDemo(t)
	var space, bea, page string
	e.DB.R.QueryRow(`SELECT id FROM spaces WHERE key = 'ENG'`).Scan(&space)
	e.DB.R.QueryRow(`SELECT person_id FROM accounts WHERE email = 'bea@example.com'`).Scan(&bea)
	e.DB.R.QueryRow(`SELECT id FROM pages WHERE title = 'Deploy to production'`).Scan(&page)
	e.Do(t, writer.Func(func(tx *writer.Tx) error {
		return access.SetMember(tx, access.SpaceScope(space), bea, access.Admin, ids["ada"], time.Now())
	}))
	p := staffPage(t, e, browsertest.Start(t), "bea@example.com", 1280)
	p.Navigate(t, e.URL+wiki.PageURL("ENG", page, "Deploy to production"))
	p.Wait(t, `document.getElementById('reconnecting')?.hidden && document.querySelector('[commandfor=save-template]') !== null`, 10*time.Second)
	p.Eval(t, `(document.querySelector('[commandfor=save-template]').click(), true)`, nil)
	p.Wait(t, `document.getElementById('save-template').open && document.getElementById('template-name').value === 'Deploy to production'`, 5*time.Second)
	p.Eval(t, `(() => { const i = document.getElementById('template-name'); i.value = 'Runbook'; i.dispatchEvent(new Event('input', {bubbles: true})); i.form.requestSubmit(); return true })()`, nil)
	p.Wait(t, `!document.getElementById('save-template').open && [...document.querySelectorAll('.wk-actions .tk-outcome')].some(n => n.textContent === 'Saved as a template of this space.')`, 5*time.Second)

	p.Eval(t, `(document.querySelector('[commandfor=create-page]').click(), true)`, nil)
	p.Wait(t, `document.getElementById('create-page').open && [...document.getElementById('create-template').options].some(o => o.text === "Runbook (this space's)")`, 5*time.Second)
	p.Eval(t, `(() => {
		const s = document.getElementById('create-template'); s.value = [...s.options].find(o => o.text === "Runbook (this space's)").value; s.dispatchEvent(new Event('change', {bubbles: true}));
		const i = document.getElementById('page-new-title'); i.value = 'Deploy the shop'; i.dispatchEvent(new Event('input', {bubbles: true})); i.form.requestSubmit(); return true })()`, nil)
	p.Wait(t, `location.pathname.endsWith('/edit') && document.getElementById('editor')?.view?.state.doc.textContent.includes('production')`, 10*time.Second)

	p.Navigate(t, e.URL+"/spaces/ENG/settings")
	p.Wait(t, `document.getElementById('reconnecting')?.hidden && document.querySelector('#space-settings [data-name=Runbook]') !== null`, 10*time.Second)
	p.Eval(t, `(document.querySelector('#space-settings [data-name=Runbook]').click(), true)`, nil)
	p.Wait(t, `document.getElementById('template-rename').open && document.getElementById('template-new-name').value === 'Runbook'`, 5*time.Second)
	p.Eval(t, `(() => { const i = document.getElementById('template-new-name'); i.value = 'Release runbook'; i.dispatchEvent(new Event('input', {bubbles: true})); i.form.requestSubmit(); return true })()`, nil)
	p.Wait(t, `!document.getElementById('template-rename').open && document.querySelector('#space-settings [data-name="Release runbook"]') !== null`, 5*time.Second)
	p.Eval(t, `(document.querySelector('#space-settings [aria-label="Delete Release runbook"], #space-settings button[data-template]:not([data-name])').click(), true)`, nil)
	p.Wait(t, `document.getElementById('tk-confirm').open`, 5*time.Second)
	p.Eval(t, `(document.querySelector('#tk-confirm [data-confirm]').click(), true)`, nil)
	p.Wait(t, `document.getElementById('space-settings').textContent.includes('No templates of this space')`, 5*time.Second)
	for _, err := range p.Errors() {
		t.Errorf("the page reported: %q", err)
	}
}
