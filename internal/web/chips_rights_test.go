package web_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/web/webtest"
	"github.com/zweiundeins/tickit/internal/wiki"
)

// restrictedLink is a linked issue the reader may not read (NFR-01.2).
const restrictedLink = `<a class="issue-chip" data-state="restricted">`

const restrictedChip = `<a class="issue-chip" data-key="SEC-1" href="/SEC-1" data-state="restricted"><span class="issue-chip__key">SEC-1</span><span class="issue-chip__summary">restricted</span></a>`

// NFR-01, FR-100: a chip of an issue in a project the reader may not read
// shows its key alone, marked restricted, on a page and in a description;
// a member sees it in full. Readers of the same rights share one render
// of each view (MP-11).
func TestChipsRestricted(t *testing.T) {
	w := newEmbedWorld(t)
	e := w.e
	chips := `{"type":"paragraph","content":[{"type":"issue_chip","attrs":{"key":"SEC-1"}},{"type":"text","text":" and "},{"type":"issue_chip","attrs":{"key":"WEB-1"}}]}`
	w.commit(t, "c1", `[{"stepType":"replace","from":0,"to":0,"slice":{"content":[`+chips+`]}}]`)
	e.Do(t, tracker.SetDescription{By: wikiBy(w.ada, "d1"), Issue: w.bug, Description: json.RawMessage(`{"type":"doc","content":[` + chips + `]}`)})
	staff2 := e.Account(t, "staff2@example.com", "another long password", people.NoRole)
	e.Do(t, writer.Func(func(tx *writer.Tx) error {
		return access.SetMember(tx, access.ProjectScope(w.sec), staff2, access.Viewer, w.ada.ID, time.Now())
	}))
	guest2, member2 := webtest.Client(t), webtest.Client(t)
	webtest.Get(t, guest2, e.URL+"/")
	e.Login(t, member2, "staff2@example.com", "another long password")

	views := "pagedoc:" + w.page + ",page:" + w.page + ",issue-desc:" + w.bug
	type reader struct {
		name   string
		c      *http.Client
		member bool
	}
	for i, r := range []reader{{"guest", w.guest, false}, {"guest2", guest2, false}, {"member", w.member, true}, {"member2", member2, true}} {
		s := webtest.Listen(t, r.c, e.URL+"/stream?tab=r"+string(rune('a'+i))+"&v="+views, nil)
		for _, region := range []string{`id="page-body"`, `id="page-refs"`, `id="issue-desc-body"`} {
			f := webtest.Next(t, s, region)
			switch {
			case r.member && (!strings.Contains(f, "The secret plan") || strings.Contains(f, `data-state="restricted"`)):
				t.Errorf("%s, %s: the member's chip is not in full", r.name, region)
			case !r.member && (!restricted(f) || strings.Contains(f, "The secret plan")):
				t.Errorf("%s, %s: the outsider's chip is not restricted", r.name, region)
			}
			if !strings.Contains(f, "Fix the login") && region != `id="issue-desc-body"` {
				t.Errorf("%s, %s: an open project's chip lost its summary", r.name, region)
			}
		}
	}
	for _, prefix := range []string{"pagedoc:" + w.page + ":", "page:" + w.page + ":", "issue-desc:" + w.bug + ":"} {
		keys := 0
		for k := range e.Hub.Stats().RendersByKey {
			if strings.HasPrefix(k, prefix) {
				keys++
				if n := len(e.Hub.Watchers(k)); n != 2 {
					t.Errorf("MP-11: %s has %d watchers, not the two readers of its rights", k, n)
				}
			}
		}
		if keys != 2 {
			t.Errorf("MP-11: %d keys of %s for two sets of rights", keys, prefix)
		}
	}

	// An issue's link to a closed project's issue: neither key nor
	// summary, since a link has no key as written (NFR-01.2).
	e.Do(t, tracker.LinkIssues{By: wikiBy(w.ada, "l1"), Issue: w.bug, Type: tracker.Blocks, Other: w.secIssue(t)})
	for _, r := range []struct {
		c      *http.Client
		member bool
	}{{w.guest, false}, {w.member, true}} {
		f := webtest.Next(t, webtest.Listen(t, r.c, e.URL+"/stream?tab=li&v=issue:"+w.bug, nil), "Remove the link to ")
		if r.member != strings.Contains(f, "The secret plan") || r.member != strings.Contains(f, "Remove the link to SEC-1") {
			t.Errorf("NFR-01: the link as a member (%v) sees it", r.member)
		}
		if !r.member && (!strings.Contains(f, restrictedLink) || strings.Contains(f, "SEC-1")) {
			t.Error("NFR-01.2: the link shows the outsider the closed project's key")
		}
	}

	url := wiki.PageURL("ENG", w.page, "Notes")
	if _, html := webtest.Get(t, w.guest, e.URL+url); !strings.Contains(html, restrictedChip) || strings.Contains(html, "The secret plan") {
		t.Error("NFR-01: the page as the guest loads it shows the closed project's issue")
	}
	if _, html := webtest.Get(t, w.member, e.URL+url); !strings.Contains(html, "The secret plan") {
		t.Error("the page as the member loads it lacks the chip's summary")
	}
	if _, html := webtest.Get(t, w.guest, e.URL+"/WEB-1"); !strings.Contains(html, restrictedChip) || strings.Contains(html, "The secret plan") {
		t.Error("NFR-01: the description as the guest loads it shows the closed project's issue")
	}
	if _, html := webtest.Get(t, w.guest, e.URL+"/spaces/ENG/pages/"+w.page+"/edit"); !strings.Contains(html, `&#34;SEC-1&#34;:{&#34;state&#34;:&#34;restricted&#34;}`) || strings.Contains(html, "The secret plan") {
		t.Error("NFR-01: the editor's chips show the guest the closed project's issue")
	}

	// NFR-01.2: a restricted chip keeps the key as written after its
	// project's key changes (FR-07) and after the issue moves (FR-29).
	secIssue := w.secIssue(t)
	e.Do(t, tracker.ChangeProjectKey{By: wikiBy(w.ada, "k1"), Project: w.sec, Key: "SECX"})
	check := func(when, leak, key string) {
		t.Helper()
		for _, path := range []string{url, "/WEB-1"} {
			if _, html := webtest.Get(t, w.guest, e.URL+path); !strings.Contains(html, restrictedChip) || strings.Contains(html, leak) {
				t.Errorf("NFR-01.2: %s, %s shows the guest %s", when, path, leak)
			}
		}
		// TICK-17: the links, their Remove buttons and the history name
		// the key now nowhere, on the page, in its frame and in the API.
		_, html := webtest.Get(t, w.guest, e.URL+"/WEB-1")
		f := webtest.Next(t, webtest.Listen(t, w.guest, e.URL+"/stream?tab=lk"+key+"&v=issue:"+w.bug, nil), restrictedLink)
		for what, s := range map[string]string{"page": html, "frame": f} {
			if i := strings.Index(s, key); i >= 0 {
				t.Errorf("NFR-01.2: %s, the issue's %s shows the guest %s: %s", when, what, key, s[max(0, i-120):i+len(key)])
			}
		}
		if !strings.Contains(html, "added blocks "+tracker.RestrictedIssue+" to the links") {
			t.Errorf("NFR-01.2: %s, the history does not name the link restricted", when)
		}
	}
	check("after the key change", `data-key="SEC-1" href="/SECX-1"`, "SECX")
	var hid string
	e.Do(t, writer.Func(func(tx *writer.Tx) error {
		b, err := tracker.CreateProject{By: wikiBy(w.ada, "p3"), Key: "HID", Name: "Hidden"}.ApplyResult(tx)
		var m map[string]string
		json.Unmarshal(b, &m)
		hid = m["id"]
		return err
	}))
	e.Do(t, tracker.MoveToProject{By: wikiBy(w.ada, "m1"), Issue: secIssue, Project: hid})
	check("after the move", `data-key="SEC-1" href="/HID-1"`, "HID-")
}

// restricted says whether html holds SEC-1's chip marked restricted, as
// docnodes renders it in a document or ui.IssueChip in a list.
func restricted(html string) bool {
	if strings.Contains(html, restrictedChip) {
		return true
	}
	i := strings.Index(html, `data-key="SEC-1" href="/SEC-1" data-state="restricted">`)
	return i >= 0 && strings.Contains(html[i:], `<span class="issue-chip__summary">restricted</span>`)
}

// secIssue is SEC-1's id.
func (w *embedWorld) secIssue(t *testing.T) string {
	t.Helper()
	var id string
	if err := w.e.DB.R.QueryRow(`SELECT id FROM issues WHERE key = 'SEC-1'`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// NFR-01.2, FR-102, FR-07.2: a page's Linked issues aside draws a linked
// issue the reader may not read without key or summary, and a readable one
// by its key now, once, whether the body names it by an old key or not.
func TestPageAsideLinks(t *testing.T) {
	w := newEmbedWorld(t)
	e := w.e
	w.commit(t, "c1", `[{"stepType":"replace","from":0,"to":0,"slice":{"content":[{"type":"paragraph","content":[{"type":"issue_chip","attrs":{"key":"WEB-1"}}]}]}}]`)
	e.Do(t, tracker.LinkPage{By: wikiBy(w.ada, "lp1"), Issue: w.secIssue(t), Page: w.page, Title: "Notes"})
	e.Do(t, tracker.LinkPage{By: wikiBy(w.ada, "lp2"), Issue: w.bug, Page: w.page, Title: "Notes"})
	var web string
	if err := e.DB.R.QueryRow(`SELECT id FROM projects WHERE key = 'WEB'`).Scan(&web); err != nil {
		t.Fatal(err)
	}
	e.Do(t, tracker.ChangeProjectKey{By: wikiBy(w.ada, "k1"), Project: w.sec, Key: "SECX"})
	e.Do(t, tracker.ChangeProjectKey{By: wikiBy(w.ada, "k2"), Project: web, Key: "WEX"})
	_, html := webtest.Get(t, w.guest, e.URL+wiki.PageURL("ENG", w.page, "Notes"))
	i := strings.Index(html, `id="page-refs"`)
	if i < 0 {
		t.Fatal("the page has no aside")
	}
	aside := html[i:]
	aside = aside[:strings.Index(aside, "</aside>")]
	if strings.Contains(aside, "SEC") || !strings.Contains(aside, restrictedLink) {
		t.Errorf("NFR-01.2: the aside names the closed project's issue: %s", aside)
	}
	if n := strings.Count(aside, `data-key="WEX-1"`); n != 1 || strings.Contains(aside, "WEB-1") {
		t.Errorf("FR-07.2: the aside shows WEX-1 %d times, or by its old key: %s", n, aside)
	}
}
