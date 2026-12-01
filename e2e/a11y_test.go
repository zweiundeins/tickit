package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/browsertest"
	"github.com/zweiundeins/tickit/internal/demo"
	"github.com/zweiundeins/tickit/internal/web/webtest"
	"github.com/zweiundeins/tickit/internal/wiki"
)

// a11yPages are the pages of NFR-45.1, on the seeded demo: what to open,
// and what to do before axe looks (the notification panel opens).
func a11yPages(t *testing.T, e *webtest.Env) []struct{ name, path, before string } {
	t.Helper()
	var page, incident string
	if err := e.DB.R.QueryRow(`SELECT id FROM pages WHERE title = 'Deploy to production'`).Scan(&page); err != nil {
		t.Fatal(err)
	}
	if err := e.DB.R.QueryRow(`SELECT id FROM pages WHERE title = 'Incident response'`).Scan(&incident); err != nil {
		t.Fatal(err)
	}
	return []struct{ name, path, before string }{
		{"home", "/", ""},
		{"home, further down", "/?from=50", ""},
		{"project activity", "/projects/WEB/activity", ""},
		{"space", "/spaces/ENG", ""},
		{"board", "/projects/WEB/board", ""},
		{"issue", "/WEB-2", ""},
		{"issue, Priority open", "/WEB-2", `customElements.get('sb-dropdown') && ((m) => (m.open || m.show(), m.open))(document.getElementById('issue-priority'))`},
		{"issue, Status open", "/WEB-2", `customElements.get('sb-dropdown') && ((m) => (m.open || m.show(), m.open))(document.getElementById('issue-status'))`},
		{"issue list", "/issues?sort=key&dir=asc", ""},
		{"issue, Move open", "/WEB-3", `((d) => !!d && (d.open || d.showModal(), d.open))(document.getElementById('issue-move'))`},
		{"create dialog open", "/projects/WEB/board", `customElements.get('sb-select') && ((d) => !!d && (d.open || d.showModal(), d.open))(document.getElementById('create'))`},
		{"backlog, Start sprint open", "/projects/WEB/backlog", `customElements.get('sb-date-picker') && ((d) => !!d && (d.open || d.showModal(), d.open))(document.getElementById('start-sprint'))`},
		{"issues that need attention", "/issues?status=blocked", ""},
		{"issue, History", "/WEB-2", `(document.querySelector('.tk-issue__tabs').shadowRoot.querySelectorAll('[role=tab]')[1].click(), document.getElementById('issue-asof-range').checkVisibility())`},
		{"page", wiki.PageURL("ENG", page, "Deploy to production"), ""},
		{"page, Move open", wiki.PageURL("ENG", page, "Deploy to production"), `customElements.get('sb-tree') && (document.getElementById('move').open || document.querySelector('[commandfor=move]').click(), document.getElementById('move').open)`},
		{"page edit", wiki.EditURL("ENG", page), `document.getElementById('editor')?.view`},
		{"page with statuses", wiki.PageURL("ENG", incident, "Incident response"), ""},
		{"search", "/search?q=checkout", ""},
		{"notifications", "/", `(document.querySelector('[popovertarget=tk-notifications]').click(), true)`},
	}
}

// NFR-45.1, section 12 item 8: axe finds no serious or critical issue on
// the home page, a board, an issue, the issue list, a page in view and in
// edit, search and the open notification panel, in both themes. It runs
// when TICKIT_AXE names axe-core's axe.min.js (npm install axe-core);
// without it, it skips.
func TestAxe(t *testing.T) {
	src := os.Getenv("TICKIT_AXE")
	if src == "" {
		t.Skip("TICKIT_AXE names no axe.min.js")
	}
	axe, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	e := webtest.Start(t)
	if _, err := demo.Seed(context.Background(), e.W, e.Server.Demo().Content(), time.Now(), 1); err != nil {
		t.Fatal(err)
	}
	b := browsertest.Start(t)
	for _, theme := range []string{"dark", "light"} {
		p := b.NewPage(t, 1280, 900)
		p.Call(t, "Emulation.setEmulatedMedia", map[string]any{"features": []map[string]string{{"name": "prefers-color-scheme", "value": theme}}})
		for _, pg := range a11yPages(t, e) {
			p.Navigate(t, e.URL+pg.path)
			p.Wait(t, `document.getElementById('reconnecting')?.hidden && document.getElementById('stream')`, 10*time.Second)
			if pg.before != "" {
				p.Wait(t, pg.before, 10*time.Second)
			}
			time.Sleep(700 * time.Millisecond) // the stream's first frames, the popover's transition
			// DevTools evaluates outside the page's CSP.
			p.Eval(t, string(axe)+";true", nil)
			var res []struct {
				ID, Impact, Help string
				Nodes            []struct{ Target []any }
			}
			p.Eval(t, `axe.run(document, {resultTypes: ['violations']}).then(r => r.violations.map(v => ({id: v.id, impact: v.impact, help: v.help, nodes: v.nodes.slice(0, 5).map(n => ({target: n.target}))})))`, &res)
			for _, v := range res {
				var where []string
				for _, n := range v.Nodes {
					b, _ := json.Marshal(n.Target)
					where = append(where, string(b))
				}
				msg := fmt.Sprintf("%s (%s, %s): %s %s", pg.name, theme, v.Impact, v.ID+": "+v.Help, strings.Join(where, " "))
				if v.Impact == "serious" || v.Impact == "critical" {
					t.Error(msg)
				} else {
					t.Log(msg)
				}
			}
		}
		p.Close(t)
	}
}

// NFR-46.1, NFR-56.1: at 320 CSS pixels (400 % of 1280) no main page
// scrolls sideways; the board's lanes scroll inside their region. No page
// has an id twice.
func TestNarrowPages(t *testing.T) {
	e := webtest.Start(t)
	if _, err := demo.Seed(context.Background(), e.W, e.Server.Demo().Content(), time.Now(), 1); err != nil {
		t.Fatal(err)
	}
	b := browsertest.Start(t)
	p := b.NewPage(t, 320, 800)
	for _, pg := range a11yPages(t, e) {
		p.Navigate(t, e.URL+pg.path)
		p.Wait(t, `document.getElementById('reconnecting')?.hidden && document.getElementById('stream')`, 10*time.Second)
		time.Sleep(400 * time.Millisecond)
		var w struct{ Scroll, Inner int }
		p.Eval(t, `({scroll: document.documentElement.scrollWidth, inner: innerWidth})`, &w)
		if w.Scroll > w.Inner {
			t.Errorf("%s scrolls sideways at 320 px: %d", pg.name, w.Scroll)
		}
		// An id twice, as the menu panel's copy of the sidebar had them.
		var twice []string
		p.Eval(t, `(() => { const seen = new Set(), out = []; for (const el of document.querySelectorAll('[id]')) { if (seen.has(el.id)) out.push(el.id); seen.add(el.id) }; return out })()`, &twice)
		if len(twice) > 0 {
			t.Errorf("%s has ids twice: %v", pg.name, twice)
		}
	}
	if errs := p.Errors(); len(errs) > 0 {
		t.Errorf("the pages reported: %q", errs)
	}
}
