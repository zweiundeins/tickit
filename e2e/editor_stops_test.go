package e2e

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/zweiundeins/prosemirror-go"

	"github.com/zweiundeins/tickit/internal/browsertest"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tabs"
	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/wiki"
)

// MP-14.1: once a moderator lifts a guest's pause, the editor sends again
// and the page leaves "Not saved" without a reload.
func TestEditorResumes(t *testing.T) {
	s := newRealServer(t)
	page, edit := s.wikiPage(t)
	b := browsertest.Start(t)
	p := b.NewPage(t, 1000, 700)
	p.Navigate(t, edit)
	editorReady(t, p)
	typeText(t, p, "fine ")
	waitFor(t, 10*time.Second, func() bool { return headText(t, s, page) == "fine " })
	var me string
	p.Eval(t, `document.head.innerHTML.match(/data-who="(g-[a-z2-7]{20})"/)[1]`, &me)
	mo := people.Person{ID: "a-0192d000-0000-7000-8000-00000000000m", Kind: people.Account, Role: people.Moderator, Name: "Mo"}
	if err := s.do(s.site.Demo().Block(tabs.By{Actor: mo, Op: "b1", At: time.Now()}, me, "spam")); err != nil {
		t.Fatal(err)
	}
	typeText(t, p, "blocked")
	p.Wait(t, `document.getElementById('editor').editor?.stopped === 'readonly'`, 10*time.Second)
	if err := s.do(s.site.Demo().Unblock(tabs.By{Actor: mo, Op: "b2", At: time.Now()}, me)); err != nil {
		t.Fatal(err)
	}
	typeText(t, p, " again")
	var st editorState
	defer func() {
		if t.Failed() {
			p.Eval(t, readEditor, &st)
			t.Logf("editor %+v; server %q", st, headText(t, s, page))
		}
	}()
	p.Wait(t, `!document.getElementById('editor').editor?.stopped && ![...document.querySelectorAll('.wk-stopped')].some(d => d.style.display !== 'none')`, 10*time.Second)
	waitFor(t, 10*time.Second, func() bool { return strings.HasSuffix(headText(t, s, page), "again") })
	var hidden bool
	p.Eval(t, `document.getElementById('editor').shadowRoot.getElementById('notice').hidden`, &hidden)
	if !hidden {
		t.Error("the editor still says the changes are paused")
	}
	p.Wait(t, `[...document.querySelectorAll('.wk-status > span')].filter(s => s.style.display !== 'none').map(s => s.textContent.trim()).join('|') === 'Saved'`, 5*time.Second)
}

// MP-05.5: a page moved to the trash while every change of the editor
// was saved says so: "Your changes are saved", and no "Copy my text".
func TestEditorStoppedSaved(t *testing.T) {
	s := newRealServer(t)
	page, edit := s.wikiPage(t)
	b := browsertest.Start(t)
	p := b.NewPage(t, 1000, 700)
	p.Navigate(t, edit)
	editorReady(t, p)
	typeText(t, p, "kept")
	waitFor(t, 10*time.Second, func() bool { return headText(t, s, page) == "kept" })
	p.Wait(t, `document.getElementById('editor').editor?.session.unsaved() === 0`, 5*time.Second)
	if err := s.do(wiki.TrashPage{By: tabs.By{Actor: people.Seeded[0], Op: "t1", At: time.Now()}, Page: page}); err != nil {
		t.Fatal(err)
	}
	p.Wait(t, `document.getElementById('editor').editor?.stopped === 'gone'`, 10*time.Second)
	var shown, notice string
	p.Eval(t, `[...document.querySelectorAll('.wk-stopped')].filter(d => d.style.display !== 'none').map(d => d.textContent.replace(/\s+/g, ' ').trim()).join('|')`, &shown)
	p.Eval(t, `document.getElementById('editor').shadowRoot.getElementById('notice').textContent.replace(/\s+/g, ' ').trim()`, &notice)
	if !strings.Contains(shown, "Your changes are saved") || strings.Contains(shown, "not saved") || strings.Contains(notice, "not saved") || strings.Contains(notice, "Copy my text") {
		t.Errorf("above the editor %q; in it %q", shown, notice)
	}
}

// descText is the text of an issue's description on the server.
func descText(t *testing.T, s *realServer, issue string) string {
	t.Helper()
	var head tracker.DescHead
	if err := s.db.View(context.Background(), func(tx *sql.Tx) (err error) {
		head, err = tracker.DescriptionHead(context.Background(), tx, issue)
		return err
	}); err != nil {
		return ""
	}
	b, _ := prosemirror.MarshalDoc(head.Doc)
	return docText(string(b))
}

// openDesc opens the issue CO-1's description in its editor.
func openDesc(t *testing.T, s *realServer) *browsertest.Page {
	t.Helper()
	p := browsertest.Start(t).NewPage(t, 1000, 700)
	p.Navigate(t, s.URL+"/CO-1")
	p.Wait(t, `document.querySelector('#issue-desc [data-act="desc-edit"]') && !document.querySelector('#issue-desc [data-act="desc-edit"]').disabled`, 10*time.Second)
	p.Eval(t, `(document.querySelector('#issue-desc [data-act="desc-edit"]').click(), true)`, nil)
	editorReady(t, p)
	return p
}

// MP-14.1 (d066d59): once a moderator lifts a guest's pause, the issue's
// description editor sends again, lith-coedit's resume, and the page
// leaves "Not saved" without a reload.
func TestDescriptionResumes(t *testing.T) {
	s := newRealServer(t)
	id := s.descIssue(t)
	p := openDesc(t, s)
	typeText(t, p, "fine ")
	waitFor(t, 10*time.Second, func() bool { return strings.Contains(descText(t, s, id), "fine ") })
	var me string
	p.Eval(t, `document.head.innerHTML.match(/data-who="(g-[a-z2-7]{20})"/)[1]`, &me)
	mo := people.Person{ID: "a-0192d000-0000-7000-8000-00000000000m", Kind: people.Account, Role: people.Moderator, Name: "Mo"}
	if err := s.do(s.site.Demo().Block(tabs.By{Actor: mo, Op: "b1", At: time.Now()}, me, "spam")); err != nil {
		t.Fatal(err)
	}
	typeText(t, p, "blocked")
	p.Wait(t, `document.getElementById('editor').editor?.stopped === 'readonly'`, 10*time.Second)
	p.Wait(t, `[...document.querySelectorAll('.tk-issue__descbar .wk-status > span')].filter(s => s.style.display !== 'none').map(s => s.textContent.trim()).join('|') === 'Not saved'`, 5*time.Second)
	if err := s.do(s.site.Demo().Unblock(tabs.By{Actor: mo, Op: "b2", At: time.Now()}, me)); err != nil {
		t.Fatal(err)
	}
	typeText(t, p, " again")
	p.Wait(t, `!document.getElementById('editor').editor?.stopped && ![...document.querySelectorAll('.wk-stopped')].some(d => d.style.display !== 'none')`, 10*time.Second)
	waitFor(t, 10*time.Second, func() bool { return strings.Contains(descText(t, s, id), "again") })
	p.Wait(t, `[...document.querySelectorAll('.tk-issue__descbar .wk-status > span')].filter(s => s.style.display !== 'none').map(s => s.textContent.trim()).join('|') === 'Saved'`, 5*time.Second)
}

// MP-05.5 (US-103 for descriptions): an issue deleted while every change
// to its description was saved says "Your changes are saved", with no
// "not saved" and no "Copy my text".
func TestDescriptionStoppedSaved(t *testing.T) {
	s := newRealServer(t)
	id := s.descIssue(t)
	p := openDesc(t, s)
	typeText(t, p, "kept")
	waitFor(t, 10*time.Second, func() bool { return strings.Contains(descText(t, s, id), "kept") })
	p.Wait(t, `document.getElementById('editor').editor?.session.unsaved() === 0`, 5*time.Second)
	if err := s.do(tracker.DeleteIssue{By: tabs.By{Actor: people.Seeded[0], Op: "d1", At: time.Now()}, Issue: id}); err != nil {
		t.Fatal(err)
	}
	p.Wait(t, `document.getElementById('editor')?.editor?.stopped === 'gone'`, 10*time.Second)
	var shown, said string
	p.Eval(t, `[...document.querySelectorAll('.wk-stopped')].filter(d => d.style.display !== 'none').map(d => d.textContent.replace(/\s+/g, ' ').trim()).join('|')`, &shown)
	p.Eval(t, `document.querySelector('.tk-issue__desceditor [role=alert]').textContent`, &said)
	if !strings.Contains(shown, "Your changes are saved") || strings.Contains(shown, "not saved") || strings.Contains(shown, "Copy my text") || strings.Contains(said, "not saved") {
		t.Errorf("the notice %q; the alert %q", shown, said)
	}
}
