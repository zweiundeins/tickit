package e2e

import (
	"strings"
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/browsertest"
)

// FR-07.1, FR-07.4, US-174: a site admin changes a project's key in its
// settings: the confirmation names how many issues get new keys, the
// page goes to the settings under the new key, and an open board shows
// the new keys in the next frame. FR-07.2: an old issue key leads to the
// issue under the key now.
func TestChangeKeyInBrowser(t *testing.T) {
	e, _ := seededDemo(t)
	b := browsertest.Start(t)
	board := staffPage(t, e, b, "ada@example.com", 1280)
	board.Navigate(t, e.URL+"/projects/WEB/board")
	board.Wait(t, `document.getElementById('reconnecting')?.hidden && document.querySelector('.tk-card__key')`, 10*time.Second)
	p := staffPage(t, e, b, "ada@example.com", 1280)
	p.Navigate(t, e.URL+"/projects/WEB/settings")
	p.Wait(t, `document.getElementById('reconnecting')?.hidden && document.getElementById('pk-key')`, 10*time.Second)
	var issues string
	p.Eval(t, `document.getElementById('project-key').dataset.issues`, &issues)
	p.Eval(t, `((i) => (i.value = 'shop', i.dispatchEvent(new Event('input', {bubbles: true})), document.getElementById('pk-change').click(), true))(document.getElementById('pk-key'))`, nil)
	p.Wait(t, `document.getElementById('tk-confirm').open`, 5*time.Second)
	var text string
	p.Eval(t, `document.querySelector('#tk-confirm .tk-confirm__text').textContent`, &text)
	if want := "Change the key WEB to SHOP? Its " + issues + " issues get new keys: WEB-1 becomes SHOP-1. The old keys keep working."; text != want {
		t.Errorf("the confirmation %q, want %q", text, want)
	}
	staffAxe(t, p)
	p.Eval(t, `(document.querySelector('#tk-confirm [data-confirm]').click(), true)`, nil)
	p.Wait(t, `location.pathname === '/projects/SHOP/settings' && document.getElementById('project-key')?.dataset.key === 'SHOP' && document.getElementById('reconnecting')?.hidden`, 10*time.Second)
	board.Wait(t, `[...document.querySelectorAll('.tk-card__key')].every((k) => k.textContent.startsWith('SHOP-'))`, 5*time.Second)
	var old string
	p.Eval(t, `document.getElementById('project-key').textContent`, &old)
	if !strings.Contains(old, "The old key WEB still leads") {
		t.Errorf("the key region: %q", old)
	}
	staffAxe(t, p)
	p.Navigate(t, e.URL+"/WEB-1")
	p.Wait(t, `location.pathname === '/SHOP-1' && document.querySelector('#issue-main')?.dataset.key === 'SHOP-1'`, 10*time.Second)
	noErrors(t, p, board)
}
