package e2e

import (
	"strings"
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/browsertest"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tabs"
	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/web/webtest"
)

// FR-15 (US-14): Edit puts the focus in the description's text.
func TestDescriptionEditFocus(t *testing.T) {
	e := webtest.Start(t)
	issueData(t, e)
	p := openIssue(t, e, 1280, 900)
	p.Call(t, "Emulation.setFocusEmulationEnabled", map[string]any{"enabled": true})
	p.Eval(t, `(document.querySelector('#issue-desc [data-act="desc-edit"]').click(), true)`, nil)
	p.Wait(t, `!!document.activeElement?.closest('.ProseMirror')`, 10*time.Second)
	noErrors(t, p)
}

// FR-24 (US-24): the components menu stays open after a pick, so two
// components take one trip; the pick shows checked.
func TestComponentsMenuStaysOpen(t *testing.T) {
	e := webtest.Start(t)
	issueData(t, e)
	p := openIssue(t, e, 1280, 900)
	p.Eval(t, `(document.querySelector('[popovertarget=issue-components]').click(), true)`, nil)
	p.Wait(t, `document.getElementById('issue-components').matches(':popover-open')`, 2*time.Second)
	p.Eval(t, `([...document.querySelectorAll('#issue-components .tk-menu__item')].find((b) => b.textContent.trim() === 'Search').click(), true)`, nil)
	p.Wait(t, `[...document.querySelectorAll('#issue-components .tk-menu__item')].find((b) => b.textContent.trim() === 'Search').getAttribute('aria-pressed') === 'true'`, 5*time.Second)
	p.Wait(t, `document.getElementById('issue-components').matches(':popover-open')`, time.Second)
	noErrors(t, p)
}

// FR-28, FR-68 (US-28, US-70, US-72): an issue deleted while a page shows
// it turns its controls read-only there; its Activity is newest first,
// as its History, and names lead to the person's page.
func TestIssueDeletedAndActivity(t *testing.T) {
	e := webtest.Start(t)
	d := issueData(t, e)
	p := openIssue(t, e, 1280, 900)
	p.Eval(t, `(document.querySelector('.tk-issue__tabs').shadowRoot.querySelectorAll('[role=tab]')[2].click(), true)`, nil)
	var order bool
	p.Wait(t, `document.querySelectorAll('#issue-activity time').length > 2`, 3*time.Second)
	p.Eval(t, `((ts) => ts.every((t, i) => i === 0 || ts[i - 1] >= t))([...document.querySelectorAll('#issue-activity .tk-feed__item > .tk-feed__text time')].map((t) => t.getAttribute('datetime')))`, &order)
	if !order {
		t.Error("the Activity tab is not newest first")
	}
	var href string
	p.Eval(t, `document.querySelector('#issue-activity a.tk-who')?.getAttribute('href') || ''`, &href)
	if len(href) < len("/people/x") || href[:8] != "/people/" {
		t.Errorf("a name in the activity links %q", href)
	}

	p.Navigate(t, e.URL+"/WEB-3")
	p.Wait(t, `document.querySelectorAll('#issue-presence-slot li[data-who]').length > 0 && !document.querySelector('#issue-label').disabled`, 5*time.Second)
	e.Do(t, tracker.DeleteIssue{By: tabs.By{Actor: people.Seeded[0], Op: "del", At: time.Now()}, Issue: d.bug})
	p.Wait(t, `document.querySelector('#issue-main .tk-notice')?.textContent.includes('This issue was deleted')`, 5*time.Second)
	p.Wait(t, `document.querySelector('#issue-main button[data-field=summary][data-act=edit]').disabled && document.querySelector('#issue-label').disabled`, 3*time.Second)
	noErrors(t, p)
}

// FR-46.1 (US-48): completing the active sprint says on the board what
// became of it and of its open issues.
func TestCompleteSprintSays(t *testing.T) {
	e := webtest.Start(t)
	d := issueData(t, e)
	by := func(op string) tabs.By { return tabs.By{Actor: people.Seeded[0], Op: op, At: time.Now()} }
	sprint := tracker.NewID()
	e.Do(t, tracker.CreateSprint{By: by("s1"), Project: d.project, ID: sprint, Name: "Sprint 8"})
	e.Do(t, tracker.SetSprint{By: by("s2"), Issue: d.bug, Sprint: sprint})
	e.Do(t, tracker.StartSprint{By: by("s3"), Project: d.project, Sprint: sprint})
	p := boardPage(t, browsertest.Start(t), e.URL+"/projects/WEB/board", 1280, 900)
	p.Eval(t, `(document.querySelector('[commandfor=complete-sprint]').click(), true)`, nil)
	p.Wait(t, `document.getElementById('complete-sprint').open`, 2*time.Second)
	p.Eval(t, `(document.querySelector('#complete-sprint .tk-btn--primary').click(), true)`, nil)
	p.Wait(t, `!document.getElementById('complete-sprint').open && [...document.querySelectorAll('.tk-outcome[data-kind=ok]')].some((o) => o.textContent === 'Sprint 8 is complete. Its open issue went to the backlog.')`, 5*time.Second)
	noErrors(t, p)
}

// FR-10 (US-08, UI review: Fields, Create issue dialog): Enter in the
// summary creates the issue, as the hint under it says; the assignee's
// "(optional)" reads as a field's, and the description's hint is words.
func TestCreateIssueEnter(t *testing.T) {
	e := webtest.Start(t)
	issueData(t, e)
	p := boardPage(t, browsertest.Start(t), e.URL+"/projects/WEB/board", 1280, 900)
	p.Eval(t, `(document.querySelector('[commandfor=create]').click(), true)`, nil)
	p.Wait(t, `document.getElementById('create').open && document.activeElement?.id === 'create-summary'`, 2*time.Second)
	var got []string
	p.Eval(t, `[document.getElementById('create-keys').textContent, document.querySelector('#create span.tk-field__label')?.textContent.replace(/\s+/g, ' ').trim(), document.getElementById('create-description-hint')?.textContent, document.getElementById('create-parent-hint').textContent]`, &got)
	want := []string{"Enter in a one-line field creates the issue; Ctrl Enter anywhere.", "Assignee (optional)", "Markdown works, and an issue's key in double brackets links it.", "The epic it belongs to."}
	for i := range want {
		if i >= len(got) || got[i] != want[i] {
			t.Errorf("the dialog shows %q, want %q", got, want)
			break
		}
	}
	typeKeys(t, p, "Made by Enter")
	enter(t, p)
	p.Wait(t, `!document.getElementById('create').open && document.getElementById('issue-panel').open && document.querySelector('#issue-panel .tk-issue__title')?.textContent.trim() === 'Made by Enter'`, 5*time.Second)
	noErrors(t, p)
}

// FR-15, FR-100.1 (as pages since the single toolbar): the description's
// editor inserts an issue, a mention or a page link from its toolbar's
// Insert menu, with no row of its own, and says "Saved" once.
func TestDescriptionInsertMenu(t *testing.T) {
	e := webtest.Start(t)
	issueData(t, e)
	p := openIssue(t, e, 1280, 900)
	p.Eval(t, `(document.querySelector('#issue-desc [data-act="desc-edit"]').click(), true)`, nil)
	p.Wait(t, `!!document.querySelector('#issue-desc-editor .ProseMirror')`, 10*time.Second)
	var got []string
	p.Eval(t, `[...document.getElementById('editor').shadowRoot.querySelectorAll('#insert [value^="insert:"]')].filter((b) => !b.hidden).map((b) => b.value).filter((v) => ['insert:issue', 'insert:person', 'insert:page', 'insert:list'].includes(v))`, &got)
	if strings.Join(got, " ") != "insert:issue insert:person insert:page" {
		t.Errorf("the Insert menu offers %q", got)
	}
	var rows, saved int
	p.Eval(t, `document.querySelectorAll('.tk-issue__desceditor .wk-insert').length`, &rows)
	p.Eval(t, `[...document.querySelectorAll('.tk-issue__desceditor .wk-status > span'), document.getElementById('editor').shadowRoot.querySelector('[part~=saved]')].filter((s) => s && s.checkVisibility() && s.textContent.includes('Saved')).length`, &saved)
	if rows != 0 || saved != 1 {
		t.Errorf("%d insert rows, Saved %d times", rows, saved)
	}
	insertMenu(t, p, "insert:issue")
	p.Wait(t, `document.getElementById('pick').open`, 2*time.Second)
	noErrors(t, p)
}

// FR-70 (US-71): the version slider sits at the top of the History tab,
// beside the changes it steps through, not above the issue; while an old
// version shows, a slider above it keeps the keyboard's place, and back
// at now the History tab's has the focus again.
func TestHistorySliderPlace(t *testing.T) {
	e := webtest.Start(t)
	issueData(t, e)
	p := openIssue(t, e, 1280, 900)
	var shown bool
	p.Eval(t, `document.getElementById('issue-asof-range').checkVisibility()`, &shown)
	if shown {
		t.Error("the slider shows before History is chosen")
	}
	p.Eval(t, `(document.querySelector('.tk-issue__tabs').shadowRoot.querySelectorAll('[role=tab]')[1].click(), true)`, nil)
	p.Wait(t, `document.getElementById('issue-asof-range').checkVisibility() && +document.getElementById('issue-asof-range').max > 2`, 3*time.Second)
	var gap float64
	p.Eval(t, `document.getElementById('issue-history').getBoundingClientRect().top - document.getElementById('issue-asof-range').getBoundingClientRect().bottom`, &gap)
	if gap < 0 || gap > 80 {
		t.Errorf("the slider is %.0f pixels above the history", gap)
	}
	p.Eval(t, `(document.getElementById('issue-asof-range').focus(), true)`, nil)
	key := func(k string, code int) {
		p.Call(t, "Input.dispatchKeyEvent", map[string]any{"type": "keyDown", "key": k, "code": k, "windowsVirtualKeyCode": code})
		p.Call(t, "Input.dispatchKeyEvent", map[string]any{"type": "keyUp", "key": k, "code": k, "windowsVirtualKeyCode": code})
	}
	key("ArrowLeft", 37)
	p.Wait(t, `document.getElementById('issue-asof-old').checkVisibility() && document.activeElement?.id === 'issue-asof-old' && document.querySelector('#issue-asof .tk-props')`, 5*time.Second)
	key("End", 35)
	p.Wait(t, `!document.getElementById('issue-asof-old').checkVisibility() && document.activeElement?.id === 'issue-asof-range'`, 5*time.Second)
	noErrors(t, p)
}
