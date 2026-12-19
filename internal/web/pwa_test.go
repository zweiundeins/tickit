package web_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/zweiundeins/tickit/internal/ui"
	"github.com/zweiundeins/tickit/internal/web"
	"github.com/zweiundeins/tickit/internal/web/webtest"
)

// get fetches url without a cookie jar: as a visitor with no session.
func appGet(t *testing.T, url string, header ...string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, b
}

type manifest struct {
	ID, Name, Display, Scope       string
	ShortName                      string `json:"short_name"`
	StartURL                       string `json:"start_url"`
	BackgroundColor                string `json:"background_color"`
	ThemeColor                     string `json:"theme_color"`
	Icons                          []struct{ Src, Sizes, Type, Purpose string }
	Description, Orientation, Lang string
}

// FR-160.1, FR-160.6: the manifest names tickit as a standalone app with
// its colours and icons, and it, the icons, the service worker and the
// offline page answer without a login, without a cookie and with the
// security headers, on the demo and on a private instance, whose pages
// keep the login gate.
func TestAppFilesPublic(t *testing.T) {
	for _, private := range []bool{false, true} {
		e := webtest.StartWith(t, webtest.Options{Private: private})
		res, b := appGet(t, e.URL+web.ManifestPath)
		if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "application/manifest+json" {
			t.Fatalf("private %v: the manifest: %d %s", private, res.StatusCode, res.Header.Get("Content-Type"))
		}
		var m manifest
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		if m.ID != "/" || m.StartURL != "/" || m.Scope != "/" || m.Name != "tickit" || m.ShortName != "tickit" || m.Display != "standalone" ||
			m.BackgroundColor != ui.AppBackground || m.ThemeColor != ui.AppBackground {
			t.Errorf("the manifest: %s", b)
		}
		have := map[string]bool{}
		for _, ic := range m.Icons {
			have[ic.Sizes+" "+ic.Purpose] = true
			if ic.Type != "image/png" || !strings.HasPrefix(ic.Src, "/static/icons/") {
				t.Errorf("an icon: %+v", ic)
			}
			res, b := appGet(t, e.URL+ic.Src)
			if res.StatusCode != http.StatusOK || res.Header.Get("Set-Cookie") != "" || res.Header.Get("Content-Type") != "image/png" {
				t.Errorf("private %v: %s: %d, %v", private, ic.Src, res.StatusCode, res.Header)
				continue
			}
			cfg, err := png.DecodeConfig(bytes.NewReader(b))
			if err != nil || ic.Sizes != fmt.Sprintf("%dx%d", cfg.Width, cfg.Height) {
				t.Errorf("%s is %dx%d, says %s (%v)", ic.Src, cfg.Width, cfg.Height, ic.Sizes, err)
			}
		}
		for _, want := range []string{"192x192 any", "512x512 any", "192x192 maskable", "512x512 maskable"} {
			if !have[want] {
				t.Errorf("no icon %s: %s", want, b)
			}
		}

		for _, path := range []string{web.ManifestPath, web.WorkerPath, web.OfflinePath} {
			res, _ := appGet(t, e.URL+path)
			h := res.Header
			csp := h.Get("Content-Security-Policy")
			if res.StatusCode != http.StatusOK || h.Get("Set-Cookie") != "" || h.Get("Cache-Control") != "no-cache" || h.Get("ETag") == "" ||
				h.Get("X-Content-Type-Options") != "nosniff" || h.Get("X-Robots-Tag") != "noindex, nofollow" || !strings.Contains(csp, "frame-ancestors 'none'") {
				t.Errorf("private %v: %s: %d %v", private, path, res.StatusCode, h)
			}
			again, _ := appGet(t, e.URL+path, "If-None-Match", h.Get("ETag"))
			if again.StatusCode != http.StatusNotModified {
				t.Errorf("%s with its ETag: %d", path, again.StatusCode)
			}
		}
		// Nothing else past the gate.
		for _, path := range []string{"/", "/offline/x", "/projects"} {
			res, _ := appGet(t, e.URL+path)
			if private && res.StatusCode != http.StatusSeeOther {
				t.Errorf("DM-14.1: %s without a login: %d", path, res.StatusCode)
			}
		}
	}
}

// FR-160.4: the service worker's scope is the root it is served from (no
// Service-Worker-Allowed needed), and it precaches the static files the
// page loads, under the names the page asks for, and the offline page;
// nothing else.
func TestServiceWorker(t *testing.T) {
	e := webtest.Start(t)
	res, sw := appGet(t, e.URL+web.WorkerPath)
	if res.StatusCode != http.StatusOK || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/javascript") || res.Header.Get("Service-Worker-Allowed") != "" {
		t.Fatalf("/sw.js: %d %v", res.StatusCode, res.Header)
	}
	m := regexp.MustCompile(`PRECACHE\s*=\s*(\[[^\]]*\])`).FindSubmatch(sw)
	if m == nil {
		t.Fatalf("no PRECACHE in %s", sw)
	}
	var precache []string
	if err := json.Unmarshal(m[1], &precache); err != nil {
		t.Fatal(err)
	}
	for _, u := range precache {
		if !strings.HasPrefix(u, "/static/") {
			t.Errorf("precaches %s", u)
		}
		if res, _ := appGet(t, e.URL+u); res.StatusCode != http.StatusOK || !strings.Contains(res.Header.Get("Cache-Control"), "immutable") {
			t.Errorf("%s: %d %s", u, res.StatusCode, res.Header.Get("Cache-Control"))
		}
	}
	if !bytes.Contains(sw, []byte(`"`+web.OfflinePath+`"`)) && !bytes.Contains(sw, []byte(`'`+web.OfflinePath+`'`)) {
		t.Error("the worker names no offline page")
	}
	_, page := webtest.Get(t, webtest.Client(t), e.URL+"/")
	for _, ref := range regexp.MustCompile(`(?:src|href)="(/static/[^"]+\.(?:css|js|woff2|svg|png))"`).FindAllStringSubmatch(page, -1) {
		if regexp.MustCompile(`^/static/(vendor/starbase|editor|feed|wiki)/|^/static/list\.`).MatchString(ref[1]) {
			continue // a page's own scripts, cached as they are first used
		}
		if !slices.Contains(precache, ref[1]) {
			t.Errorf("the page loads %s, which the worker does not precache", ref[1])
		}
	}
	// The worker handles navigations and /static/ alone.
	for _, never := range []string{"/cmd/", "/stream", "/api/", "/mcp"} {
		if bytes.Contains(sw, []byte(never)) {
			t.Errorf("the worker names %s", never)
		}
	}
}

// FR-160.5: the offline page is the same for everyone, holds the words of
// the requirement, and loads only static files.
func TestOfflinePage(t *testing.T) {
	e := webtest.Start(t)
	_, anon := appGet(t, e.URL+web.OfflinePath)
	c := webtest.Client(t)
	webtest.Get(t, c, e.URL+"/") // a guest with a session
	_, guest := webtest.Get(t, c, e.URL+web.OfflinePath)
	if string(anon) != guest {
		t.Error("the offline page differs between visitors")
	}
	text := regexp.MustCompile(`<[^>]+>`).ReplaceAllString(guest, " ")
	if !strings.Contains(text, "You are offline.") || !strings.Contains(text, "tickit needs a connection; this page reloads when it is back.") {
		t.Errorf("the offline page: %s", guest)
	}
	for _, src := range regexp.MustCompile(`(?:src|href)="([^"]+)"`).FindAllStringSubmatch(guest, -1) {
		if !strings.HasPrefix(src[1], "/static/") && src[1] != web.ManifestPath {
			t.Errorf("the offline page loads %s", src[1])
		}
	}
}

// FR-160.2, FR-160.6: every page links the manifest and the touch icon,
// has a theme-color per scheme (each its own with the default theme,
// system), the app's metas and viewport-fit=cover,
// loads app.js, and its CSP names the manifest and the worker.
func TestAppHead(t *testing.T) {
	e := webtest.Start(t)
	res, b := appGet(t, e.URL+"/privacy")
	page := string(b)
	for _, want := range []string{
		`<link rel="manifest" href="/manifest.webmanifest">`,
		`<link rel="apple-touch-icon" href="/static/icons/apple-touch-icon.`,
		`<meta name="theme-color" media="(prefers-color-scheme: light)" data-own="light" content="` + ui.AppBackgroundLight + `">`,
		`<meta name="theme-color" media="(prefers-color-scheme: dark)" data-own="dark" content="` + ui.AppBackground + `">`,
		`<meta name="apple-mobile-web-app-capable" content="yes">`,
		`<meta name="mobile-web-app-capable" content="yes">`,
		`<meta name="apple-mobile-web-app-status-bar-style" content="black-translucent">`,
		`viewport-fit=cover`,
		`<script src="/static/app.`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page has no %s", want)
		}
	}
	csp := res.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "manifest-src 'self'") || !strings.Contains(csp, "worker-src 'self'") {
		t.Errorf("the CSP: %s", csp)
	}
}

// FR-160.1: the committed icons are what cmd/tickit-icons draws from the
// mark (go run ./cmd/tickit-icons writes them again).
func TestAppIcons(t *testing.T) {
	e := webtest.Start(t)
	for _, spec := range ui.AppIcons {
		res, b := appGet(t, e.URL+"/static/icons/"+spec.Name)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d", spec.Name, res.StatusCode)
		}
		img, err := png.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		want := ui.AppIcon(spec)
		if img.Bounds() != want.Bounds() {
			t.Errorf("%s is %v, want %v", spec.Name, img.Bounds(), want.Bounds())
			continue
		}
		if !samePixels(img, want) {
			t.Errorf("%s differs from what cmd/tickit-icons draws: go run ./cmd/tickit-icons", spec.Name)
		}
		if spec.Maskable { // the mark within the safe zone, a circle of 80%
			bg := want.At(0, 0)
			c, r := float64(spec.Size)/2, 0.4*float64(spec.Size)
			for y := range spec.Size {
				for x := range spec.Size {
					dx, dy := float64(x)+0.5-c, float64(y)+0.5-c
					if want.At(x, y) != bg && dx*dx+dy*dy > r*r {
						t.Fatalf("%s: the mark at %d,%d is outside the safe zone", spec.Name, x, y)
					}
				}
			}
		}
	}
}

func samePixels(a image.Image, b *image.NRGBA) bool {
	r := a.Bounds()
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			ar, ag, ab, aa := a.At(x, y).RGBA()
			br, bg, bb, ba := b.At(x, y).RGBA()
			if ar != br || ag != bg || ab != bb || aa != ba {
				return false
			}
		}
	}
	return true
}
