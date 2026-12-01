package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/browsertest"
)

// TestTrackerUIShots writes screenshots of the tracker's pages in the
// seeded demo (an issue, its panel, the board, the list with filters and
// a selection, the backlog, a project's settings) at 1280 and 390
// pixels, dark and light, into the directory TICKIT_SHOTS names;
// TRACKER_SHOTS picks some by a part of their name. Without
// TICKIT_SHOTS it skips.
func TestTrackerUIShots(t *testing.T) {
	dir := os.Getenv("TICKIT_SHOTS")
	if dir == "" {
		t.Skip("TICKIT_SHOTS names no directory")
	}
	only := os.Getenv("TRACKER_SHOTS")
	e, _ := seededDemo(t)
	b := browsertest.Start(t)
	type step struct {
		name, path string
		admin      bool
		then       string // an expression run once the page is ready
		full       bool
	}
	steps := []step{
		{name: "issue", path: "/WEB-12"},
		{name: "panel", path: "/projects/WEB/board", then: `document.querySelector('.tk-card a, .tk-bcard a')?.click()`},
		{name: "board", path: "/projects/WEB/board"},
		{name: "list", path: "/issues?project=WEB&status=todo"},
		{name: "list-selected", path: "/issues?project=WEB", then: `document.querySelector('#issue-list tbody input[type=checkbox]')?.click()`},
		{name: "list-more", path: "/issues?project=WEB", then: `[...document.querySelectorAll('[data-only=more], [data-only=all]')].find((b) => b.checkVisibility())?.click()`},
		{name: "backlog", path: "/projects/WEB/backlog", full: true},
		{name: "settings", path: "/projects/WEB/settings", admin: true, full: true},
		{name: "settings-members", path: "/projects/WEB/settings#members", admin: true, full: true},
		{name: "settings-workflow", path: "/projects/WEB/settings#workflow-and-board", admin: true, full: true},
		{name: "settings-danger", path: "/projects/WEB/settings#danger-zone", admin: true, full: true},
		{name: "space-settings", path: "/spaces/ENG/settings#members", admin: true, full: true},
		{name: "create", path: "/projects/WEB/board", then: `document.querySelector('[commandfor=create], [data-create]')?.click()`},
		{name: "create-parent", path: "/projects/WEB/board", then: `document.querySelector('[commandfor=create]')?.click(), document.querySelector('#create input[name=type][value=story]').click(), setTimeout(() => document.getElementById('create-parent').shadowRoot.querySelector('input').focus(), 300)`},
		{name: "start-sprint", path: "/projects/WEB/backlog", then: `document.querySelector('.tk-blsec__start')?.click()`},
		{name: "history", path: "/WEB-12", then: `document.querySelector('.tk-issue__tabs').shadowRoot.querySelectorAll('[role=tab]')[1].click()`},
		{name: "blocked-list", path: "/issues?status=blocked"},
	}
	for _, s := range steps {
		if only != "" && !strings.Contains(s.name, only) {
			continue
		}
		for _, w := range []int{1280, 390} {
			for _, theme := range []string{"dark", "light"} {
				var p *browsertest.Page
				if s.admin {
					p = staffPage(t, e, b, "ada@example.com", w)
				} else {
					p = b.NewPage(t, w, 900)
				}
				p.Navigate(t, e.URL+s.path)
				p.Wait(t, `document.getElementById('reconnecting')?.hidden && document.fonts.status === 'loaded'`, 10*time.Second)
				p.Eval(t, `(document.querySelector('#first-visit:not([hidden]) button')?.click(), true)`, nil)
				time.Sleep(500 * time.Millisecond)
				if s.then != "" {
					p.Eval(t, `(`+s.then+`, true)`, nil)
					time.Sleep(900 * time.Millisecond)
				}
				p.Eval(t, `(() => { document.documentElement.dataset.tkTheme = '`+theme+`'; document.querySelector('meta[name=color-scheme]').content = '`+theme+`'; return true })()`, nil)
				time.Sleep(200 * time.Millisecond)
				p.Screenshot(t, filepath.Join(dir, fmt.Sprintf("%s-%d-%s.png", s.name, w, theme)), s.full)
				if errs := p.Errors(); len(errs) > 0 {
					t.Errorf("%s %d: %v", s.name, w, errs)
				}
				p.Close(t)
			}
		}
	}
}
