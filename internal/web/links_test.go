package web_test

import (
	"database/sql"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/web/webtest"
	"github.com/zweiundeins/tickit/internal/wiki"
)

var hrefRe = regexp.MustCompile(`href="(/[^"]*)"`)

// Every link a page draws to another page of the site opens one (FR-11).
func TestPagesHaveNoDeadLinks(t *testing.T) {
	e := webtest.Start(t)
	seedProbes(t, e)
	c := webtest.Client(t)
	noDeadLinks(t, e, c, "/WEB-1", "/projects/WEB/board", "/projects/WEB/backlog", "/issues?project=WEB", "/")
}

// DM-12.3, FR-11: without the demo, a site admin's pages link to no page
// of the demo's and draw none of its actions, such as hiding a wiki page.
func TestPrivatePagesHaveNoDeadLinks(t *testing.T) {
	st := wikiStore()
	tracker.Bind(st)
	wiki.Bind(st)
	e := webtest.StartWith(t, webtest.Options{Store: st, Private: true})
	e.Account(t, "ada@example.com", "correct horse battery", people.Admin)
	c := webtest.Client(t)
	e.Login(t, c, "ada@example.com", "correct horse battery")
	space, home := wikiSpace(t, e, c, "DOCS")
	page := wikiPage(t, e, c, space, home, "Notes")
	code, body := webtest.Get(t, c, e.URL+"/spaces/DOCS/pages/"+page+"/notes")
	if code != http.StatusOK || !strings.Contains(body, "Move to trash") {
		t.Fatalf("the page: %d", code)
	}
	if strings.Contains(body, "page-hide") {
		t.Error("a site admin's wiki page offers the demo's Hide")
	}
	noDeadLinks(t, e, c, "/admin", "/admin/stats", "/admin/security", "/account", "/spaces/DOCS/pages/"+page+"/notes")
}

// noDeadLinks follows every link of pages, once each, and fails on a 404.
func noDeadLinks(t *testing.T, e *webtest.Env, c *http.Client, pages ...string) {
	t.Helper()
	seen := map[string]bool{}
	for _, page := range pages {
		_, body := webtest.Get(t, c, e.URL+page)
		for _, m := range hrefRe.FindAllStringSubmatch(body, -1) {
			href := strings.ReplaceAll(m[1], "&amp;", "&")
			if i := strings.IndexByte(href, '#'); i >= 0 {
				href = href[:i]
			}
			if href == "" || seen[href] || strings.HasPrefix(href, "/static/") || strings.HasPrefix(href, "/img/") {
				continue
			}
			seen[href] = true
			if code, _ := webtest.Get(t, c, e.URL+href); code == http.StatusNotFound {
				t.Errorf("%s links to %s, which answers 404", page, href)
			}
		}
	}
}

// FR-94.2, DM-12.5: without the demo, a site admin's trash is an ordinary
// one: the space's Admin still opens the page and restores it.
func TestPrivateTrashBySiteAdmin(t *testing.T) {
	st := wikiStore()
	tracker.Bind(st)
	wiki.Bind(st)
	e := webtest.StartWith(t, webtest.Options{Store: st, Private: true})
	e.Account(t, "ada@example.com", "correct horse battery", people.Admin)
	e.Account(t, "bea@example.com", "correct horse battery", people.NoRole)
	ada, bea := webtest.Client(t), webtest.Client(t)
	e.Login(t, ada, "ada@example.com", "correct horse battery")
	e.Login(t, bea, "bea@example.com", "correct horse battery")
	space, home := wikiSpace(t, e, bea, "DOCS")
	page := wikiPage(t, e, bea, space, home, "Notes")
	if code, body := act(t, e, ada, "/cmd/pages/trash", "tab1", map[string]any{"page": page}); code >= 300 {
		t.Fatalf("trash: %d %s", code, body)
	}
	if code, _ := webtest.Get(t, bea, e.URL+"/spaces/DOCS/pages/"+page+"/notes"); code == http.StatusNotFound {
		t.Error("the space's Admin gets 404 for a page a site admin trashed")
	}
	act(t, e, bea, "/cmd/pages/restore", "tab1", map[string]any{"page": page})
	var state string
	e.DB.View(t.Context(), func(tx *sql.Tx) error {
		p, err := wiki.PageByID(t.Context(), tx, page)
		state = p.State
		return err
	})
	if state != wiki.Current {
		t.Errorf("the space's Admin restores: %v", state)
	}
}
