package e2e

import (
	"strings"
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/browsertest"
)

// FR-140, FR-141, US-140, US-142: a new account starts with no site role,
// a short first password is refused at its field in tickit's words, the
// filters apply as they change, and at 390 pixels the accounts' actions
// are on screen.
func TestAdminForms(t *testing.T) {
	e, _ := seededDemo(t)
	b := browsertest.Start(t)
	p := staffPage(t, e, b, "ada@example.com", 1280)
	p.Navigate(t, e.URL+"/admin")
	p.Wait(t, `document.getElementById('reconnecting')?.hidden && document.getElementById('new-role')`, 10*time.Second)
	var role string
	p.Eval(t, `document.getElementById('new-role').value`, &role)
	if role != "none" {
		t.Errorf("a new account's role is %q", role)
	}
	p.Eval(t, `(() => {
		for (const [id, v] of [['new-email', 'cy@example.com'], ['new-username', 'cy'], ['new-password', 'short']]) {
			const i = document.getElementById(id)
			i.value = v
			i.dispatchEvent(new Event('input', {bubbles: true}))
		}
		document.querySelector('#new-password').form.querySelector('button[type=submit]').click()
		return true
	})()`, nil)
	p.Wait(t, `document.getElementById('new-password-error').textContent === 'A password has 8 to 128 characters.' && document.getElementById('new-password').getAttribute('aria-invalid') === 'true' && document.getElementById('admin-outcome').textContent === ''`, 5*time.Second)
	staffAxe(t, p)

	// The role filter applies when it changes; there is no Filter button.
	var buttons int
	p.Eval(t, `document.querySelectorAll('.tk-admin__filter button').length`, &buttons)
	if buttons != 0 {
		t.Errorf("the filter has %d buttons", buttons)
	}
	p.Eval(t, `((s) => (s.value = 'moderator', s.dispatchEvent(new Event('change', {bubbles: true})), true))(document.getElementById('admin-role'))`, nil)
	p.Wait(t, `location.search === '?role=moderator&status=' || location.search.includes('role=moderator')`, 5*time.Second)
	p.Navigate(t, e.URL+"/admin/security")
	p.Wait(t, `document.getElementById('sec-kind')`, 5*time.Second)
	p.Eval(t, `((s) => (s.value = 'login', s.dispatchEvent(new Event('change', {bubbles: true})), true))(document.getElementById('sec-kind'))`, nil)
	p.Wait(t, `location.search.includes('kind=login')`, 5*time.Second)

	n := staffPage(t, e, b, "ada@example.com", 390)
	n.Navigate(t, e.URL+"/admin")
	n.Wait(t, `document.querySelector('[data-menu-for=admin-row-menu]')`, 10*time.Second)
	var off []string
	n.Eval(t, `[...document.querySelectorAll('[data-menu-for=admin-row-menu]')].filter((b) => { const r = b.getBoundingClientRect(); return r.right > innerWidth || r.left < 0 }).map((b) => b.getAttribute('aria-label'))`, &off)
	if len(off) > 0 {
		t.Errorf("at 390 pixels these actions are off screen: %s", strings.Join(off, ", "))
	}
	noErrors(t, p, n)
}
