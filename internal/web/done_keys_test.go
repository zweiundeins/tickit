package web_test

import (
	"strings"
	"testing"

	"github.com/zweiundeins/tickit/internal/web/webtest"
)

// FR-11.4: the key of a done issue (WEB-3) is marked in the list, the
// board's done column, search, the typeahead, the feed and the issue's
// own page; the keys of open issues are not.
func TestDoneKeys(t *testing.T) {
	e := newSearchEnv(t)
	c := webtest.Client(t)
	for _, tc := range []struct {
		url, done, open string
	}{
		{"/issues", `<td class="tk-key" data-done>WEB-3</td>`, `<td class="tk-key">WEB-1</td>`},
		{"/projects/WEB/board", `data-done-keys><li class="tk-card" id="c-WEB-3"`, `<span class="tk-card__key">WEB-1</span>`},
		{"/search?q=search_box", `<span class="search-hit__key" data-done>WEB-3</span>`, ``},
		{"/search?q=login", ``, `<span class="search-hit__key">WEB-1</span>`},
		{"/search/suggest?q=web-3", `<span class="search-hit__key" data-done>WEB-3</span> <span class="visually-hidden">, done</span>`, ``},
		{"/projects/WEB/activity", `<span class="issue-chip__key" data-done>WEB-3</span> <span class="visually-hidden">, done</span>`, `<span class="issue-chip__key">WEB-1</span>`},
		{"/WEB-3", `<span class="mono tk-issue__keytext" data-done>WEB-3</span>`, ``},
		{"/WEB-1", ``, `<span class="mono tk-issue__keytext">WEB-1</span>`},
	} {
		_, page := webtest.Get(t, c, e.URL+tc.url)
		if tc.done != "" && !strings.Contains(page, tc.done) {
			t.Errorf("%s: no %s", tc.url, tc.done)
		}
		if tc.open != "" && !strings.Contains(page, tc.open) {
			t.Errorf("%s: no %s", tc.url, tc.open)
		}
	}
}
