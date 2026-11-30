package e2e

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/browsertest"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tabs"
	"github.com/zweiundeins/tickit/internal/wiki"
)

// DM-07.1, DM-07.4: a moderator's Hide on a page's comment asks for a
// reason, as the moderation page does, and goes into the moderation log
// with it.
func TestModeratorHidesPageComment(t *testing.T) {
	e, _ := seededDemo(t)
	var page string
	if err := e.DB.R.QueryRow(`SELECT id FROM pages WHERE title = 'Deploy to production'`).Scan(&page); err != nil {
		t.Fatal(err)
	}
	g := people.GuestOf("hide-me")
	by := tabs.By{Actor: g, Op: "c1", At: time.Now()}
	e.Do(t, tabs.Act{Session: "shide-me", Tab: "tab", By: by, Cmd: wiki.AddComment{By: by, Page: page, Body: json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Buy watches at example.com"}]}]}`)}})
	var comment string
	if err := e.DB.R.QueryRow(`SELECT id FROM comments WHERE author = ? ORDER BY created_at DESC LIMIT 1`, g.ID).Scan(&comment); err != nil {
		t.Fatal(err)
	}

	b := browsertest.Start(t)
	p := staffPage(t, e, b, "mo@example.com", 1280)
	p.Navigate(t, e.URL+"/pages/"+page)
	hide := `document.querySelector('.wk-mod[data-comment="` + comment + `"]')`
	p.Wait(t, `document.getElementById('reconnecting').hidden && `+hide+` && getComputedStyle(`+hide+`).display !== 'none'`, 5*time.Second)
	p.Eval(t, `(`+hide+`.click(), true)`, nil)
	p.Wait(t, `document.getElementById('comment-hide').open && document.activeElement?.id === 'comment-hide-reason'`, 2*time.Second)
	typeKeys(t, p, "Spam")
	p.Eval(t, `(document.querySelector('#comment-hide [type=submit]').click(), true)`, nil)
	p.Wait(t, `!document.getElementById('comment-hide').open && `+hide+`?.textContent.trim() === 'Show'`, 5*time.Second)

	var action, kind, reason string
	if err := e.DB.R.QueryRow(`SELECT action, target_kind, reason FROM moderation_log WHERE target_id = ?`, comment).Scan(&action, &kind, &reason); err != nil {
		t.Fatalf("the hide is not in the moderation log: %v", err)
	}
	if action != "hide" || kind != "comment" || reason != "Spam" {
		t.Errorf("the log says %s %s %q", action, kind, reason)
	}
	noErrors(t, p)
}

// DM-07.1, DM-07.4: a moderator's Hide on an issue's comment asks for a
// reason too, and goes into the moderation log with it.
func TestModeratorHidesIssueComment(t *testing.T) {
	e, _ := seededDemo(t)
	var comment string
	if err := e.DB.R.QueryRow(`SELECT id FROM comments WHERE author = ? AND hidden_at IS NULL LIMIT 1`, people.GuestOf("shots-otter").ID).Scan(&comment); err != nil {
		t.Fatal(err)
	}
	b := browsertest.Start(t)
	p := staffPage(t, e, b, "mo@example.com", 1280)
	p.Navigate(t, e.URL+"/WEB-3")
	hide := `document.querySelector('#comment-` + comment + ` [data-field="chide"]')`
	p.Wait(t, `document.getElementById('reconnecting').hidden && `+hide+`?.offsetParent`, 5*time.Second)
	p.Eval(t, `(`+hide+`.click(), true)`, nil)
	p.Wait(t, `document.getElementById('issue-chide').open && document.activeElement?.id === 'issue-chide-reason'`, 2*time.Second)
	typeKeys(t, p, "Spam")
	p.Eval(t, `(document.querySelector('#issue-chide [type=submit]').click(), true)`, nil)
	p.Wait(t, `!document.getElementById('issue-chide').open && document.querySelector('#comment-`+comment+` .tk-comment__gone')`, 5*time.Second)

	var action, reason string
	if err := e.DB.R.QueryRow(`SELECT action, reason FROM moderation_log WHERE target_id = ?`, comment).Scan(&action, &reason); err != nil {
		t.Fatalf("the hide is not in the moderation log: %v", err)
	}
	if action != "hide" || reason != "Spam" {
		t.Errorf("the log says %s %q", action, reason)
	}
	noErrors(t, p)
}
