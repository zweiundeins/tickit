package e2e

import (
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/browsertest"
)

// NFR-47.2: a dialog or side panel opens with the focus on its first
// field, or on its first action when it has none, never on its Close
// button; the issue panel, whose body comes with a frame, on its title.
// Escape closes it.
func TestDialogFocus(t *testing.T) {
	s, ids := uxSeeded(t)
	b := browsertest.Start(t)
	p := b.NewPage(t, 1280, 900)
	cases := []struct {
		name, url, open, dialog, want string
	}{
		{"create space", "/spaces", `[commandfor="create-space"]`, "create-space", `#space-name`},
		{"create page", "/pages/" + ids.deploy, `[commandfor="create-page"]`, "create-page", `#page-new-title`},
		{"move page", "/pages/" + ids.deploy, `[commandfor="move"]`, "move", `#move-target`},
		{"report", "/pages/" + ids.deploy, `[data-report-kind="page"]`, "report", `#report-reason`},
		{"issue panel", "/projects/WEB/board", `.tk-card__title`, "issue-panel", `#issue-panel-title`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p.Navigate(t, s.URL+c.url)
			p.Wait(t, `document.querySelector('`+c.open+`') && document.getElementById('stream')`, 10*time.Second)
			p.Eval(t, `(document.querySelector('`+c.open+`').focus(), document.querySelector('`+c.open+`').click(), true)`, nil)
			p.Wait(t, `document.getElementById('`+c.dialog+`').open`, 5*time.Second)
			var got string
			p.Eval(t, `(() => { const a = document.activeElement; return a ? (a.id || a.tagName) + ' ' + (a.getAttribute('aria-label') || a.textContent.trim().slice(0, 30)) : '' })()`, &got)
			var ok bool
			p.Eval(t, `(() => { const a = document.activeElement; return !!a && a.getAttribute('command') !== 'close' && a.matches('`+c.want+`') })()`, &ok)
			if !ok {
				t.Errorf("the focus is on %q, want %s", got, c.want)
			}
			p.Press(t, "Escape")
			p.Wait(t, `!document.getElementById('`+c.dialog+`').open`, 2*time.Second)
		})
	}

	t.Run("editor insert", func(t *testing.T) {
		p.Navigate(t, s.URL+"/pages/"+ids.deploy)
		p.Wait(t, `document.querySelector('a[href$="/edit"]')`, 5*time.Second)
		var edit string
		p.Eval(t, `document.querySelector('a[href$="/edit"]').href`, &edit)
		p.Navigate(t, edit)
		editorReady(t, p)
		p.Eval(t, `(document.querySelector('.wk-insert [data-kind="issue"]').click(), true)`, nil)
		p.Wait(t, `document.getElementById('pick').open && document.activeElement?.id === 'pick-q'`, 2*time.Second)
		p.Press(t, "Escape")
	})

	t.Run("menu at 390", func(t *testing.T) {
		n := b.NewPage(t, 390, 800)
		n.Navigate(t, s.URL+"/projects")
		n.Wait(t, `document.querySelector('[commandfor="tk-nav"]')`, 5*time.Second)
		n.Eval(t, `(document.querySelector('[commandfor="tk-nav"]').click(), true)`, nil)
		n.Wait(t, `document.getElementById('tk-nav').open`, 2*time.Second)
		var ok bool
		n.Eval(t, `document.activeElement?.matches('#tk-nav .tk-panel__body a')`, &ok)
		if !ok {
			var got string
			n.Eval(t, `document.activeElement?.outerHTML.slice(0, 120)`, &got)
			t.Errorf("the menu's focus is on %s", got)
		}
	})
}
