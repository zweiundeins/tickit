package e2e

import (
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tabs"
	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/web/webtest"
)

// FR-157.7, US-179: once an issue of the project has a session, the issue
// page shows the field; it edits in place, a malformed one is refused
// beside it, and another open page shows the new one in the next frame.
func TestSessionInBrowser(t *testing.T) {
	e := webtest.Start(t)
	d := issueData(t, e)
	e.Do(t, tracker.SetSession{By: tabs.By{Actor: people.Seeded[0], Op: "ses1", At: time.Now()}, Issue: d.bug, Seen: tracker.AnyVersion, Session: "libretto"})
	a := openIssue(t, e, 1280, 900)
	b := openIssue(t, e, 1280, 900)
	src := `document.getElementById('issue-src-session')?.textContent`
	a.Wait(t, src+` === ''`, 3*time.Second)
	edit := func(v string) {
		t.Helper()
		a.Eval(t, `(document.querySelector('#issue-side button[data-act=edit][data-field=session]').click(), true)`, nil)
		a.Wait(t, `document.activeElement?.id === 'issue-edit-session'`, 2*time.Second)
		a.Eval(t, `((i) => { i.value = `+jsQuote(v)+`; i.dispatchEvent(new Event('input', {bubbles: true})); i.dispatchEvent(new KeyboardEvent('keydown', {key: 'Enter', bubbles: true})); return true })(document.getElementById('issue-edit-session'))`, nil)
	}
	edit("with space")
	refused := `[...document.querySelectorAll('#issue .tk-outcome[data-kind=refused]')].find(n => !n.closest('[hidden]'))`
	a.Wait(t, refused+`?.textContent.includes('A session has 1 to 64 letters')`, 3*time.Second)
	a.Eval(t, `(document.getElementById('issue-edit-session').dispatchEvent(new KeyboardEvent('keydown', {key: 'Escape', bubbles: true})), true)`, nil)
	edit("tickit")
	a.Wait(t, src+` === 'tickit'`, 3*time.Second)
	b.Wait(t, src+` === 'tickit' && document.querySelector('#issue-side button[data-field=session]').textContent.includes('tickit')`, 3*time.Second)
	noErrors(t, a, b)
}
