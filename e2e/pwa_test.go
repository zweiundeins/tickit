package e2e

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/browsertest"
	"github.com/zweiundeins/tickit/internal/demo"
	"github.com/zweiundeins/tickit/internal/web/webtest"
)

// FR-160.1, FR-160.4, FR-160.5: on http://127.0.0.1, a secure context,
// the page registers the service worker, which takes over the page and
// precaches the static files; Chromium finds the manifest valid and the
// app installable; with the server stopped a navigation shows the
// offline page, which loads the page again once the server is back.
func TestInstallableApp(t *testing.T) {
	browsertest.SkipFirefox(t, "the manifest and installability come from Chromium's DevTools protocol")
	s := newRealServer(t)
	b := browsertest.Start(t)
	p := b.NewPage(t, 390, 844)
	p.Navigate(t, s.URL+"/")
	p.Wait(t, `navigator.serviceWorker.controller !== null`, 10*time.Second)
	var cached []string
	p.Eval(t, `(async () => { const k = (await caches.keys()).find((k) => k.startsWith('tickit-')); return k ? (await (await caches.open(k)).keys()).map((r) => new URL(r.url).pathname) : [] })()`, &cached)
	css := ""
	p.Eval(t, `new URL(document.querySelector('link[rel=stylesheet]').href).pathname`, &css)
	if !contains(cached, "/offline") || !contains(cached, css) {
		t.Errorf("the cache holds %v, want /offline and %s", cached, css)
	}
	for _, u := range cached {
		if u != "/offline" && !strings.HasPrefix(u, "/static/") {
			t.Errorf("FR-160.4: the cache holds %s", u)
		}
	}

	var man struct {
		URL    string
		Errors []struct {
			Message  string
			Critical int
		}
	}
	json.Unmarshal(p.Call(t, "Page.getAppManifest", map[string]any{}), &man)
	if !strings.HasSuffix(man.URL, "/manifest.webmanifest") || len(man.Errors) > 0 {
		t.Errorf("the manifest %s: %+v", man.URL, man.Errors)
	}
	var inst struct {
		InstallabilityErrors []struct{ ErrorID string }
	}
	json.Unmarshal(p.Call(t, "Page.getInstallabilityErrors", nil), &inst)
	t.Logf("manifest %s, installability errors %+v", man.URL, inst.InstallabilityErrors)
	for _, e := range inst.InstallabilityErrors {
		if e.ErrorID != "in-incognito" { // the driver's pages are in a context of their own
			t.Errorf("not installable: %s", e.ErrorID)
		}
	}

	s.Stop()
	p.Navigate(t, s.URL+"/projects")
	p.Wait(t, `document.querySelector('h1')?.textContent === 'You are offline.'`, 10*time.Second)
	var text string
	p.Eval(t, `document.querySelector('main').innerText`, &text)
	if !strings.Contains(text, "tickit needs a connection; this page reloads when it is back.") {
		t.Errorf("the offline page: %q", text)
	}
	s.Start()
	p.Wait(t, `location.pathname === '/projects' && document.querySelector('h1')?.textContent !== 'You are offline.' && !!document.getElementById('stream')`, 15*time.Second)
	for _, err := range p.Errors() {
		if !strings.Contains(err, "ERR_CONNECTION_REFUSED") { // the stream and the offline page's checks while it was stopped
			t.Errorf("error: %s", err)
		}
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// FR-160.3: in standalone mode with a phone's notch and home indicator,
// the header grows by the top inset and the floating notices and the
// footer keep above the bottom one; in a tab, with no insets, the header
// keeps its 3rem. With TICKIT_SHOTS it writes a board and an issue as the
// installed app shows them on a phone.
func TestAppSafeArea(t *testing.T) {
	browsertest.SkipFirefox(t, "safe-area insets are emulated through Chromium's DevTools protocol")
	e := webtest.Start(t)
	if _, err := demo.Seed(context.Background(), e.W, e.Server.Demo().Content(), time.Now(), 1); err != nil {
		t.Fatal(err)
	}
	b := browsertest.Start(t)
	p := b.NewPage(t, 390, 844)
	p.Navigate(t, e.URL+"/projects/WEB/board")
	p.Wait(t, `document.getElementById('reconnecting')?.hidden && document.getElementById('stream')`, 10*time.Second)
	var h float64
	p.Eval(t, `document.querySelector('.tk-header').getBoundingClientRect().height`, &h)
	if h != 48 {
		t.Errorf("the header in a tab is %vpx, want 48", h)
	}

	p.Call(t, "Emulation.setSafeAreaInsetsOverride", map[string]any{"insets": map[string]int{"top": 47, "bottom": 34, "left": 0, "right": 0}})
	p.Call(t, "Emulation.setEmulatedMedia", map[string]any{"features": []map[string]string{{"name": "display-mode", "value": "standalone"}, {"name": "prefers-color-scheme", "value": "dark"}}})
	shots := os.Getenv("TICKIT_SHOTS")
	for _, path := range []string{"/projects/WEB/board", "/WEB-2"} {
		p.Navigate(t, e.URL+path)
		p.Wait(t, `document.getElementById('reconnecting')?.hidden && document.getElementById('stream')`, 10*time.Second)
		var got struct{ Header, Pad, Float, Footer, Height float64 }
		p.Eval(t, `(() => {
			const header = document.querySelector('.tk-header'), float = document.querySelector('.tk-float'), footer = document.querySelector('.tk-footer')
			return {Header: header.getBoundingClientRect().height, Pad: parseFloat(getComputedStyle(header).paddingTop),
				Float: parseFloat(getComputedStyle(float).bottom), Footer: parseFloat(getComputedStyle(footer).paddingBottom), Height: innerHeight}
		})()`, &got)
		if got.Header != 48+47 || got.Pad != 47 || got.Float != 16+34 || got.Footer != 16+34 {
			t.Errorf("%s with insets: %+v", path, got)
		}
		if shots != "" {
			name := "app-board.png"
			if path == "/WEB-2" {
				name = "app-issue.png"
			}
			p.Screenshot(t, filepath.Join(shots, name), false)
		}
	}
	if errs := p.Errors(); len(errs) > 0 {
		t.Errorf("errors: %v", errs)
	}
}

// FR-160.5: behind a proxy, a stopped server answers 502 or 504 rather
// than refusing the connection; a navigation shows the offline page then,
// which reloads once the server answers, while tickit's own 503 passes.
func TestOfflineBehindProxy(t *testing.T) {
	browsertest.SkipFirefox(t, "the service worker test runs in Chromium")
	e := webtest.Start(t)
	target, _ := url.Parse(e.URL)
	var down atomic.Int32
	rp := &httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) { r.SetURL(target); r.Out.Host = r.In.Host }, FlushInterval: -1}
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if code := int(down.Load()); code != 0 {
			if code == http.StatusServiceUnavailable {
				w.Header().Set("Content-Type", "text/html")
				w.WriteHeader(code)
				io.WriteString(w, "<!doctype html><title>reset</title><h1>Resetting</h1>")
				return
			}
			w.WriteHeader(code) // Caddy's reverse_proxy without handle_errors: an empty body
			return
		}
		rp.ServeHTTP(w, r)
	}))
	t.Cleanup(proxy.Close)

	b := browsertest.Start(t)
	p := b.NewPage(t, 390, 844)
	p.Navigate(t, proxy.URL+"/")
	p.Wait(t, `navigator.serviceWorker.controller !== null`, 10*time.Second)
	for _, code := range []int32{http.StatusBadGateway, http.StatusGatewayTimeout} {
		down.Store(code)
		p.Navigate(t, proxy.URL+"/projects")
		p.Wait(t, `document.querySelector('h1')?.textContent === 'You are offline.'`, 10*time.Second)
		down.Store(0)
		p.Wait(t, `location.pathname === '/projects' && document.querySelector('h1')?.textContent !== 'You are offline.' && !!document.getElementById('stream')`, 15*time.Second)
	}
	down.Store(http.StatusServiceUnavailable)
	p.Navigate(t, proxy.URL+"/projects")
	p.Wait(t, `document.querySelector('h1')?.textContent === 'Resetting'`, 10*time.Second)
	down.Store(0)
}
