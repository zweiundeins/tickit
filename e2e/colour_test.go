package e2e

import (
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/browsertest"
	"github.com/zweiundeins/tickit/internal/web/webtest"
)

// FR-121: the person's menu offers the palette's colours by name, each
// beside the person's face in it; a pick saves, the person's own header
// and another person's page show the face in the new colour at once.
func TestColourPick(t *testing.T) {
	e := webtest.Start(t)
	issueData(t, e)
	me := openIssue(t, e, 1280, 900)
	other := openIssue(t, e, 1280, 900)
	other.Wait(t, `document.querySelectorAll('#issue-presence-slot li[data-who]').length === 2`, 5*time.Second)

	me.Eval(t, `(document.getElementById('tk-me').showPopover(), true)`, nil)
	me.Wait(t, `[...document.querySelectorAll('#colour-choice .tk-radio')].map(l => l.textContent.trim()).join() === 'Red,Orange,Yellow,Green,Teal,Blue,Purple' && document.querySelectorAll('#colour-choice .tk-radio .tk-av').length === 7`, 5*time.Second)
	me.Eval(t, `(document.querySelector('#colour-choice input[value=teal]').click(), true)`, nil)
	me.Wait(t, `document.getElementById('colour-outcome').textContent === 'Saved.'`, 5*time.Second)
	me.Wait(t, `document.querySelector('#tk-me-face .tk-av')?.dataset.hue === '9' && document.querySelector('#tk-me-face-menu .tk-av')?.dataset.hue === '9'`, 5*time.Second)
	var hue string
	me.Eval(t, `document.querySelector('#colour-choice input[value=teal]').closest('.tk-radio').querySelector('.tk-av').dataset.hue`, &hue)
	if hue != "9" {
		t.Errorf("Teal's face has the hue %q", hue)
	}
	other.Wait(t, `document.querySelectorAll('#issue-presence-slot li[data-who] .tk-av[data-hue="9"]').length >= 1`, 5*time.Second)
	for _, p := range []*browsertest.Page{me, other} {
		for _, err := range p.Errors() {
			t.Errorf("the page reported: %q", err)
		}
	}
}
