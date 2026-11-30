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
