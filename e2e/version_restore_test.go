package e2e

import (
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/browsertest"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tabs"
	"github.com/zweiundeins/tickit/internal/wiki"
)

// US-91, FR-89: an old version whose title differs says that restoring
// brings the title back, and after Restore the page has it again.
func TestRestoreVersionTitle(t *testing.T) {
	e, _ := seededDemo(t)
	var page, key, title string
	if err := e.DB.R.QueryRow(`SELECT p.id, s.key, v.title FROM pages p JOIN spaces s ON s.id = p.space_id JOIN page_versions v ON v.page_id = p.id AND v.number = 1
		WHERE p.state = 'current' AND p.home = 0 AND (SELECT max(number) FROM page_versions WHERE page_id = p.id) > 1 ORDER BY p.id LIMIT 1`).Scan(&page, &key, &title); err != nil {
		t.Fatal(err)
	}
	by := tabs.By{Actor: people.Seeded[0], Op: "rename", At: time.Now()}
	e.Do(t, wiki.RenamePage{By: by, Page: page, Title: "Renamed since"})

	b := browsertest.Start(t)
	p := staffPage(t, e, b, "ada@example.com", 1280)
	p.Navigate(t, e.URL+"/spaces/"+key+"/pages/"+page+"/versions/1")
	p.Wait(t, `document.getElementById('reconnecting').hidden && document.querySelector('.wk-restore-title')`, 5*time.Second)
	if got := evalString(t, p, `document.querySelector('.wk-restore-title').textContent`); got != "Its title was “"+title+"”: restoring the version brings that title back too." {
		t.Errorf("the version page says %q", got)
	}
	p.Eval(t, `([...document.querySelectorAll('button')].find((b) => b.textContent.trim() === 'Restore this version').click(), true)`, nil)
	p.Wait(t, `document.getElementById('tk-confirm').open && document.querySelector('#tk-confirm .tk-confirm__text').textContent.includes('with its title')`, 2*time.Second)
	p.Eval(t, `(document.querySelector('#tk-confirm [data-confirm]').click(), true)`, nil)
	p.Wait(t, `!location.pathname.includes('/versions/') && document.querySelector('h1.wk-title')?.textContent === `+jsQuote(title), 5*time.Second)
	noErrors(t, p)
}
