package e2e

import (
	"testing"

	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/browsertest"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/web/webtest"
)

// DM-14.1, DM-14.3: without the demo a page sends a visitor to the login
// page and back after the login; a page open when its login expires goes
// to the login page within one reconnect, and returns to its address
// after the next login. No page shows the demo's notice.
func TestPrivateLogin(t *testing.T) {
	e := webtest.StartWith(t, webtest.Options{Private: true})
	e.Account(t, "ada@example.com", "correct horse battery", people.NoRole)
	b := browsertest.Start(t)
	p := b.NewPage(t, 1024, 768)
	login := func() {
		t.Helper()
		// The stream checks the login every 2 s (web.LoginCheck); the page
		// it ends loads the login page, whose tab must be synced to log in.
		p.Until(t, `location.pathname === '/login' && new URLSearchParams(location.search).get('next') === '/projects'`)
		ready(t, p, "")
		p.Eval(t, `(() => {
			for (const [id, v] of [['login-email', 'ada@example.com'], ['login-password', 'correct horse battery']]) {
				const input = document.getElementById(id)
				input.value = v
				input.dispatchEvent(new Event('input', {bubbles: true}))
			}
			document.querySelector('.tk-login button[type=submit]').click()
			return true
		})()`, nil)
		p.Until(t, `location.pathname === '/projects' && document.getElementById('logout') !== null && !document.getElementById('demo-notice')`)
	}
	p.Navigate(t, e.URL+"/projects")
	login()
	ready(t, p, "")
	e.Do(t, writer.Func(func(tx *writer.Tx) error {
		_, err := tx.Exec(`UPDATE login_sessions SET expires_at = 1`)
		return err
	}))
	login()
	if errs := p.Errors(); len(errs) > 0 {
		t.Errorf("the page reported: %q", errs)
	}
}
