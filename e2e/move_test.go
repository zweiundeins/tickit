package e2e

import (
	"testing"
	"time"

	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/browsertest"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tabs"
	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/web/webtest"
)

// FR-29: "Move to project…" in the issue's menu opens a dialog; into a
// workflow without the issue's status it asks for a status of the
// target's (FR-29.2), and a move without one is refused beside it; the
// move opens the issue at its new key, and its old key opens it too
// (FR-29.1).
func TestMoveIssueToProject(t *testing.T) {
	e := webtest.Start(t)
	d := issueData(t, e)
	ada := people.Seeded[0]
	by := func(op string) tabs.By { return tabs.By{Actor: ada, Op: op, At: time.Now().Add(-time.Minute)} }
	qa := tracker.NewID()
	e.Do(t, tracker.CreateProject{By: by("qa"), ID: qa, Key: "QA", Name: "Quality", Open: true})
	e.Do(t, tracker.RemoveStatus{By: by("qa-rm"), Project: qa, Status: tracker.StatusInReview, MoveTo: tracker.StatusToDo})
	e.Do(t, tracker.SetStatus{By: by("rev"), Issue: d.bug, Seen: 1 << 40, Status: tracker.StatusInReview})

	p := browsertest.Start(t).NewPage(t, 1280, 900)
	p.Navigate(t, e.URL+"/WEB-3")
	p.Wait(t, `document.querySelectorAll('#issue-presence-slot li[data-who]').length > 0`, 5*time.Second)
	// Only a project's Admin moves its issues out (F17).
	var guest string
	p.Eval(t, `document.querySelector('#issue-presence-slot li[data-who]').dataset.who`, &guest)
	e.Do(t, writer.Func(func(tx *writer.Tx) error {
		return access.SetMember(tx, access.ProjectScope(d.project), guest, access.Admin, ada.ID, time.Now())
	}))
	p.Navigate(t, e.URL+"/WEB-3")
	p.Wait(t, `document.querySelectorAll('#issue-presence-slot li[data-who]').length > 0`, 5*time.Second)
	p.Eval(t, `(document.querySelector('[popovertarget=issue-more]').click(), true)`, nil)
	p.Wait(t, `document.getElementById('issue-more').matches(':popover-open') && document.querySelector('[data-move]').checkVisibility()`, 2*time.Second)
	p.Eval(t, `(document.querySelector('[data-move]').click(), true)`, nil)
	p.Wait(t, `document.getElementById('issue-move').open`, 2*time.Second)

	status := `document.querySelector('#issue-move [data-key=QA].tk-field')`
	p.Eval(t, `(() => { const s = document.getElementById('issue-move-project'); s.value = 'QA'; s.dispatchEvent(new Event('change', {bubbles: true})); return true })()`, nil)
	p.Wait(t, `!`+status+`.hidden`, 2*time.Second)
	p.Eval(t, `(document.querySelector('#issue-move button[type=submit]').click(), true)`, nil)
	p.Wait(t, `[...document.querySelectorAll('#issue-move .tk-outcome')].some(n => !n.closest('[hidden]') && n.textContent.includes("Pick a status of Quality's workflow."))`, 3*time.Second)

	p.Eval(t, `(() => { const s = document.getElementById('issue-move-status-QA'); s.value = 'inprogress'; s.dispatchEvent(new Event('change', {bubbles: true})); return true })()`, nil)
	p.Eval(t, `(document.querySelector('#issue-move button[type=submit]').click(), true)`, nil)
	p.Wait(t, `location.pathname === '/QA-1' && document.getElementById('issue-main')?.dataset.key === 'QA-1'`, 5*time.Second)
	p.Wait(t, statusIs+`'In Progress'`, 3*time.Second)

	p.Navigate(t, e.URL+"/WEB-3")
	p.Wait(t, `location.pathname === '/QA-1'`, 3*time.Second)
	if errs := p.Errors(); len(errs) > 0 {
		t.Errorf("the page reported: %q", errs)
	}
}
