package e2e

import (
	"strings"
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/browsertest"
	"github.com/zweiundeins/tickit/internal/wiki"
)

// FR-152: a guest's page offers "Download Markdown", a link the browser
// saves as a file, and it holds the page under its title as Markdown.
func TestPageMarkdownDownload(t *testing.T) {
	e, _ := seededDemo(t)
	var page string
	e.DB.R.QueryRow(`SELECT id FROM pages WHERE title = 'Deploy to production'`).Scan(&page)
	p := browsertest.Start(t).NewPage(t, 1280, 900)
	p.Navigate(t, e.URL+wiki.PageURL("ENG", page, "Deploy to production"))
	link := `[...document.querySelectorAll('.wk-actions a[download]')].find(a => a.textContent.trim() === 'Download Markdown')`
	p.Wait(t, `document.getElementById('reconnecting')?.hidden && !!`+link, 10*time.Second)
	var got struct {
		Status     int
		Type, Disp string
		Text       string
	}
	p.Eval(t, `fetch(`+link+`.href).then(async r => ({status: r.status, type: r.headers.get('content-type'), disp: r.headers.get('content-disposition'), text: await r.text()}))`, &got)
	if got.Status != 200 || got.Type != "text/markdown; charset=utf-8" || got.Disp != `attachment; filename="deploy-to-production.md"` {
		t.Fatalf("%+v", got)
	}
	if !strings.HasPrefix(got.Text, "# Deploy to production\n\n") || len(got.Text) < 200 {
		t.Errorf("the Markdown starts %q", got.Text[:min(len(got.Text), 200)])
	}
	for _, err := range p.Errors() {
		t.Errorf("the page reported: %q", err)
	}
}
