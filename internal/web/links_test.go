package web_test

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/zweiundeins/tickit/internal/web/webtest"
)

var hrefRe = regexp.MustCompile(`href="(/[^"]*)"`)

// Every link a page draws to another page of the site opens one (FR-11).
func TestPagesHaveNoDeadLinks(t *testing.T) {
	e := webtest.Start(t)
	seedProbes(t, e)
	c := webtest.Client(t)
	seen := map[string]bool{}
	for _, page := range []string{"/WEB-1", "/projects/WEB/board", "/projects/WEB/backlog", "/issues?project=WEB", "/"} {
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
