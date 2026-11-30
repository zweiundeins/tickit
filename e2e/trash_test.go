package e2e

import (
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/browsertest"
)

// FR-94.1: the tab that moves a page to the trash goes to its parent and
// says so there, with the focus on the notice and a way to the trash;
// a reload no longer shows it.
func TestTrashPageOutcome(t *testing.T) {
	e, _ := seededDemo(t)
	var page, parent, parentTitle, title string
	if err := e.DB.R.QueryRow(`SELECT p.id, p.title, q.id, q.title FROM pages p JOIN pages q ON q.id = p.parent_id
		WHERE p.state = 'current' AND q.home = 0 AND NOT EXISTS (SELECT 1 FROM pages c WHERE c.parent_id = p.id) LIMIT 1`).Scan(&page, &title, &parent, &parentTitle); err != nil {
		t.Fatal(err)
	}
	b := browsertest.Start(t)
	p := staffPage(t, e, b, "ada@example.com", 1280)
	p.Navigate(t, e.URL+"/pages/"+page)
	p.Eval(t, `(window.trashButton = () => [...document.querySelectorAll('.wk-actions button')].find((b) => b.textContent.trim() === 'Move to trash'), true)`, nil)
	p.Wait(t, `document.getElementById('reconnecting').hidden && trashButton()`, 5*time.Second)
	p.Eval(t, `(trashButton().click(), true)`, nil)
	p.Wait(t, `document.getElementById('tk-confirm').open`, 2*time.Second)
	p.Eval(t, `(document.querySelector('#tk-confirm [data-confirm]').click(), true)`, nil)
	p.Wait(t, `location.pathname.includes('/pages/`+parent+`') && document.querySelector('.wk-trashed')?.textContent.includes(`+jsQuote(title)+`)`, 5*time.Second)
	var got struct {
		Focused bool
		Trash   string
		Search  string
		Heading string
	}
	p.Eval(t, `({Focused: document.activeElement === document.querySelector('.wk-trashed'), Trash: document.querySelector('.wk-trashed a')?.getAttribute('href') ?? '', Search: location.search, Heading: document.querySelector('h1.wk-title').textContent})`, &got)
	if !got.Focused || got.Search != "" || got.Heading != parentTitle {
		t.Errorf("after the trash: %+v", got)
	}
	if got.Trash == "" || got.Trash[len(got.Trash)-6:] != "/trash" {
		t.Errorf("the notice leads to %q, not to the trash", got.Trash)
	}
	p.Navigate(t, e.URL+"/pages/"+parent)
	p.Wait(t, `document.getElementById('reconnecting').hidden && !document.querySelector('.wk-trashed')`, 5*time.Second)
	noErrors(t, p)
}
