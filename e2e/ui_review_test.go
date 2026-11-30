package e2e

import (
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/browsertest"
)

// UI review, Tabs: the selected tab of sb-tabs is marked as TabNav marks
// the current item, by an underline, not as a filled button.
func TestTabsUnderline(t *testing.T) {
	s, ids := uxSeeded(t)
	b := browsertest.Start(t)
	p := b.NewPage(t, 1280, 900)
	p.Navigate(t, s.URL+"/"+ids.web1)
	p.Wait(t, `document.querySelector('sb-tabs')?.shadowRoot?.querySelector('[role=tab][aria-selected=true]')`, 10*time.Second)
	var got struct {
		Bg, Border string
		Width      float64
	}
	p.Eval(t, `(() => { const c = getComputedStyle(document.querySelector('sb-tabs').shadowRoot.querySelector('[role=tab][aria-selected=true]')); return {bg: c.backgroundColor, border: c.borderBottomColor, width: parseFloat(c.borderBottomWidth)} })()`, &got)
	if got.Bg != "rgba(0, 0, 0, 0)" || got.Width < 2 {
		t.Errorf("the selected tab: %+v", got)
	}
}

// UI review, Dashboard owner bar and Empty states; US-64: a new dashboard
// shows its title before the owner's tools, tells its owner where to add
// the first gadget, and a missing project is refused at the project
// picker, not at the kind.
func TestDashboardOwner(t *testing.T) {
	s, _ := uxSeeded(t)
	b := browsertest.Start(t)
	p := b.NewPage(t, 1280, 900)
	p.Navigate(t, s.URL+"/dashboards")
	p.Wait(t, `document.getElementById('dash-new-name') && document.getElementById('stream')`, 10*time.Second)
	p.Eval(t, `(() => { const i = document.getElementById('dash-new-name'); i.value = 'Mine'; i.dispatchEvent(new Event('input', {bubbles: true})); i.form.requestSubmit(); return true })()`, nil)
	p.Wait(t, `location.pathname !== '/dashboards' && document.querySelector('.tk-dash__bar') && document.getElementById('stream')`, 10*time.Second)
	if !evalBool(t, p, `document.querySelector('.tk-dash h1').compareDocumentPosition(document.querySelector('.tk-dash__bar')) & Node.DOCUMENT_POSITION_FOLLOWING ? true : false`) {
		t.Error("the owner's bar comes before the title")
	}
	if !evalBool(t, p, `getComputedStyle(document.querySelector('.tk-dash__mine')).display !== 'none' && getComputedStyle(document.querySelector('.tk-dash__others')).display === 'none'`) {
		t.Error("the owner is told that its owner adds gadgets")
	}
	p.Eval(t, `(() => { const s = document.getElementById('dash-kind'); s.value = 'status'; s.dispatchEvent(new Event('change', {bubbles: true})); return true })()`, nil)
	p.Eval(t, `(document.querySelector('.tk-dash__bar').requestSubmit(), true)`, nil)
	p.Wait(t, `document.querySelector('#dash-project ~ .tk-field__error, .tk-dash__pick .tk-field__error')?.textContent === 'Pick a project.'`, 5*time.Second)
	if got := evalString(t, p, `document.getElementById('dash-kind-error').textContent`); got != "" {
		t.Errorf("the kind says %q", got)
	}
	other := b.NewPage(t, 1280, 900)
	var url string
	p.Eval(t, `location.href`, &url)
	other.Navigate(t, url)
	other.Wait(t, `document.querySelector('.tk-dash__others')`, 10*time.Second)
	if !evalBool(t, other, `getComputedStyle(document.querySelector('.tk-dash__others')).display !== 'none' && getComputedStyle(document.querySelector('.tk-dash__mine')).display === 'none' && !document.querySelector('.tk-dash__bar')`) {
		t.Error("another visitor sees the owner's line or bar")
	}
}

// US-95: a page's Watch says Watching while the viewer watches it, with
// the count of watchers, as an issue's does.
func TestPageWatchCount(t *testing.T) {
	s, ids := uxSeeded(t)
	b := browsertest.Start(t)
	p := b.NewPage(t, 1280, 900)
	p.Navigate(t, s.URL+"/pages/"+ids.deploy)
	p.Wait(t, `document.querySelector('[data-watch]') && document.getElementById('stream')`, 10*time.Second)
	visible := func(sel string) bool {
		return evalBool(t, p, `getComputedStyle(document.querySelector('[data-watch] `+sel+`')).display !== 'none'`)
	}
	n := evalInt(t, p, `+document.querySelector('[data-watch] .tk-count').textContent`)
	if !visible(".wk-watch__off") || visible(".wk-watch__on") {
		t.Fatal("an unwatched page's button does not say Watch")
	}
	p.Eval(t, `(document.querySelector('[data-watch]').click(), true)`, nil)
	p.Wait(t, `document.querySelector('[data-watch]').getAttribute('aria-pressed') === 'true'`, 5*time.Second)
	if !visible(".wk-watch__on") || visible(".wk-watch__off") {
		t.Error("a watched page's button does not say Watching")
	}
	if got := evalInt(t, p, `+document.querySelector('[data-watch] .tk-count').textContent`); got != n+1 {
		t.Errorf("the count went from %d to %d", n, got)
	}
	p.Navigate(t, s.URL+"/pages/"+ids.deploy)
	p.Wait(t, `document.querySelector('[data-watch]')?.getAttribute('aria-pressed') === 'true'`, 10*time.Second)
	if got := evalInt(t, p, `+document.querySelector('[data-watch] .tk-count').textContent`); got != n+1 {
		t.Errorf("after a reload the count is %d, want %d", got, n+1)
	}
}

// US-94: the label field of a page suggests the labels its space uses.
func TestPageLabelSuggestions(t *testing.T) {
	s, ids := uxSeeded(t)
	b := browsertest.Start(t)
	p := b.NewPage(t, 1280, 900)
	p.Navigate(t, s.URL+"/pages/"+ids.deploy)
	p.Wait(t, `document.getElementById('label-name')`, 10*time.Second)
	if !evalBool(t, p, `document.getElementById('label-name').list?.id === 'label-options' && [...document.querySelectorAll('#label-options option')].some(o => o.value === 'postmortem')`) {
		t.Error("the label field suggests no label of the space")
	}
}

// US-76, US-79: the sidebar's button says it hides the sidebar, and names
// itself Show sidebar once it did; the create page dialog says under which
// page the new one goes.
func TestSidebarAndCreatePage(t *testing.T) {
	s, ids := uxSeeded(t)
	b := browsertest.Start(t)
	p := b.NewPage(t, 1280, 900)
	p.Navigate(t, s.URL+"/pages/"+ids.deploy)
	p.Wait(t, `document.querySelector('.tk-sidenav__collapse') && document.getElementById('stream')`, 10*time.Second)
	if got := axName(t, p, ".tk-sidenav__collapse"); got != "Hide sidebar" {
		t.Errorf("the open sidebar's button is named %q", got)
	}
	p.Eval(t, `(document.querySelector('.tk-sidenav__collapse').click(), true)`, nil)
	p.Wait(t, `document.querySelector('.tk-app').dataset.sidebar === 'collapsed'`, 2*time.Second)
	if got := axName(t, p, ".tk-sidenav__collapse"); got != "Show sidebar" {
		t.Errorf("the collapsed sidebar's button is named %q", got)
	}
	p.Eval(t, `(document.querySelector('[commandfor="create-page"]').click(), true)`, nil)
	p.Wait(t, `document.getElementById('create-page').open`, 2*time.Second)
	if got := evalString(t, p, `document.getElementById('create-page-desc').textContent`); got != "It goes under Deploy to production." {
		t.Errorf("the create dialog says %q", got)
	}
}

// US-74: the create space dialog proposes a key from the name until the
// person types one.
func TestSpaceKeyFromName(t *testing.T) {
	s, _ := uxSeeded(t)
	b := browsertest.Start(t)
	p := b.NewPage(t, 1280, 900)
	p.Navigate(t, s.URL+"/spaces")
	p.Wait(t, `document.querySelector('[commandfor="create-space"]') && document.getElementById('stream')`, 10*time.Second)
	p.Eval(t, `(document.querySelector('[commandfor="create-space"]').click(), true)`, nil)
	p.Wait(t, `document.activeElement?.id === 'space-name'`, 2*time.Second)
	typeIn := func(id, text string) {
		p.Eval(t, `((i) => { i.value = `+jsString(text)+`; i.dispatchEvent(new Event('input', {bubbles: true})); return true })(document.getElementById('`+id+`'))`, nil)
	}
	for _, c := range []struct{ name, key string }{{"Customer care", "CC"}, {"Zürich office team", "ZOT"}, {"Marketing", "MARK"}} {
		typeIn("space-name", c.name)
		p.Wait(t, `document.getElementById('space-key').value === '`+c.key+`'`, 2*time.Second)
	}
	typeIn("space-key", "mkt")
	typeIn("space-name", "Marketing team")
	time.Sleep(200 * time.Millisecond)
	if got := evalString(t, p, `document.getElementById('space-key').value`); got != "MKT" {
		t.Errorf("a typed key became %q", got)
	}
}

// US-90: the history names its compare columns and says which two
// versions Compare compares.
func TestHistoryComparePair(t *testing.T) {
	s, ids := uxSeeded(t)
	b := browsertest.Start(t)
	p := b.NewPage(t, 1280, 900)
	p.Navigate(t, s.URL+"/spaces/ENG/pages/"+ids.deploy+"/history")
	p.Wait(t, `document.getElementById('page-history-pair')?.textContent.startsWith('Version ')`, 10*time.Second)
	if got := evalString(t, p, `[...document.querySelectorAll('#page-history th')].slice(-2).map(h => h.textContent).join('|')`); got != "Compare from|to" {
		t.Errorf("the compare columns are headed %q", got)
	}
	p.Eval(t, `(document.querySelector('#page-history input[name=from][value="1"]').click(), true)`, nil)
	p.Wait(t, `document.getElementById('page-history-pair').textContent.startsWith('Version 1 against version ')`, 2*time.Second)
}

// UI review, Comment box; US-110: a page comment goes with Ctrl Enter and
// its box says so; an inline comment's Reply, Resolve and Report sit in
// one row.
func TestPageCommentBox(t *testing.T) {
	s, ids := uxSeeded(t)
	b := browsertest.Start(t)
	p := b.NewPage(t, 1280, 900)
	p.Navigate(t, s.URL+"/pages/"+ids.deploy)
	p.Wait(t, `document.getElementById('comment-body') && document.getElementById('stream')`, 10*time.Second)
	if got := evalString(t, p, `document.querySelector('.wk-comment-form .tk-field__hint').textContent`); got != "@ mentions someone. Ctrl Enter sends." {
		t.Errorf("the hint says %q", got)
	}
	p.Eval(t, `((t) => { t.focus(); t.value = 'Sent with the keys'; t.dispatchEvent(new Event('input', {bubbles: true})); t.dispatchEvent(new KeyboardEvent('keydown', {key: 'Enter', ctrlKey: true, bubbles: true})); return true })(document.getElementById('comment-body'))`, nil)
	p.Wait(t, `[...document.querySelectorAll('.wk-comment__body')].some((b) => b.textContent.includes('Sent with the keys'))`, 5*time.Second)

	commentOn(t, p, "#page-body", "canary", "One row")
	p.Wait(t, `[...document.querySelectorAll('.wk-ic')].some((c) => c.textContent.includes('One row'))`, 5*time.Second)
	if !evalBool(t, p, `(() => { const c = [...document.querySelectorAll('.wk-ic')].find((c) => c.textContent.includes('One row')); const bs = [...c.querySelectorAll(':scope > .wk-comment__actions > button')].filter((b) => getComputedStyle(b).display !== 'none'); const tops = new Set(bs.map((b) => Math.round(b.getBoundingClientRect().top))); return bs.some((b) => b.textContent.trim() === 'Resolve') && tops.size === 1 })()`) {
		t.Error("the inline comment's actions do not sit in one row")
	}
}

// US-126: the display menu names the corner styles in plain words.
func TestDisplayCornerWords(t *testing.T) {
	s, _ := uxSeeded(t)
	b := browsertest.Start(t)
	p := b.NewPage(t, 1280, 900)
	p.Navigate(t, s.URL+"/")
	p.Wait(t, `document.getElementById('tk-display')`, 10*time.Second)
	if got := evalString(t, p, `[...document.querySelectorAll('#tk-display button[data-pref=style]')].map((b) => b.textContent.trim()).join('|')`); got != "Square|Rounded" {
		t.Errorf("the corner choices are %q", got)
	}
}

// UI review, Buttons and Dialogs: a dialog's Cancel is a secondary button
// left of its primary action, in the confirm dialog too.
func TestDialogCancelSecondary(t *testing.T) {
	s, ids := uxSeeded(t)
	b := browsertest.Start(t)
	p := b.NewPage(t, 1280, 900)
	p.Navigate(t, s.URL+"/pages/"+ids.deploy)
	p.Wait(t, `document.getElementById('tk-confirm')`, 10*time.Second)
	for _, id := range []string{"tk-confirm", "comment-edit", "create-page", "move"} {
		if !evalBool(t, p, `(() => { const bs = [...document.querySelectorAll('#`+id+` .tk-dialog__foot .tk-btn')]; return bs.length >= 2 && bs[0].textContent.trim() === 'Cancel' && bs[0].classList.contains('tk-btn--secondary') })()`) {
			t.Errorf("%s: Cancel is not a secondary button first", id)
		}
	}
}

// US-72: names in a page's byline, its comments and the activity feeds
// link to the person's page.
func TestNamesLinkToPeople(t *testing.T) {
	s, ids := uxSeeded(t)
	b := browsertest.Start(t)
	p := b.NewPage(t, 1280, 900)
	p.Navigate(t, s.URL+"/pages/"+ids.deploy)
	p.Wait(t, `document.querySelector('.wk-byline a.tk-who')`, 10*time.Second)
	if !evalBool(t, p, `document.querySelector('.wk-byline a.tk-who').getAttribute('href').startsWith('/people/')`) {
		t.Error("the byline's name does not link to the person")
	}
	p.Navigate(t, s.URL+"/projects/WEB/activity")
	p.Wait(t, `document.querySelector('.tk-feed__text a.tk-who, .tk-vfeed__text a.tk-who')`, 10*time.Second)
}

// US-155: a link in a page shows its host on keyboard focus too, not only
// on hover.
func TestLinkHostOnFocus(t *testing.T) {
	s, ids := uxSeeded(t)
	b := browsertest.Start(t)
	p := b.NewPage(t, 1280, 900)
	p.Navigate(t, s.URL+"/pages/"+ids.deploy)
	p.Wait(t, `document.getElementById('page-body')`, 10*time.Second)
	p.Eval(t, `(() => { const a = document.createElement('a'); a.id = 'ext'; a.href = 'https://example.com/x'; a.title = 'example.com'; a.textContent = 'out'; document.getElementById('page-body').append(a); return true })()`, nil)
	p.Eval(t, `(document.getElementById('ext').focus(), true)`, nil)
	if got := evalString(t, p, `getComputedStyle(document.getElementById('ext'), '::after').content`); got != `"example.com"` {
		t.Errorf("a focused link shows %s after it", got)
	}
}

// US-111: at 1280 px a page's inline comments sit beside its text, not
// under it.
func TestInlineBesideText(t *testing.T) {
	s, ids := uxSeeded(t)
	b := browsertest.Start(t)
	p := b.NewPage(t, 1280, 900)
	p.Navigate(t, s.URL+"/pages/"+ids.deploy)
	p.Wait(t, `document.querySelector('.wk-ic-panel')`, 10*time.Second)
	if !evalBool(t, p, `(() => { const b = document.getElementById('page-body').getBoundingClientRect(), c = document.querySelector('.wk-ic-panel').getBoundingClientRect(); return c.left >= b.right && c.top < b.bottom })()`) {
		t.Error("the inline comments are not beside the text at 1280 px")
	}
}
