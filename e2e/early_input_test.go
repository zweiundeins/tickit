package e2e

import (
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/browsertest"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/web/webtest"
)

// holdProxy stands in front of a server and holds the request for
// Datastar until release: a page on a slow link, whose fields someone
// types into before Datastar runs.
type holdProxy struct {
	URL  string
	mu   sync.Mutex
	gate chan struct{}
	held chan struct{}
}

func newHoldProxy(t *testing.T, target string) *holdProxy {
	t.Helper()
	u, err := url.Parse(target)
	if err != nil {
		t.Fatal(err)
	}
	h := &holdProxy{}
	rp := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(u)
			r.Out.Host = r.In.Host // the page's origin, as the edge's CSRF check reads it
		},
		FlushInterval: -1,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/static/vendor/datastar") {
			h.mu.Lock()
			gate, held := h.gate, h.held
			h.mu.Unlock()
			if gate != nil {
				select {
				case held <- struct{}{}:
				default:
				}
				select {
				case <-gate:
				case <-r.Context().Done():
					return
				}
			}
		}
		rp.ServeHTTP(w, r)
	}))
	t.Cleanup(func() { h.release(); srv.Close() })
	h.URL = srv.URL
	return h
}

// hold makes the next requests for Datastar wait until release.
func (h *holdProxy) hold() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.gate, h.held = make(chan struct{}), make(chan struct{}, 1)
}

func (h *holdProxy) release() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.gate != nil {
		close(h.gate)
		h.gate = nil
	}
}

// openHeld loads url through h with Datastar held, and returns once the
// page is parsed and its request for Datastar waits.
func openHeld(t *testing.T, p *browsertest.Page, h *holdProxy, url string) {
	t.Helper()
	h.hold()
	h.mu.Lock()
	held := h.held
	h.mu.Unlock()
	// Datastar's file is immutable: from the cache or the service worker
	// it would come at once.
	p.Call(t, "Network.enable", map[string]any{})
	p.Call(t, "Network.setCacheDisabled", map[string]any{"cacheDisabled": true})
	p.Call(t, "Network.setBypassServiceWorker", map[string]any{"bypass": true})
	p.Call(t, "Page.navigate", map[string]any{"url": url})
	select {
	case <-held:
	case <-time.After(20 * time.Second):
		t.Fatalf("%s: no request for Datastar", url)
	}
	p.Wait(t, `location.href === `+jsQuote(url)+` && document.readyState === 'interactive'`, 10*time.Second)
}

// lith v0.6.2: what someone types into the login form before Datastar
// runs stays in the field and is what the form sends.
func TestTypedBeforeDatastar(t *testing.T) {
	browsertest.SkipFirefox(t, "openHeld navigates over CDP")
	e := webtest.Start(t)
	e.Account(t, "mod@example.com", "correct horse battery", people.Moderator)
	h := newHoldProxy(t, e.URL)
	p := browsertest.Start(t).NewPage(t, 1024, 768)
	openHeld(t, p, h, h.URL+"/login")
	p.Eval(t, `(document.getElementById('login-email').value = 'mod@example.com', true)`, nil)
	h.release()
	ready(t, p, "")
	var v string
	p.Eval(t, `document.getElementById('login-email').value`, &v)
	if v != "mod@example.com" {
		t.Fatalf("the email field holds %q once Datastar ran", v)
	}
	// The signal holds it too: the form refuses the empty password, not
	// the email.
	p.Eval(t, `(document.querySelector('.tk-login button[type=submit]').click(), true)`, nil)
	p.Wait(t, `document.getElementById('login-password-error').textContent === 'Enter your password.' && document.getElementById('login-email-error').textContent === ''`, 5*time.Second)
	if errs := p.Errors(); len(errs) > 0 {
		t.Errorf("the page reported: %q", errs)
	}
}

// lith v0.6.2: on the pages with forms, every text field, textarea and
// number field one can type into before Datastar runs keeps what was
// typed once it ran.
func TestFieldsTypedBeforeDatastar(t *testing.T) {
	browsertest.SkipFirefox(t, "openHeld navigates over CDP")
	e, _ := seededDemo(t)
	h := newHoldProxy(t, e.URL)
	p := staffPage(t, e, browsertest.Start(t), "ada@example.com", 1280)
	for _, u := range []string{"/projects/WEB/settings", "/spaces/ENG/settings", "/account", "/admin", "/admin/categories",
		"/WEB-3", "/projects/WEB/board", "/projects/WEB", "/spaces/ENG", "/dashboards"} {
		openHeld(t, p, h, h.URL+u)
		var n int
		p.Eval(t, `(window.tkEarly = [...document.querySelectorAll('input[data-bind], textarea[data-bind]')]
			.filter((e) => (e.tagName === 'TEXTAREA' || ['text', 'search', 'email', 'password', 'url', 'tel', 'number'].includes(e.type)) && !e.disabled && !e.readOnly && e.checkVisibility())
			.map((e, i) => (e.value = e.type === 'number' ? String(i + 1) : 'early ' + i, [e, e.value]))).length`, &n)
		h.release()
		ready(t, p, "")
		var lost []string
		p.Eval(t, `window.tkEarly.filter(([e, v]) => e.value !== v).map(([e, v]) => (e.id || e.getAttribute('data-bind')) + ': ' + JSON.stringify(e.value))`, &lost)
		if len(lost) > 0 {
			t.Errorf("%s: %d of %d fields lost what was typed early: %v", u, len(lost), n, lost)
		}
		if n == 0 && u != "/dashboards" {
			t.Errorf("%s: no field to type into", u)
		}
	}
	if errs := p.Errors(); len(errs) > 0 {
		t.Errorf("the page reported: %q", errs)
	}
}
