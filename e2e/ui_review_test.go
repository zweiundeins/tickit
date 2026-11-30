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
