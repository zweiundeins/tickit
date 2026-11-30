package e2e

import (
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/browsertest"
	"github.com/zweiundeins/tickit/internal/web/webtest"
)

// FR-125, FR-129, US-130, US-131: the account page lists the logins as
// they come and go, marks this browser's, asks before it ends another,
// refuses a password change at the field at fault, and says what a
// change did.
func TestAccountPage(t *testing.T) {
	e, _ := seededDemo(t)
	b := browsertest.Start(t)
	p := staffPage(t, e, b, "ada@example.com", 1280)
	p.Navigate(t, e.URL+"/account")
	rows := `document.querySelectorAll('#account-sessions li').length`
	p.Wait(t, `document.getElementById('reconnecting')?.hidden && `+rows+` === 1 && document.querySelector('#account-sessions li').textContent.includes('This browser')`, 10*time.Second)

	other := webtest.Client(t)
	e.Login(t, other, "ada@example.com", "correct horse battery")
	p.Wait(t, rows+` === 2`, 5*time.Second)
	p.Eval(t, `(document.querySelector('#account-sessions [data-session]').click(), true)`, nil)
	p.Wait(t, `document.getElementById('tk-confirm').open`, 2*time.Second)
	p.Eval(t, `(document.querySelector('#tk-confirm [data-confirm]').click(), true)`, nil)
	p.Wait(t, rows+` === 1`, 5*time.Second)

	e.Login(t, other, "ada@example.com", "correct horse battery")
	p.Wait(t, rows+` === 2`, 5*time.Second)
	fill := func(cur, pw, again string) {
		t.Helper()
		p.Eval(t, `(() => {
			for (const [id, v] of [['pw-current', `+jsQuote(cur)+`], ['pw-new', `+jsQuote(pw)+`], ['pw-again', `+jsQuote(again)+`]]) {
				const i = document.getElementById(id)
				i.value = v
				i.dispatchEvent(new Event('input', {bubbles: true}))
			}
			document.querySelector('.tk-account button[type=submit]').click()
			return true
		})()`, nil)
	}
	fill("correct horse battery", "a new password", "a new passwort")
	p.Wait(t, `document.getElementById('pw-again-error').textContent === 'The new passwords differ.' && document.activeElement?.id === 'pw-again' && document.getElementById('pw-outcome').textContent === ''`, 5*time.Second)
	fill("wrong horse battery", "a new password", "a new password")
	p.Wait(t, `document.getElementById('pw-current-error').textContent === 'The current password is wrong.' && document.getElementById('pw-again-error').textContent === '' && document.activeElement?.id === 'pw-current'`, 5*time.Second)
	fill("correct horse battery", "a new password", "a new password")
	p.Wait(t, `document.getElementById('pw-outcome').textContent === 'Your password is changed. Your other sessions ended.' && document.getElementById('pw-current').value === '' && `+rows+` === 1`, 5*time.Second)
	staffAxe(t, p)
	noErrors(t, p)
}
