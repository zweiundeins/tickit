package web_test

import (
	"encoding/json"
	"html"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/markup"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/recent"
	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/views"
	"github.com/zweiundeins/tickit/internal/web/webtest"
)

// FR-38: the list shows when an issue was resolved, sorts by it and
// filters by the day it was resolved; an open issue matches no such day.
func TestListResolved(t *testing.T) {
	e := newList(t)
	c := webtest.Client(t)
	// newList's issues are made up to 1000 minutes ago, so WEB-3 resolved today or yesterday.
	from, to := time.Now().UTC().AddDate(0, 0, -1).Format(time.DateOnly), time.Now().UTC().Format(time.DateOnly)
	if got := e.list(c, "resolved_from="+from+"&resolved_to="+to); !slices.Equal(got, []string{"WEB-3"}) {
		t.Errorf("resolved since yesterday: %v, want WEB-3", got)
	}
	if got := e.list(c, "resolved_to=2000-01-01"); len(got) != 0 {
		t.Errorf("resolved before 2000: %v, want none", got)
	}
	if got := e.list(c, "sort=resolved&dir=asc"); len(got) != 4 || got[0] != "WEB-3" {
		t.Errorf("by resolved: %v, the resolved issue first and the open ones last", got)
	}
	_, page := webtest.Get(t, c, e.URL+"/issues?project=WEB")
	for _, want := range []string{">Resolved<", `name="resolved_from"`, `name="resolved_to"`, "Not resolved"} {
		if !strings.Contains(page, want) {
			t.Errorf("the list has no %q", want)
		}
	}
}

// FR-23.2, FR-25.2: labels in the list and on cards link to the list of
// their issues, and an overdue issue says "Overdue" in text beside its
// icon, not only in colour.
func TestLabelsAndOverdue(t *testing.T) {
	e := newList(t)
	e.issue("WEB-4", tracker.CreateIssue{Project: e.web, Summary: "Late & loud", Due: "2020-01-02", Labels: []string{"a&b"}})
	c := webtest.Client(t)
	_, list := webtest.Get(t, c, e.URL+"/issues?project=WEB")
	_, board := webtest.Get(t, c, e.URL+"/projects/WEB/board")
	for name, page := range map[string]string{"list": list, "board": board} {
		for _, want := range []string{
			`class="tk-label" data-hue="`, `href="/issues?label=ux"`, `href="/issues?label=a%26b"`,
			`<b>Overdue</b>`,
		} {
			if !strings.Contains(page, want) {
				t.Errorf("%s: no %q", name, want)
			}
		}
	}
	if code, _ := webtest.Get(t, c, e.URL+"/issues?label=a%26b"); code != http.StatusOK {
		t.Errorf("the label's list: %d", code)
	}
	if got := e.list(c, "label=a%26b"); !slices.Equal(got, []string{"WEB-4"}) {
		t.Errorf("label a&b: %v", got)
	}
}

// QA (FR-28.1, FR-137.2): a guest is not offered "Delete issue", which
// only a project's Admin, a moderator or a site admin may use; the
// document decides it, and the issue's shared region is the same for all.
func TestDeleteOfferedToThoseWhoMay(t *testing.T) {
	e := newList(t)
	guest := webtest.Client(t)
	hide := `.tk-issue .tk-issue__main [data-del]{display:none}`
	_, page := webtest.Get(t, guest, e.URL+"/WEB-1")
	if !strings.Contains(page, hide) {
		t.Errorf("a guest's issue page offers Delete issue")
	}
	if !strings.Contains(page, `data-pid="`+e.web+`"`) || !strings.Contains(page, `data-del`) {
		t.Errorf("the issue's region has no project or no delete item")
	}
	_, list := webtest.Get(t, guest, e.URL+"/issues?project=WEB")
	if !strings.Contains(list, hide) {
		t.Errorf("a guest's list offers Delete issue in the panel")
	}
	e.Account(t, "mod@example.com", "a long password 1", people.Moderator)
	mod := webtest.Client(t)
	e.Login(t, mod, "mod@example.com", "a long password 1")
	for _, path := range []string{"/WEB-1", "/issues?project=WEB", "/projects/WEB/board"} {
		if _, p := webtest.Get(t, mod, e.URL+path); strings.Contains(p, `[data-del]{display:none}`) {
			t.Errorf("%s: a moderator is not offered Delete issue", path)
		}
	}
}

// FR-56.2: a saved filter feeds the board's quick filter: the Filters
// menu above the board offers it with its quick parts, and the board's
// page and its view apply what it adds (here, its categories).
func TestBoardSavedFilter(t *testing.T) {
	e := newList(t)
	id := e.result(tracker.SaveFilter{By: e.by(e.ada), Name: "Not done yet", Filter: tracker.Filter{Categories: []tracker.Category{tracker.ToDo, tracker.InProgress}, Labels: []string{"ux"}}})
	c := webtest.Client(t)
	_, page := webtest.Get(t, c, e.URL+"/projects/WEB/board")
	for _, want := range []string{`id="board-saved"`, `data-v="` + id + `"`, `data-filter="saved"`, `data-name="Not done yet"`, `data-l="ux"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the board's Filters menu has no %q", want)
		}
	}
	if !strings.Contains(page, `id="c-WEB-3"`) {
		t.Fatalf("WEB-3 is not on the unfiltered board")
	}
	_, page = webtest.Get(t, c, e.URL+"/projects/WEB/board?filter="+id)
	if strings.Contains(page, `id="c-WEB-3"`) || !strings.Contains(page, `id="c-WEB-1"`) || !strings.Contains(page, `id="c-WEB-2"`) {
		t.Errorf("the saved filter's categories do not apply to the board's page")
	}
	if !strings.Contains(page, `data-arg="WEB.f`+id+`"`) || !strings.Contains(page, "Not done yet") {
		t.Errorf("the board's page does not name the saved filter")
	}
	ev := webtest.Listen(t, c, e.URL+"/stream?tab=tabsf&v=board:WEB.f"+id, nil)
	frame := webtest.Next(t, ev, `id="board-lanes"`)
	if strings.Contains(frame, `id="c-WEB-3"`) || !strings.Contains(frame, `id="c-WEB-2"`) {
		t.Errorf("the board view with the saved filter shows the wrong cards")
	}
	// A saved filter that no longer exists filters nothing.
	ev2 := webtest.Listen(t, c, e.URL+"/stream?tab=tabsg&v=board:WEB.f01920000-0000-7000-8000-00000000ffff", nil)
	if frame := webtest.Next(t, ev2, `id="board-lanes"`); !strings.Contains(frame, `id="c-WEB-3"`) {
		t.Errorf("an unknown saved filter hides cards")
	}
}

type namesOnly map[string]string

func (namesOnly) Issue(string) bool                 { return false }
func (n namesOnly) Person(id string) (string, bool) { s, ok := n[id]; return s, ok }
func (namesOnly) Page(string) (string, bool)        { return "", false }
func (namesOnly) Image(string) bool                 { return false }

// FR-67.2: a mention shows the person's face and name and links to their
// page, which shows their face, name, issues and what they did; the text
// to edit names them, not their ids (QA: "@g-m3z2…" in the draft).
func TestMentionsAndPersonPage(t *testing.T) {
	e := newList(t)
	body, err := markup.ParseMode("Over to @"+e.bo.ID+" for the login.", namesOnly{e.bo.ID: e.bo.Name}, markup.Comment)
	if err != nil {
		t.Fatal(err)
	}
	e.Do(t, tracker.AddComment{By: e.by(e.ada), Issue: e.ids["WEB-1"], Body: body})
	c := webtest.Client(t)
	_, page := webtest.Get(t, c, e.URL+"/WEB-1")
	for _, want := range []string{
		`<a class="mention" data-person="` + e.bo.ID + `" href="/people/` + e.bo.ID + `" data-face><span class="tk-av tk-av--xs"`,
		`</svg></span>` + html.EscapeString(e.bo.Name) + `</a>`,
		`Over to @` + html.EscapeString(e.bo.Name) + ` for the login.`, // the comment's markup to edit
		`<span hidden data-id="` + e.bo.ID + `" data-name="` + html.EscapeString(e.bo.Name) + `"></span>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the issue page has no %q", want)
		}
	}
	if strings.Contains(page, "@"+e.bo.ID+" ") {
		t.Errorf("the comment's markup shows the mention's id")
	}

	code, pp := webtest.Get(t, c, e.URL+"/people/"+e.bo.ID)
	if code != http.StatusOK {
		t.Fatalf("/people/%s: %d", e.bo.ID, code)
	}
	for _, want := range []string{"<h1>" + html.EscapeString(e.bo.Name) + "</h1>", `class="tk-av tk-av--lg"`, "Fix the login", "Crash on start", `data-views`} {
		if want == "data-views" {
			want = "profile:" + e.bo.ID
		}
		if !strings.Contains(pp, want) {
			t.Errorf("Bo's page has no %q", want)
		}
	}
	_, ap := webtest.Get(t, c, e.URL+"/people/"+e.ada.ID)
	if !strings.Contains(ap, "Search_box") || !strings.Contains(ap, "Cart 100% broken") || !strings.Contains(ap, "commented on") {
		t.Errorf("Ada's page lacks what she reported or did")
	}
	for _, bad := range []string{"/people/nope", "/people/a-01920000-0000-7000-8000-000000000001"} {
		if code, _ := webtest.Get(t, c, e.URL+bad); code != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", bad, code)
		}
	}
	// The page is live: a new issue assigned to Bo shows in its next frame.
	ev := webtest.Listen(t, c, e.URL+"/stream?tab=tabpp&v=profile:"+e.bo.ID, nil)
	webtest.Next(t, ev, `id="person-page"`)
	e.issue("WEB-9", tracker.CreateIssue{Project: e.web, Summary: "Bo's new one", Assignee: e.bo.ID})
	webtest.Next(t, ev, "Bo&#39;s new one")
}

// FR-102: "Link page" on an issue picks a page by search and links it;
// the issue lists it beside the pages that mention it, the page lists the
// issue under "Linked issues", both in the next frame; unlinking takes
// it off both.
func TestLinkPage(t *testing.T) {
	e := startWiki(t)
	c := webtest.Client(t)
	webtest.Get(t, c, e.URL+"/")
	space, home := wikiSpace(t, e, c, "ENG")
	page := wikiPage(t, e, c, space, home, "Release plan")
	ada := people.Seeded[0]
	e.Do(t, people.SeedPeople{At: time.Now()})
	var issue string
	e.Do(t, writer.Func(func(tx *writer.Tx) error {
		b, err := tracker.CreateProject{By: wikiBy(ada, "p1"), Key: "WEB", Name: "Web", Open: true}.ApplyResult(tx)
		if err != nil {
			return err
		}
		var m map[string]string
		json.Unmarshal(b, &m)
		b, err = tracker.CreateIssue{By: wikiBy(ada, "i1"), Project: m["id"], Type: tracker.Bug, Summary: "Fix the login"}.ApplyResult(tx)
		json.Unmarshal(b, &m)
		issue = m["id"]
		return err
	}))
	if code, pick := webtest.Get(t, c, e.URL+"/issues/link-page?q=release"); code != http.StatusOK || !strings.Contains(pick, `data-field="pagelink" data-value="`+page+`"`) {
		t.Fatalf("the page search: %d %.300s", code, pick)
	}
	issueView := webtest.Listen(t, c, e.URL+"/stream?tab=itab&v=issue:"+issue, nil)
	webtest.Next(t, issueView, `No page shows or links this issue yet`)
	pageView := webtest.Listen(t, c, e.URL+"/stream?tab=ptab&v=page:"+page, nil)
	webtest.Next(t, pageView, `id="`+views.PageRefsID+`"`)
	if code, _ := act(t, e, c, "/cmd/issues/"+issue+"/pagelink", "tab1", map[string]any{"value": page, "seen": 1 << 40}); code != http.StatusNoContent {
		t.Fatalf("pagelink: %d", code)
	}
	webtest.Next(t, issueView, `<span class="tk-issue__wording">linked</span><a class="page-link" data-page="`+page+`"`)
	webtest.Next(t, pageView, `Linked issues`)
	// A second link of the same page is refused next to the field.
	act(t, e, c, "/cmd/issues/"+issue+"/pagelink", "tab1", map[string]any{"value": page, "seen": 1 << 40})
	// The issue follows the linked page's title.
	act(t, e, c, "/cmd/pages/rename", "tab1", map[string]any{"page": page, "title": "Launch plan"})
	webtest.Next(t, issueView, `>Launch plan</a>`)
	if _, history := webtest.Get(t, c, e.URL+"/WEB-1"); !strings.Contains(history, "added Release plan to the linked pages") {
		t.Errorf("the history does not say who linked the page")
	}
	if code, _ := act(t, e, c, "/cmd/issues/"+issue+"/pageunlink", "tab1", map[string]any{"value": page, "seen": 1 << 40}); code != http.StatusNoContent {
		t.Fatalf("pageunlink: %d", code)
	}
	webtest.Next(t, issueView, `No page shows or links this issue yet`)
	webtest.Next(t, pageView, `aria-label="Links"></aside>`) // no linked issue any more
	// A page that is no page is refused, not linked.
	if code, _ := act(t, e, c, "/cmd/issues/"+issue+"/pagelink", "tab1", map[string]any{"value": tracker.NewID(), "seen": 1 << 40}); code != http.StatusNoContent {
		t.Errorf("a link to no page: %d, want 204 and a refusal", code)
	}
}

// FR-59.1: an issue's page posts the view once as it opens (GET never
// writes); the home page lists what the person viewed, newest first,
// live; a person keeps the newest 20, and the sweep drops old ones.
func TestRecentlyViewed(t *testing.T) {
	e := newList(t)
	c := webtest.Client(t)
	_, page := webtest.Get(t, c, e.URL+"/WEB-2")
	if !strings.Contains(page, `data-kind="issue" data-subject="`+e.ids["WEB-2"]+`"`) {
		t.Fatalf("the issue page does not post its view")
	}
	_, home := webtest.Get(t, c, e.URL+"/")
	if !strings.Contains(home, "Recently viewed") || !strings.Contains(home, "Issues and pages you open show here.") {
		t.Fatalf("the home page has no empty Recently viewed")
	}
	ev := webtest.Listen(t, c, e.URL+"/stream?tab=htab&v=home:", nil)
	webtest.Next(t, ev, `id="home-work"`)
	seen := func(key string) int {
		code, _ := act(t, e.Env, c, "/cmd/notify/seen", "tab1", map[string]any{"subject": e.ids[key], "kind": "issue"})
		return code
	}
	if code := seen("WEB-2"); code != http.StatusNoContent {
		t.Fatalf("seen: %d", code)
	}
	frame := webtest.Next(t, ev, "Cart 100% broken")
	if !strings.Contains(frame, `id="home-viewed"`) {
		t.Errorf("the home view does not list the viewed issue")
	}
	seen("WEB-1")
	frame = webtest.Next(t, ev, "Fix the login")
	if strings.Index(frame, "Fix the login") > strings.Index(frame, "Cart 100% broken") {
		t.Errorf("the newest view is not first")
	}
	for _, tc := range []struct {
		body map[string]any
		want int
	}{
		{map[string]any{"subject": e.ids["WEB-1"], "kind": "board"}, http.StatusBadRequest},
		{map[string]any{"subject": tracker.NewID(), "kind": "issue"}, http.StatusNotFound},
		{map[string]any{"subject": tracker.NewID(), "kind": "page"}, http.StatusNotFound},
	} {
		if code, _ := act(t, e.Env, c, "/cmd/notify/seen", "tab1", tc.body); code != tc.want {
			t.Errorf("%v: %d, want %d", tc.body, code, tc.want)
		}
	}
	// The newest 20 stay; the sweep drops views older than 30 days.
	for range 25 {
		e.issue("", tracker.CreateIssue{Project: e.web, Summary: "More"})
		e.Do(t, recent.Record{By: e.by(e.ada), Kind: recent.Issue, Subject: e.ids[""]})
	}
	count := func() (n int) {
		e.DB.R.QueryRow(`SELECT count(*) FROM recent_views WHERE person_id = ?`, e.ada.ID).Scan(&n)
		return n
	}
	if n := count(); n != recent.Keep {
		t.Errorf("Ada keeps %d views, want %d", n, recent.Keep)
	}
	e.Do(t, recent.Sweep{At: time.Now().Add(recent.TTL + time.Hour)})
	if n := count(); n != 0 {
		t.Errorf("the sweep left %d old views", n)
	}
}

// FR-157.3: the issue page shows its ref among the details.
func TestIssuePageRef(t *testing.T) {
	e := newList(t)
	ref := "ops-check:nats-server"
	e.Do(t, tracker.UpdateIssue{By: e.by(e.ada), Issue: e.ids["WEB-1"], Seen: tracker.AnyVersion, Edits: []tracker.FieldEdit{{Field: tracker.FieldRef, Text: ref}}})
	_, page := webtest.Get(t, webtest.Client(t), e.URL+"/WEB-1")
	if !strings.Contains(page, `<dt>Ref</dt><dd><code class="mono">`+ref+`</code></dd>`) {
		i := strings.Index(page, `id="issue-side"`)
		t.Errorf("the issue page shows no ref: %.1500s", page[max(i, 0):])
	}
}

// FR-157.7: the issue page shows the session once its project uses
// sessions, and no empty field before; FR-157.9: the list offers a Session
// filter then, and filters by session=.
func TestIssuePageSession(t *testing.T) {
	e := newList(t)
	c := webtest.Client(t)
	_, page := webtest.Get(t, c, e.URL+"/WEB-2")
	if strings.Contains(page, `<dt>Session</dt>`) {
		t.Error("FR-157.7: a project without sessions shows the field")
	}
	if _, list := webtest.Get(t, c, e.URL+"/issues"); strings.Contains(list, `data-sec="session"`) {
		t.Error("FR-157.9: the list offers a Session filter without sessions")
	}
	e.Do(t, tracker.SetSession{By: e.by(e.ada), Issue: e.ids["WEB-1"], Seen: tracker.AnyVersion, Session: "tickit"})
	_, page = webtest.Get(t, c, e.URL+"/WEB-1")
	if !strings.Contains(page, `<dt>Session</dt>`) || !strings.Contains(page, `<span hidden id="issue-src-session">tickit</span>`) || !strings.Contains(page, `id="issue-edit-session"`) {
		i := strings.Index(page, `id="issue-side"`)
		t.Errorf("FR-157.7: the issue page shows no session: %.2000s", page[max(i, 0):])
	}
	if _, page := webtest.Get(t, c, e.URL+"/WEB-2"); !strings.Contains(page, `<dt>Session</dt>`) {
		t.Error("FR-157.7: another issue of the project shows no session field")
	}
	if _, page := webtest.Get(t, c, e.URL+"/APP-1"); strings.Contains(page, `<dt>Session</dt>`) {
		t.Error("FR-157.7: a project without sessions shows the field")
	}
	_, list := webtest.Get(t, c, e.URL+"/issues?session=tickit")
	if !strings.Contains(list, `data-sec="session"`) || !strings.Contains(list, `value="tickit"`) || !strings.Contains(list, "Fix the login") || strings.Contains(list, "Crash on start") {
		t.Error("FR-157.9: the list by session")
	}
	if _, list := webtest.Get(t, c, e.URL+"/issues?session=none"); strings.Contains(list, "Fix the login") || !strings.Contains(list, "Crash on start") {
		t.Error("FR-157.9: the list without a session")
	}
}
