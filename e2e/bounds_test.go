package e2e

import (
	"fmt"
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/browsertest"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tabs"
	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/web/webtest"
)

// FR-65.2, NFR-39: an issue shows its newest comments; "Show older
// comments" brings the rest, and a new comment still arrives live.
func TestOlderComments(t *testing.T) {
	e := webtest.Start(t)
	d := issueData(t, e)
	at := time.Now().Add(-time.Hour)
	for n := range tracker.CommentStep + 3 {
		e.Do(t, tracker.AddComment{By: tabs.By{Actor: people.Seeded[1], Op: fmt.Sprint("note", n), At: at.Add(time.Duration(n) * time.Second)},
			Issue: d.story, Body: tracker.PlainDoc(fmt.Sprintf("Note number %03d", n+1))})
	}
	p := openIssue(t, e, 1280, 900)
	p.Wait(t, `document.querySelector('#issue-comments')?.textContent.includes('Note number 053') && !document.querySelector('#issue-comments').textContent.includes('Note number 001')`, 5*time.Second)
	p.Eval(t, `(document.querySelector('.tk-issue__older a').click(), true)`, nil)
	ready(t, p, `location.search === '?comments=100' && document.querySelector('#issue-comments')?.textContent.includes('Note number 001') && document.querySelectorAll('#issue-presence-slot li[data-who]').length > 0`)
	e.Do(t, tracker.AddComment{By: tabs.By{Actor: people.Seeded[1], Op: "late", At: time.Now()}, Issue: d.story, Body: tracker.PlainDoc("A late note")})
	p.Wait(t, `document.querySelector('#issue-comments').textContent.includes('A late note') && document.querySelector('#issue-comments').textContent.includes('Note number 001') && !document.querySelector('.tk-issue__older')`, 5*time.Second)
	noErrors(t, p)
}

// FR-40.5: without an active sprint the done column leaves out what was
// resolved long ago and links to it in the issue list.
func TestBoardDoneNote(t *testing.T) {
	e := webtest.Start(t)
	d := issueData(t, e)
	e.Do(t, tracker.CreateIssue{By: tabs.By{Actor: people.Seeded[0], Op: "old", At: time.Now().AddDate(0, 0, -30)}, Project: d.project, Type: tracker.Task,
		Summary: "Shipped long ago", Status: tracker.StatusDone})
	p := boardPage(t, browsertest.Start(t), e.URL+"/projects/WEB/board", 1280, 900)
	var ok bool
	p.Eval(t, `!document.getElementById('board-lanes').textContent.includes('Shipped long ago') && !!document.querySelector('[data-lane=done] .tk-lane__note a[href^="/issues?"]')`, &ok)
	if !ok {
		t.Error("the done column shows an old issue or no link to the rest")
	}
	p.Eval(t, `(document.querySelector('[data-lane=done] .tk-lane__note a').click(), true)`, nil)
	p.Wait(t, `location.pathname === '/issues' && document.getElementById('issue-list')?.textContent.includes('Shipped long ago')`, 10*time.Second)
	noErrors(t, p)
}
