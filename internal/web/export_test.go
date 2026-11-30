package web_test

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/web/webtest"
	"github.com/zweiundeins/tickit/internal/wiki"
)

// FR-152: a page downloads as Markdown under its title, for whoever may
// read it, from a link among the page's actions; the read writes
// nothing, and a page the person may not read answers 404.
func TestPageMarkdown(t *testing.T) {
	e := startWiki(t)
	c, other := webtest.Client(t), webtest.Client(t)
	webtest.Get(t, c, e.URL+"/")
	webtest.Get(t, other, e.URL+"/")
	space, home := wikiSpace(t, e, c, "ENG")
	page := wikiPage(t, e, c, space, home, "Weekly sync")
	if _, view := webtest.Get(t, other, e.URL+wiki.PageURL("ENG", page, "Weekly sync")); !strings.Contains(view, `href="/pages/`+page+`/markdown"`) {
		t.Error("the page does not link its Markdown")
	}
	before := e.Fingerprint(t)
	res, err := other.Get(e.URL + "/pages/" + page + "/markdown")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	md := string(b)
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "text/markdown; charset=utf-8" || res.Header.Get("Content-Disposition") != `attachment; filename="weekly-sync.md"` {
		t.Fatalf("%d %q %q", res.StatusCode, res.Header.Get("Content-Type"), res.Header.Get("Content-Disposition"))
	}
	if !strings.HasPrefix(md, "# Weekly sync\n\n") || !strings.Contains(md, "### Agenda\n\n1. First topic") {
		t.Errorf("the Markdown:\n%s", md)
	}
	if e.Fingerprint(t) != before {
		t.Error("the export wrote")
	}
	e.Do(t, writer.Func(func(tx *writer.Tx) error {
		_, err := tx.Exec(`UPDATE scopes SET open = 0 WHERE id = ?`, space)
		return err
	}))
	if code, _ := webtest.Get(t, other, e.URL+"/pages/"+page+"/markdown"); code != http.StatusNotFound {
		t.Errorf("a page of a closed space: %d", code)
	}
	if code, _ := webtest.Get(t, c, e.URL+"/pages/"+page+"/markdown"); code != http.StatusOK {
		t.Errorf("its Admin's: %d", code)
	}
}
