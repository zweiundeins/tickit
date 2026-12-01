package e2e

import (
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/browsertest"
)

// US-135, DM-07.1, DM-07.4: a moderator hides a page where it is: Hide
// asks for the reason, the page goes to the trash, the tab goes to its
// parent as Move to trash sends it, and the moderation log keeps the
// reason and offers Restore, which brings the page back.
func TestModeratorHidesPage(t *testing.T) {
	e, _ := seededDemo(t)
	var page, parent, title string
	if err := e.DB.R.QueryRow(`SELECT p.id, p.title, q.id FROM pages p JOIN pages q ON q.id = p.parent_id
		WHERE p.state = 'current' AND q.home = 0 AND NOT EXISTS (SELECT 1 FROM pages c WHERE c.parent_id = p.id) ORDER BY p.id LIMIT 1`).Scan(&page, &title, &parent); err != nil {
		t.Fatal(err)
	}
	b := browsertest.Start(t)
	p := staffPage(t, e, b, "mo@example.com", 1280)
	p.Navigate(t, e.URL+"/pages/"+page)
	p.Wait(t, `document.getElementById('reconnecting').hidden && document.querySelector('[commandfor="page-hide"]')`, 5*time.Second)
	p.Eval(t, `(document.querySelector('[commandfor="page-hide"]').click(), true)`, nil)
	p.Wait(t, `document.getElementById('page-hide').open && document.activeElement?.id === 'page-hide-reason'`, 2*time.Second)
	staffAxe(t, p)
	typeKeys(t, p, "Spam")
	p.Eval(t, `(document.querySelector('#page-hide [type=submit]').click(), true)`, nil)
	p.Wait(t, `location.pathname.includes('/pages/`+parent+`') && document.querySelector('.wk-trashed')?.textContent.includes(`+jsQuote(title)+`)`, 5*time.Second)
	var reason string
	if err := e.DB.R.QueryRow(`SELECT reason FROM moderation_log WHERE target_id = ? AND action = 'hide' AND target_kind = 'page'`, page).Scan(&reason); err != nil || reason != "Spam" {
		t.Fatalf("the moderation log: %q, %v", reason, err)
	}

	p.Navigate(t, e.URL+"/moderation")
	restore := `document.querySelector('.tk-modlog__restore[data-id="` + page + `"]')`
	p.Wait(t, `document.getElementById('reconnecting').hidden && `+restore, 5*time.Second)
	p.Wait(t, `document.getElementById('mod-log') && !document.querySelector('[aria-busy=true]')`, 5*time.Second)
	p.Eval(t, `(`+restore+`.click(), true)`, nil)
	p.Wait(t, `!`+restore, 10*time.Second)
	var state string
	if e.DB.R.QueryRow(`SELECT state FROM pages WHERE id = ?`, page).Scan(&state); state != "current" {
		t.Errorf("after Restore in the log the page is %s", state)
	}
	noErrors(t, p)
}
