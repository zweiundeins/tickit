package e2e

import (
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/browsertest"
	"github.com/zweiundeins/tickit/internal/web/webtest"
)

// FR-67.1, NFR-47: the comment box's "@" list works by keyboard: Down and
// Up move through the matches, Enter puts the one shown into the text,
// Escape closes the list and keeps the text.
func TestMentionByKeyboard(t *testing.T) {
	e := webtest.Start(t)
	issueData(t, e)
	p := openIssue(t, e, 1280, 900)
	p.Eval(t, `(document.getElementById('issue-comment').focus(), true)`, nil)
	typeKeys(t, p, "Hi @")
	shown := `[...document.querySelectorAll('#issue-mentions [role=option]')].filter((o) => !o.hidden)`
	p.Wait(t, shown+`.length > 1`, 3*time.Second)
	var first, second string
	p.Eval(t, shown+`[0].id`, &first)
	p.Eval(t, shown+`[1].id`, &second)
	active := `document.getElementById('issue-comment').getAttribute('aria-activedescendant')`
	key(t, p, "ArrowDown")
	p.Wait(t, active+` === '`+first+`' && document.getElementById('`+first+`').getAttribute('aria-selected') === 'true'`, time.Second)
	key(t, p, "ArrowDown")
	p.Wait(t, active+` === '`+second+`'`, time.Second)
	key(t, p, "ArrowUp")
	p.Wait(t, active+` === '`+first+`'`, time.Second)
	enter(t, p)
	var name string
	p.Eval(t, `document.getElementById('`+first+`').dataset.name`, &name)
	p.Wait(t, `document.getElementById('issue-comment').value === 'Hi @`+name+` ' && document.activeElement?.id === 'issue-comment' && `+shown+`.length === 0`, time.Second)

	typeKeys(t, p, "@")
	p.Wait(t, shown+`.length > 0`, time.Second)
	key(t, p, "Escape")
	p.Wait(t, shown+`.length === 0 && document.getElementById('issue-comment').value === 'Hi @`+name+` @'`, time.Second)
	noErrors(t, p)
}

// FR-67, FR-100.1, NFR-47: the editor's Insert pickers work by keyboard:
// Down from the search moves into the results, Enter on one inserts it,
// and Enter in the search inserts the first.
func TestInsertPickByKeyboard(t *testing.T) {
	s := newRealServer(t)
	_, edit := s.wikiPage(t)
	b := browsertest.Start(t)
	p := b.NewPage(t, 1280, 900)
	p.Navigate(t, edit)
	editorReady(t, p)
	open := func() {
		t.Helper()
		p.Eval(t, `(document.querySelector('.wk-insert [data-kind="person"]').click(), true)`, nil)
		p.Wait(t, `document.getElementById('pick').open && document.activeElement?.id === 'pick-q'`, 2*time.Second)
	}
	open()
	typeKeys(t, p, "a")
	items := `[...document.querySelectorAll('#pick .wk-pick__item')]`
	p.Wait(t, items+`.length > 1`, 3*time.Second)
	key(t, p, "ArrowDown")
	p.Wait(t, `document.activeElement === `+items+`[0]`, time.Second)
	key(t, p, "ArrowDown")
	p.Wait(t, `document.activeElement === `+items+`[1]`, time.Second)
	var second string
	p.Eval(t, items+`[1].dataset.label`, &second)
	enter(t, p)
	p.Wait(t, `!document.getElementById('pick').open && [...document.querySelectorAll('.pm-mount .mention')].some((m) => m.textContent === '@`+second+`')`, 3*time.Second)

	open()
	typeKeys(t, p, "a")
	p.Wait(t, items+`.length > 0`, 3*time.Second)
	var first string
	p.Eval(t, items+`[0].dataset.label`, &first)
	key(t, p, "ArrowDown")
	key(t, p, "ArrowUp")
	p.Wait(t, `document.activeElement?.id === 'pick-q'`, time.Second)
	enter(t, p)
	p.Wait(t, `!document.getElementById('pick').open && [...document.querySelectorAll('.pm-mount .mention')].some((m) => m.textContent === '@`+first+`')`, 3*time.Second)
	noErrors(t, p)
}

// FR-67.1, FR-67.2, NFR-47: a page's comment box has the same "@" list:
// Down and Enter put a person into the text, Escape closes the list, and
// the comment sent shows the mention as the person's name.
func TestPageCommentMention(t *testing.T) {
	e, _ := seededDemo(t)
	var page string
	if err := e.DB.R.QueryRow(`SELECT id FROM pages WHERE title = 'Deploy to production'`).Scan(&page); err != nil {
		t.Fatal(err)
	}
	p := browsertest.Start(t).NewPage(t, 1280, 900)
	p.Navigate(t, e.URL+"/pages/"+page)
	p.Wait(t, `document.getElementById('reconnecting').hidden && document.getElementById('comment-body')`, 5*time.Second)
	p.Eval(t, `(document.getElementById('comment-body').focus(), true)`, nil)
	typeKeys(t, p, "Ask @pri")
	shown := `[...document.querySelectorAll('#page-mentions [role=option]')].filter((o) => !o.hidden)`
	p.Wait(t, shown+`.length === 1`, 3*time.Second)
	key(t, p, "ArrowDown")
	p.Wait(t, `document.getElementById('comment-body').getAttribute('aria-activedescendant') === `+shown+`[0].id`, time.Second)
	enter(t, p)
	p.Wait(t, `document.getElementById('comment-body').value === 'Ask @Priya Raman ' && `+shown+`.length === 0`, time.Second)
	typeKeys(t, p, "@")
	p.Wait(t, shown+`.length > 0`, time.Second)
	key(t, p, "Escape")
	p.Wait(t, shown+`.length === 0`, time.Second)
	p.Eval(t, `(document.querySelector('.wk-comment-form [type=submit]').click(), true)`, nil)
	p.Wait(t, `[...document.querySelectorAll('.wk-comment__body a.mention')].some((m) => m.textContent.includes('Priya Raman'))`, 5*time.Second)
	noErrors(t, p)
}
