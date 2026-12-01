package web

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/zweiundeins/lith/edge"
	"github.com/zweiundeins/lith/live"
	"github.com/zweiundeins/lith/sqlite"
	"github.com/zweiundeins/starbase/templ/sb"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/demo"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tabs"
	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/views"
)

// Page is what a page handler makes of the request: the title, the views
// its stream watches ("issue:<id>", registered in the view registry), the
// content inside the document, and how the document frames it.
type Page struct {
	Title string
	Views []string
	Body  templ.Component
	// Nav is the header link the page belongs to: "projects", "spaces",
	// "filters", "dashboards" (ui.MainNav), "moderation", "admin".
	Nav string
	// Sidebar is the project's or space's ui.SideNav; SidebarLabel names
	// it ("Project" by default).
	Sidebar      templ.Component
	SidebarLabel string
	// Width of main: "" (80rem), "prose" (46rem) or "full" (boards).
	Width string
	// Query fills the header's search box (the search page).
	Query string
	// Components are the Starbase components the page uses ("select",
	// "tabs"), loaded with the modules they render (StarbaseScripts).
	Components []string
	// Scripts are further modules by their static name
	// ("editor/sb-rich-editor.min.js").
	Scripts []string
	// Create replaces the header's create dialog (views.CreateID); nil
	// gives the issue create dialog (FR-10.1), with Project preselected.
	Create templ.Component
	// Project is the id of the project the page belongs to, if any: the
	// create dialog preselects it.
	Project string
	// Refresh loads the document again after this many seconds.
	Refresh int
}

// issueComponents are the Starbase components of an issue's details, on
// its page and in the issue panel: the pickers, the copy button and the tabs.
var issueComponents = []string{"select", "date-picker", "copy-button", "tabs", "dropdown"}

// createComponents are the create dialog's (views.CreateIssueDialog).
var createComponents = []string{"select"}

// errGone is what a page handler returns for something deleted: the page
// answers 410.
var errGone = errors.New("gone")

// render answers with a page that build makes in one read transaction,
// which the document renders in too, so the stream's first frames redraw
// what is there. It writes nothing: the tab is new, and its row appears
// with its first action. build answers access.ErrNotFound for 404 and
// errGone for 410.
func (s *Server) render(w http.ResponseWriter, r *http.Request, status int, build func(ctx context.Context, q sqlite.Querier) (Page, error)) {
	ctx := r.Context()
	if people.Actor(ctx).MustChange && r.URL.Path != PasswordPath { // FR-141.1
		http.Redirect(w, r, PasswordPath, http.StatusSeeOther)
		return
	}
	// DM-03.4: while the demo resets, and for a page read while it began
	// or ended, the reset's page instead of a half-seeded one.
	quiet := s.demo.Quiet()
	if quiet%2 == 1 {
		s.resetting(w, r)
		return
	}
	var buf bytes.Buffer
	err := s.db.View(ctx, func(tx *sql.Tx) error {
		p, err := build(ctx, tx)
		switch {
		case errors.Is(err, access.ErrNotFound):
			status, p, err = http.StatusNotFound, Page{Title: "Not found", Body: views.NotFound()}, nil
		case errors.Is(err, errGone):
			status, p, err = http.StatusGone, Page{Title: "Deleted", Body: views.Gone()}, nil
		case err != nil:
			return err
		}
		if p.Create == nil {
			if p.Create, err = s.createDialog(ctx, tx, people.Actor(ctx), p.Project); err != nil {
				return err
			}
			p.Components = append(slices.Clip(p.Components), createComponents...)
		}
		shell, err := s.shell(r, tx, p)
		if err != nil {
			return err
		}
		cctx, rendered := sb.Collect(ctx)
		if err := views.Layout(shell).Render(templ.WithChildren(cctx, p.Body), &buf); err != nil {
			return err
		}
		if missing := s.unloaded(p.Components, rendered()); len(missing) > 0 {
			s.log.Error("starbase: the page renders components it does not load", "path", r.URL.Path, "components", missing)
		}
		return nil
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if s.demo.Quiet() != quiet {
		s.resetting(w, r)
		return
	}
	writeDocument(w, status, buf.Bytes())
}

func writeDocument(w http.ResponseWriter, status int, body []byte) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")    // the tab id is this document's alone
	h.Set("Accept-CH", edge.NetworkHints) // Chromium's hints for edge.SlowLink
	w.WriteHeader(status)
	w.Write(body)
}

// resetting answers a page while the demo resets: 503, the reset's notice,
// and the document loads again every 2 seconds. It reads nothing of the
// demo's content (the create dialog stays empty), and opens no stream.
func (s *Server) resetting(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var buf bytes.Buffer
	err := s.db.View(ctx, func(tx *sql.Tx) error {
		shell, err := s.shell(r, tx, Page{Title: "Resetting", Create: templ.NopComponent, Refresh: 2})
		if err != nil {
			return err
		}
		return views.Layout(shell).Render(templ.WithChildren(ctx, views.Resetting()), &buf)
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Retry-After", "2")
	writeDocument(w, http.StatusServiceUnavailable, buf.Bytes())
}

// shell is the document around a page, for the request's person, read in
// q (the session's preferences).
func (s *Server) shell(r *http.Request, q sqlite.Querier, p Page) (views.Shell, error) {
	ctx := r.Context()
	me := people.Actor(ctx)
	path := r.URL.Path
	if r.URL.RawQuery != "" {
		path += "?" + r.URL.RawQuery
	}
	prefs := tabs.Prefs{}.Normal()
	if sid := edge.SessionID(ctx); sid != "" {
		var err error
		if prefs, err = tabs.GetPrefs(ctx, q, sid); err != nil {
			return views.Shell{}, err
		}
	}
	scripts, err := s.scripts(p)
	if err != nil {
		return views.Shell{}, err
	}
	bell, err := s.bell(ctx, q, me) // routes_notify.go
	if err != nil {
		return views.Shell{}, err
	}
	var starred []tracker.SavedFilter
	if p.Refresh == 0 { // the resetting page reads none of the demo's content
		if starred, err = starredFilters(ctx, q, me); err != nil {
			return views.Shell{}, err
		}
	}
	return views.Shell{
		Title:        p.Title,
		Nav:          p.Nav,
		Sidebar:      p.Sidebar,
		SidebarLabel: p.SidebarLabel,
		Width:        p.Width,
		Query:        p.Query,
		Views:        p.Views,
		Present:      s.views.hasPresence(p.Views),
		Create:       p.Create,
		Tab:          newID(),
		Nonce:        edge.Nonce(ctx),
		CSS:          s.static.URL(Bundle),
		JS:           s.static.URL("vendor/datastar-rocket.js"),
		NewestFrame:  s.static.URL("lith/" + live.NewestFrame),
		Ops:          s.static.URL("ops.js"),
		Build:        s.hub.Build(),
		Mark:         s.static.URL(Mark),
		Fonts:        s.fonts,
		Scripts:      scripts,
		Me:           me,
		Moderates:    access.SiteCan(me, access.Moderate),
		Administers:  access.SiteCan(me, access.Administer),
		NextReset:    demo.Remaining(time.Now()),
		DemoAlert:    demoAlert(s.demo.Status(time.Now())),
		Prefs:        prefs,
		Bell:         bell,
		Starred:      starred,
		Path:         path,
		Refresh:      p.Refresh,
	}, nil
}

// PickerScript keeps a single picker's value in its field when its list
// opens; a page with sb-select loads it after the component.
const PickerScript = "picker.js"

// DateScript shows a date picker's date as "27 Nov 2026" and reads one
// typed so; a page with sb-date-picker loads it after the component.
const DateScript = "date.js"

// scripts are the URLs of the modules page p loads after Datastar.
func (s *Server) scripts(p Page) ([]string, error) {
	var names []string
	if len(p.Components) > 0 {
		var err error
		if names, err = StarbaseScripts(s.files, p.Components...); err != nil {
			return nil, err
		}
		if slices.ContainsFunc(names, func(n string) bool { return strings.HasPrefix(n, "vendor/starbase/select/") }) {
			names = append(names, PickerScript)
		}
		if slices.ContainsFunc(names, func(n string) bool { return strings.HasPrefix(n, "vendor/starbase/date-picker/") }) {
			names = append(names, DateScript)
		}
	}
	urls := make([]string, 0, len(names)+len(p.Scripts))
	for _, n := range append(names, p.Scripts...) {
		urls = append(urls, s.static.URL(n))
	}
	return urls, nil
}

// unloaded are the components of rendered that components does not load.
// Page.Components also names what frames bring later (the issue panel), so
// it can be longer than what the first render holds, never shorter.
func (s *Server) unloaded(components []string, rendered []sb.Tag) []string {
	names, err := StarbaseScripts(s.files, components...)
	if err != nil {
		return components
	}
	var missing []string
	for _, t := range rendered {
		slug := strings.TrimPrefix(string(t), "sb-")
		if !slices.ContainsFunc(names, func(n string) bool { return strings.HasPrefix(n, "vendor/starbase/"+slug+"/") }) {
			missing = append(missing, slug)
		}
	}
	return missing
}

// notFound answers with the page of an address that names nothing.
func (s *Server) notFound(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusNotFound, func(context.Context, sqlite.Querier) (Page, error) {
		return Page{Title: "Not found", Body: views.NotFound()}, nil
	})
}

// gone answers with the page of something deleted.
func (s *Server) gone(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusGone, func(context.Context, sqlite.Querier) (Page, error) {
		return Page{Title: "Deleted", Body: views.Gone()}, nil
	})
}

// starredFilters are the saved filters the person starred, at most 10,
// for the header's Filters menu (US-58).
func starredFilters(ctx context.Context, q sqlite.Querier, me people.Person) ([]tracker.SavedFilter, error) {
	if me.IsZero() {
		return nil, nil
	}
	all, err := tracker.SavedFilters(ctx, q, me.ID)
	if err != nil {
		return nil, err
	}
	var out []tracker.SavedFilter
	for _, f := range all {
		if f.Starred && len(out) < 10 {
			out = append(out, f)
		}
	}
	return out, nil
}
