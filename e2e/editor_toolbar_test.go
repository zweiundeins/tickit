package e2e

import (
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/browsertest"
)

// insertMenu chooses the item with value from the editor's Insert menu.
func insertMenu(t *testing.T, p *browsertest.Page, value string) {
	t.Helper()
	p.Eval(t, `(() => { const ui = document.getElementById('editor').shadowRoot; ui.getElementById('insert-btn').click(); ui.querySelector('#insert [value="`+value+`"]').click(); return true })()`, nil)
}

// The editor's toolbar (FR-82, NFR-49.1): at most two rows at 1280
// pixels, undo and redo first and never alone on a row, no select among
// its buttons; one Insert menu, which holds what the page's own row did,
// opens and moves by keyboard, and its Issue opens the page's issue
// search; the page says "Saved" once.
func TestEditorToolbar(t *testing.T) {
	s := newRealServer(t)
	_, edit := s.wikiPage(t)
	b := browsertest.Start(t)
	p := b.NewPage(t, 1280, 900)
	p.Navigate(t, edit)
	editorReady(t, p)
	typeText(t, p, "Some words")

	var bar struct {
		First, Last string
		Rows        int
		FirstRow    int
		Selects     int
		InsertRow   bool
		Saved       int
	}
	p.Eval(t, `(() => {
		const ui = document.getElementById('editor').shadowRoot
		const items = [...ui.querySelectorAll('.toolbar > .group:not([hidden]) > button, .toolbar > .group:not([hidden]) > .menu-wrap > button')]
		const top = (b) => Math.round(b.getBoundingClientRect().top)
		const tops = new Set(items.map(top))
		const saved = [document.querySelector('.wk-status'), ui.getElementById('saved')].filter((e) => e && e.checkVisibility() && e.textContent.includes('Saved')).length
		return {first: items[0].getAttribute('aria-label'), last: items[items.length - 1].textContent.trim(), rows: tops.size, firstRow: items.filter((b) => top(b) === top(items[0])).length,
			selects: [...ui.querySelectorAll('.toolbar > .group:not([hidden]) select')].length, insertRow: !!document.querySelector('.wk-insert'), saved}
	})()`, &bar)
	// Beside the page's inline comments the column is narrower: two rows
	// at most, and undo and redo never alone on one.
	if bar.First != "Undo" || bar.Last != "Insert" || bar.Rows > 2 || bar.FirstRow <= 2 || bar.Selects != 0 || bar.InsertRow {
		t.Errorf("the toolbar: %+v", bar)
	}
	if bar.Saved != 1 {
		t.Errorf("the page says Saved %d times", bar.Saved)
	}

	active := `(() => { const a = document.getElementById('editor').shadowRoot.activeElement; return a ? a.id || a.value || a.textContent.trim() : '' })()`
	var got string
	p.Press(t, "End") // the caret to the line's end; then into the toolbar
	p.Call(t, "Input.dispatchKeyEvent", map[string]any{"type": "keyDown", "key": "F10", "code": "F10", "windowsVirtualKeyCode": 121, "modifiers": 1})
	p.Call(t, "Input.dispatchKeyEvent", map[string]any{"type": "keyUp", "key": "F10", "code": "F10", "windowsVirtualKeyCode": 121, "modifiers": 1})
	p.Wait(t, `document.getElementById('editor').shadowRoot.activeElement?.closest('.toolbar')`, 2*time.Second)
	p.Press(t, "End")
	p.Eval(t, active, &got)
	if got != "insert-btn" {
		t.Fatalf("End in the toolbar goes to %q", got)
	}
	p.Press(t, "ArrowDown")
	p.Wait(t, `!document.getElementById('editor').shadowRoot.getElementById('insert').hidden`, 2*time.Second)
	p.Eval(t, active, &got)
	if got != "insert:issue" {
		t.Errorf("the open menu's focus is on %q", got)
	}
	p.Press(t, "ArrowDown")
	p.Eval(t, active, &got)
	if got != "insert:person" {
		t.Errorf("Down goes to %q", got)
	}
	p.Press(t, "Escape")
	p.Wait(t, `document.getElementById('editor').shadowRoot.getElementById('insert').hidden`, 2*time.Second)
	p.Eval(t, active, &got)
	if got != "insert-btn" {
		t.Errorf("Escape leaves the focus on %q", got)
	}
	p.Press(t, "ArrowDown")
	p.Press(t, "Enter")
	p.Wait(t, `document.getElementById('pick').open && document.activeElement?.id === 'pick-q'`, 2*time.Second)
	p.Press(t, "Escape")
}

// FR-91, FR-105: the bar under a selection ("Comment", "Create issue")
// hides while an editor popover is open, so it covers none of it, and
// shows again when it closes.
func TestSelectionBarHidesUnderPopover(t *testing.T) {
	s := newRealServer(t)
	_, edit := s.wikiPage(t)
	b := browsertest.Start(t)
	p := b.NewPage(t, 1280, 900)
	p.Navigate(t, edit)
	editorReady(t, p)
	typeText(t, p, "Select these words")
	p.Eval(t, `(() => { const v = document.getElementById('editor').view; v.dispatch(v.state.tr.setSelection(v.state.selection.constructor.create(v.state.doc, 1, 7))); return true })()`, nil)
	p.Wait(t, `!document.querySelector('.wk-sel').hidden`, 3*time.Second)
	p.Eval(t, `(document.getElementById('editor').shadowRoot.querySelector('.toolbar button[value=link]').click(), true)`, nil)
	p.Wait(t, `!document.getElementById('editor').shadowRoot.getElementById('link-dialog').hidden && document.querySelector('.wk-sel').hidden`, 2*time.Second)
	p.Press(t, "Escape")
	p.Wait(t, `document.getElementById('editor').shadowRoot.getElementById('link-dialog').hidden && !document.querySelector('.wk-sel').hidden`, 2*time.Second)
	p.Eval(t, `(document.getElementById('editor').shadowRoot.getElementById('insert-btn').click(), true)`, nil)
	p.Wait(t, `document.querySelector('.wk-sel').hidden`, 2*time.Second)
}

// FR-104: an issue list's fields set its filter in words (project,
// status, assignee), and the address field shows the filter they made.
func TestIssueListFields(t *testing.T) {
	s := newRealServer(t)
	_, edit := s.wikiPage(t)
	b := browsertest.Start(t)
	p := b.NewPage(t, 1280, 900)
	p.Navigate(t, edit)
	editorReady(t, p)
	insertMenu(t, p, "insert:list")
	p.Wait(t, `document.activeElement?.closest('.issue-list--edit')`, 5*time.Second)
	p.Eval(t, `(() => {
		const l = document.querySelector('.pm-mount .issue-list--edit'), [project, words] = l.querySelectorAll('.issue-list__parts input[type=text]'), [, status] = l.querySelectorAll('select')
		project.value = 'web'
		project.dispatchEvent(new Event('change'))
		status.value = 'done'
		status.dispatchEvent(new Event('change'))
		return true
	})()`, nil)
	p.Wait(t, `document.querySelector('.pm-mount .issue-list__field--wide input').value === 'project=WEB&category=done'`, 3*time.Second)
}
