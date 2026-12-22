package e2e

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/browsertest"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tabs"
	"github.com/zweiundeins/tickit/internal/wiki"
)

// FR-90.2, TICK-24: a page shows its newest comments; "Show older
// comments" shows the older ones too, and new ones still come in live.
func TestPageOlderComments(t *testing.T) {
	e, _ := seededDemo(t)
	var page string
	if err := e.DB.R.QueryRow(`SELECT id FROM pages WHERE title = 'Deploy to production'`).Scan(&page); err != nil {
		t.Fatal(err)
	}
	g := people.GuestOf("many-remarks")
	say := func(op, text string) {
		by := tabs.By{Actor: g, Op: op, At: time.Now()}
		body, _ := json.Marshal(map[string]any{"type": "doc", "content": []any{map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": text}}}}})
		e.Do(t, tabs.Act{Session: "smany", Tab: "tab", By: by, Cmd: wiki.AddComment{By: by, Page: page, Body: body}})
	}
	for i := range wiki.Shown + 5 {
		say(fmt.Sprint("c", i), fmt.Sprintf("Remark %03d", i))
	}

	b := browsertest.Start(t)
	p := b.NewPage(t, 1280, 900)
	p.Navigate(t, e.URL+"/pages/"+page)
	comments := `document.getElementById('page-comments')`
	p.Wait(t, `document.getElementById('reconnecting').hidden && `+comments+`.textContent.includes('Remark 054') && !`+comments+`.textContent.includes('Remark 000')`, 5*time.Second)
	p.Eval(t, `(document.querySelector('#page-comments .wk-older a').click(), true)`, nil)
	p.Wait(t, `location.search === '?comments=100' && document.getElementById('reconnecting').hidden && `+comments+`?.textContent.includes('Remark 000') && !document.querySelector('#page-comments .wk-older')`, 5*time.Second)
	say("late", "A late remark")
	p.Wait(t, comments+`.textContent.includes('A late remark') && `+comments+`.textContent.includes('Remark 000')`, 5*time.Second)
	noErrors(t, p)
}
