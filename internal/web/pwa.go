package web

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/zweiundeins/lith/edge"
	"github.com/zweiundeins/lith/live"
	"github.com/zweiundeins/lith/minify"

	"github.com/zweiundeins/tickit/internal/ui"
	"github.com/zweiundeins/tickit/internal/views"
)

// Installing tickit as an app (FR-160): the manifest, the service worker
// and the offline page. They answer outside the session and the login
// gate, as /static/ does (Handler), and each is made once as the server
// starts.

//go:embed pwa/sw.js
var serviceWorker []byte

// The addresses of the installed app's files outside /static/.
const (
	ManifestPath = views.Manifest
	WorkerPath   = "/sw.js"
	OfflinePath  = "/offline"
)

// appFile is one of them: its bytes, its media type and its ETag.
type appFile struct {
	body  []byte
	ctype string
	etag  string
}

func newAppFile(body []byte, ctype string) appFile {
	sum := sha256.Sum256(body)
	return appFile{body: body, ctype: ctype, etag: `"` + hex.EncodeToString(sum[:8]) + `"`}
}

// ServeHTTP answers the file, asked again each time (no-cache) and mostly
// with a 304: a new version after a deploy reaches the browser on its
// next check.
func (f appFile) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", f.ctype)
	h.Set("Cache-Control", "no-cache")
	h.Set("ETag", f.etag)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(f.body))
}

// appFiles are the installed app's three files outside /static/.
type appFiles struct {
	manifest, worker, offline appFile
}

// appStatic are the static files the service worker precaches: what
// every page loads (render.go's shell), the offline page's script and
// the icons.
func appStatic() []string {
	names := []string{Bundle, "vendor/datastar-rocket.js", "lith/" + live.NewestFrame, "ops.js", "app.js", "offline.js", Mark}
	names = append(names, Fonts...)
	for _, spec := range ui.AppIcons {
		names = append(names, "icons/"+spec.Name)
	}
	return names
}

// newAppFiles makes the manifest, the service worker and the offline page
// from the static files' hashed names; dev leaves the worker as written.
func newAppFiles(static *edge.Static, dev bool) (*appFiles, error) {
	type icon struct {
		Src     string `json:"src"`
		Sizes   string `json:"sizes"`
		Type    string `json:"type"`
		Purpose string `json:"purpose"`
	}
	var icons []icon
	for _, spec := range ui.AppIcons {
		if spec.Name == "apple-touch-icon.png" {
			continue
		}
		purpose := "any"
		if spec.Maskable {
			purpose = "maskable"
		}
		size := strconv.Itoa(spec.Size)
		icons = append(icons, icon{Src: static.URL("icons/" + spec.Name), Sizes: size + "x" + size, Type: "image/png", Purpose: purpose})
	}
	manifest, err := json.MarshalIndent(struct {
		ID              string `json:"id"`
		Name            string `json:"name"`
		ShortName       string `json:"short_name"`
		Description     string `json:"description"`
		StartURL        string `json:"start_url"`
		Scope           string `json:"scope"`
		Display         string `json:"display"`
		BackgroundColor string `json:"background_color"`
		ThemeColor      string `json:"theme_color"`
		Icons           []icon `json:"icons"`
	}{"/", "tickit", "tickit", "Issues, boards and pages, live for everyone who has them open.", "/", "/", "standalone",
		ui.AppBackground, ui.AppBackground, icons}, "", "  ")
	if err != nil {
		return nil, err
	}

	var offline bytes.Buffer
	if err := views.Offline(static.URL(Bundle), static.URL(Mark), static.URL("offline.js")).Render(context.Background(), &offline); err != nil {
		return nil, err
	}

	var precache []string
	for _, name := range appStatic() {
		precache = append(precache, static.URL(name))
	}
	sum := sha256.New()
	sum.Write([]byte(static.Version(appStatic()...)))
	sum.Write(offline.Bytes())
	sum.Write(serviceWorker)
	list, err := json.Marshal(precache)
	if err != nil {
		return nil, err
	}
	head := "const VERSION = '" + hex.EncodeToString(sum.Sum(nil))[:12] + "'\nconst PRECACHE = " + string(list) + "\nconst OFFLINE = '" + OfflinePath + "'\n"
	worker := append([]byte(head), serviceWorker...)
	if !dev {
		if m, err := minify.Bytes("text/javascript", bytes.Clone(worker)); err == nil {
			worker = m
		}
	}
	return &appFiles{
		manifest: newAppFile(manifest, "application/manifest+json"),
		worker:   newAppFile(worker, "text/javascript; charset=utf-8"),
		offline:  newAppFile(offline.Bytes(), "text/html; charset=utf-8"),
	}, nil
}

// routesApp registers the three files, for the probes of GET routes;
// Handler serves them outside the session.
func (s *Server) routesApp() {
	s.get("GET "+ManifestPath, s.app.manifest)
	s.get("GET "+WorkerPath, s.app.worker)
	s.get("GET "+OfflinePath, s.app.offline)
}

// csp is lith's default policy, with the manifest and the service worker
// named (FR-160.6): default-src and script-src allow them already.
func csp() edge.CSP {
	c := edge.DefaultCSP()
	c["manifest-src"] = []string{"'self'"}
	c["worker-src"] = []string{"'self'"}
	return c
}
