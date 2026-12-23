package e2e

import (
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/browsertest"
)

// doneStyle is the first matching key's strike, thickness and whether its
// colour is the muted text's.
const doneStyle = `((sel) => {
	const k = document.querySelector(sel)
	const probe = document.createElement('span')
	probe.style.color = 'var(--tk-text-muted)'
	k.parentElement.append(probe)
	const s = getComputedStyle(k), muted = getComputedStyle(probe).color
	probe.remove()
	return [s.textDecorationLine, s.textDecorationThickness, String(s.color === muted)]
})`

// FR-11.4: a done issue's key is struck through 2px and muted, in forced
// colours too; an open issue's is not.
func TestDoneKeyStyle(t *testing.T) {
	browsertest.SkipFirefox(t, "forced colours are emulated through Emulation.setEmulatedMedia")
	e := seeded(t)
	b := browsertest.Start(t)
	p := b.NewPage(t, 1440, 900)
	p.Navigate(t, e.URL+"/issues?category=done")
	p.Wait(t, `document.querySelector('#issue-list tbody td.tk-key[data-done]') !== null`, 5*time.Second)
	var got []string
	p.Eval(t, doneStyle+`('#issue-list tbody td.tk-key[data-done]')`, &got)
	if len(got) != 3 || got[0] != "line-through" || got[1] != "2px" || got[2] != "true" {
		t.Errorf("a done key: %v", got)
	}
	p.Call(t, "Emulation.setEmulatedMedia", map[string]any{"features": []map[string]string{{"name": "forced-colors", "value": "active"}}})
	p.Wait(t, `matchMedia('(forced-colors: active)').matches`, 5*time.Second)
	p.Eval(t, doneStyle+`('#issue-list tbody td.tk-key[data-done]')`, &got)
	if len(got) != 3 || got[0] != "line-through" {
		t.Errorf("a done key in forced colours: %v", got)
	}
	p.Call(t, "Emulation.setEmulatedMedia", map[string]any{"features": []map[string]string{}})

	// The board's done column marks its list, not each card.
	p.Navigate(t, e.URL+"/projects/WEB/board")
	p.Wait(t, `document.querySelector('[data-done-keys] .tk-card__key') !== null`, 5*time.Second)
	p.Eval(t, doneStyle+`('[data-done-keys] .tk-card__key')`, &got)
	if len(got) != 3 || got[0] != "line-through" || got[1] != "2px" || got[2] != "true" {
		t.Errorf("a key in the done column: %v", got)
	}
	p.Eval(t, doneStyle+`('.tk-lane__cards:not([data-done-keys]) .tk-card__key')`, &got)
	if len(got) != 3 || got[0] != "none" {
		t.Errorf("a key in an open column: %v", got)
	}

	p.Navigate(t, e.URL+"/issues?category=todo")
	p.Wait(t, `document.querySelector('#issue-list tbody td.tk-key') !== null && document.querySelector('#issue-list tbody td.tk-key[data-done]') === null`, 5*time.Second)
	p.Eval(t, doneStyle+`('#issue-list tbody td.tk-key')`, &got)
	if len(got) != 3 || got[0] != "none" || got[2] != "false" {
		t.Errorf("an open key: %v", got)
	}
}
