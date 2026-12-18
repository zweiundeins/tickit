package e2e

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/api"
	"github.com/zweiundeins/tickit/internal/browsertest"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/web/webtest"
)

// FR-153.1, FR-153.3, FR-153.4: with -api, an account creates a token on
// /account and sees it once, beside a copy button that takes the focus;
// "I copied it" and a reload leave it nowhere on the page; Revoke asks
// first, and the token's next call is refused.
func TestTokensCreateCopyRevoke(t *testing.T) {
	e := webtest.StartWith(t, webtest.Options{API: true, Private: true})
	e.Account(t, "ada@example.com", "correct horse battery", people.NoRole)
	b := browsertest.Start(t)
	p := staffPage(t, e, b, "ada@example.com", 1280)
	p.Navigate(t, e.URL+"/account")
	p.Wait(t, `document.getElementById('reconnecting')?.hidden && document.getElementById('tokens-none') !== null`, 10*time.Second)

	p.Eval(t, `(() => {
		const n = document.getElementById('tok-name')
		n.value = 'release script'
		n.dispatchEvent(new Event('input', {bubbles: true}))
		const s = document.getElementById('tok-perm')
		s.value = 'write'
		s.dispatchEvent(new Event('change', {bubbles: true}))
		document.querySelector('#account-tokens button[type=submit]').click()
		return true
	})()`, nil)
	shown := `(() => { const c = document.querySelector('#token-new code'); return getComputedStyle(document.getElementById('token-new')).display !== 'none' && /^tk_[A-Za-z0-9_-]{43}$/.test(c.textContent) })()`
	p.Wait(t, shown+` && document.querySelectorAll('#account-tokens-list li').length === 1`, 5*time.Second)
	var token string
	p.Eval(t, `document.querySelector('#token-new code').textContent`, &token)
	webtest.Secret(token)
	p.Wait(t, `document.querySelector('#token-new sb-copy-button').getAttribute('value') === document.querySelector('#token-new code').textContent`, 2*time.Second)
	p.Wait(t, `document.activeElement?.tagName === 'SB-COPY-BUTTON'`, 2*time.Second)
	p.Wait(t, `document.getElementById('tok-outcome').textContent === 'Token created. Copy it now: it is not shown again.' && document.getElementById('tok-name').value === ''`, 2*time.Second)
	if got, err := e.Server.Tokens().Authenticate(context.Background(), token, time.Now()); err != nil || !got.Write {
		t.Fatalf("the token shown: %+v %v", got, err)
	}
	p.Eval(t, `([...document.querySelectorAll('#token-new button')].find(b => b.textContent.includes('I copied it')).click(), true)`, nil)
	p.Wait(t, `getComputedStyle(document.getElementById('token-new')).display === 'none' && !document.documentElement.outerHTML.includes(`+jsQuote(token)+`)`, 2*time.Second)

	p.Navigate(t, e.URL+"/account")
	p.Wait(t, `document.getElementById('reconnecting')?.hidden && document.querySelector('#account-tokens-list li')?.textContent.includes('release script')`, 10*time.Second)
	var leaked bool
	p.Eval(t, `document.documentElement.outerHTML.includes(`+jsQuote(token)+`)`, &leaked)
	if leaked {
		t.Error("FR-153.3: the page holds the token after a reload")
	}

	p.Eval(t, `(document.querySelector('#account-tokens-list [data-token]').click(), true)`, nil)
	p.Wait(t, `document.getElementById('tk-confirm').open`, 2*time.Second)
	p.Eval(t, `(document.querySelector('#tk-confirm [data-confirm]').click(), true)`, nil)
	p.Wait(t, `document.getElementById('tokens-none') !== null && document.getElementById('tok-outcome').textContent === 'Token revoked. Its next call is refused.'`, 5*time.Second)
	if _, err := e.Server.Tokens().Authenticate(context.Background(), token, time.Now()); !errors.Is(err, api.ErrUnauthorized) {
		t.Errorf("a revoked token: %v", err)
	}
	staffAxe(t, p)
	noErrors(t, p)
}
