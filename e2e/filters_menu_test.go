package e2e

import (
	"context"
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/browsertest"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tabs"
	"github.com/zweiundeins/tickit/internal/tracker"
)

// US-58, FR-56.1: the header's Filters opens a menu of the person's
// starred filters and All filters, by keyboard too.
func TestHeaderFiltersMenu(t *testing.T) {
	e, ids := seededDemo(t)
	ada, err := people.Get(context.Background(), e.DB.R, ids["ada"])
	if err != nil {
		t.Fatal(err)
	}
	by := tabs.By{Actor: ada, Op: "f1", At: time.Now()}
	id := tracker.NewID()
	e.Do(t, tracker.SaveFilter{By: by, ID: id, Name: "Open bugs", Filter: tracker.Filter{Types: []tracker.IssueType{tracker.Bug}}})
	e.Do(t, tracker.StarFilter{By: by, Filter: id, Star: true})

	b := browsertest.Start(t)
	p := staffPage(t, e, b, "ada@example.com", 1280)
	p.Navigate(t, e.URL+"/projects")
	p.Wait(t, `document.getElementById('reconnecting').hidden`, 5*time.Second)
	p.Eval(t, `(document.querySelector('[popovertarget="tk-nav-filters"]').focus(), true)`, nil)
	enterKey(t, p)
	p.Wait(t, `document.getElementById('tk-nav-filters').matches(':popover-open') && document.activeElement?.textContent.trim() === 'Open bugs'`, 2*time.Second)
	staffAxe(t, p)
	key(t, p, "ArrowDown")
	p.Wait(t, `document.activeElement?.getAttribute('href') === '/filters'`, 2*time.Second)
	key(t, p, "ArrowUp")
	enterKey(t, p)
	p.Wait(t, `location.pathname === '/issues' && new URLSearchParams(location.search).get('type') === 'bug'`, 5*time.Second)
	noErrors(t, p)
}
