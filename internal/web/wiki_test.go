package web_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zweiundeins/lith/events"
	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tabs"
	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/web/webtest"
	"github.com/zweiundeins/tickit/internal/wiki"
)

// One store of the tracker's and the wiki's parts, bound as cmd/tickit
// binds them, so the wiki's projector of issue events runs (FR-100.2).
// It binds again on every call: another test may have bound the tracker
// to a store of its own since.
func wikiStore() *events.Store {
	st := wikiParts()
	tracker.Bind(st)
	wiki.Bind(st)
	return st
}

var wikiParts = sync.OnceValue(func() *events.Store {
	return events.Must(events.New(append(tracker.Parts(), wiki.Parts()...)...))
})

func startWiki(t testing.TB) *webtest.Env {
	t.Helper()
	st := wikiStore()
	tracker.Bind(st) // again: a test before may have bound another store, and unbound it
	wiki.Bind(st)
	return webtest.StartWith(t, webtest.Options{Store: st})
}

var gotoRe = regexp.MustCompile(`"_goto":"([^"]+)"`)

// act posts an action and returns its status and body.
func act(t *testing.T, e *webtest.Env, c *http.Client, path, tab string, fields map[string]any) (int, string) {
	t.Helper()
	if fields == nil {
		fields = map[string]any{}
	}
	fields["tab"] = tab
	if _, ok := fields["op"]; !ok {
		fields["op"] = fmt.Sprintf("op%d", opCount.Add(1))
	}
	b, _ := json.Marshal(fields)
	return webtest.Post(t, c, e.URL+path, string(b))
}

var opCount atomicInt

type atomicInt struct {
	mu sync.Mutex
	n  int
}

func (a *atomicInt) Add(d int) int { a.mu.Lock(); defer a.mu.Unlock(); a.n += d; return a.n }

// wikiSpace creates a space through its action and returns its key's
// address, its id and its home page.
func wikiSpace(t *testing.T, e *webtest.Env, c *http.Client, key string) (space, home string) {
	t.Helper()
	code, body := act(t, e, c, "/cmd/spaces/create", "tab1", map[string]any{"key": key, "name": key + " space", "description": "Notes"})
	if m := gotoRe.FindStringSubmatch(body); code != http.StatusOK || m == nil || m[1] != "/spaces/"+key {
		t.Fatalf("create space: %d %s", code, body)
	}
	e.DB.View(context.Background(), func(tx *sql.Tx) error {
		sp, err := wiki.SpaceByKey(context.Background(), tx, key)
		space, home = sp.ID, sp.Home
		return err
	})
	return space, home
}

func wikiPage(t *testing.T, e *webtest.Env, c *http.Client, space, parent, title string) string {
	t.Helper()
	code, body := act(t, e, c, "/cmd/pages/create", "tab1", map[string]any{"space": space, "parent": parent, "title": title, "template": "Meeting notes"})
	m := regexp.MustCompile(`"_goto":"/pages/([^/]+)/edit"`).FindStringSubmatch(body)
	if code != http.StatusOK || m == nil {
		t.Fatalf("create page %q: %d %s", title, code, body)
	}
	return m[1]
}

// FR-75, FR-76, FR-80, FR-81: spaces and pages through their actions and
// addresses.
func TestWikiPages(t *testing.T) {
	e := startWiki(t)
	c := webtest.Client(t)
	webtest.Get(t, c, e.URL+"/")
	space, home := wikiSpace(t, e, c, "ENG")
	if code, page := webtest.Get(t, c, e.URL+"/spaces"); code != http.StatusOK || !strings.Contains(page, "ENG space") {
		t.Errorf("spaces: %d", code)
	}
	if code, page := webtest.Get(t, c, e.URL+"/spaces/ENG"); code != http.StatusOK || !strings.Contains(page, `id="page-tree"`) || !strings.Contains(page, `<h1 class="wk-title">ENG space</h1>`) {
		t.Errorf("space home: %d", code)
	}
	if code, _ := webtest.Get(t, c, e.URL+"/spaces/eng"); code != http.StatusFound {
		t.Errorf("a key in lower case: %d", code)
	}
	id := wikiPage(t, e, c, space, home, "Weekly sync")
	url := "/spaces/ENG/pages/" + id + "/weekly-sync"
	for _, from := range []string{"/pages/" + id, "/spaces/ENG/pages/" + id, "/spaces/ENG/pages/" + id + "/old-title"} {
		res, err := c.Get(e.URL + from)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusFound || res.Header.Get("Location") != url {
			t.Errorf("%s: %d to %q", from, res.StatusCode, res.Header.Get("Location"))
		}
	}
	code, page := webtest.Get(t, c, e.URL+url)
	if code != http.StatusOK || !strings.Contains(page, "Weekly sync") || !strings.Contains(page, "Attendees") {
		t.Errorf("the page from a template: %d", code)
	}
	// FR-81.2: a taken title is refused next to the title.
	events := webtest.Listen(t, c, e.URL+"/stream?tab=tab1", nil)
	code, _ = act(t, e, c, "/cmd/pages/create", "tab1", map[string]any{"space": space, "title": "weekly SYNC", "op": "dup1"})
	if code != http.StatusNoContent {
		t.Errorf("a taken title: %d", code)
	}
	webtest.Next(t, events, `"dup1":{"ok":false,"msg":"A page titled \"Weekly sync\" exists in this space.","field":"title"}`)
	if code, page := webtest.Get(t, c, e.URL+"/spaces/ENG/pages/"+id+"/edit"); code != http.StatusOK || !strings.Contains(page, "<sb-rich-editor") || !strings.Contains(page, `<script type="application/json" data-ignore-morph>{"type":"doc"`) {
		t.Errorf("the editor: %d", code)
	}
	for _, p := range []string{"/history", "/versions/1"} {
		if code, _ := webtest.Get(t, c, e.URL+"/spaces/ENG/pages/"+id+p); code != http.StatusOK {
			t.Errorf("%s: %d", p, code)
		}
	}
	if code, _ := webtest.Get(t, c, e.URL+"/spaces/ENG/pages/"+id+"/versions/9"); code != http.StatusNotFound {
		t.Errorf("a version that does not exist: %d", code)
	}
	if code, _ := webtest.Get(t, c, e.URL+"/img/lib/architecture-overview"); code != http.StatusOK {
		t.Errorf("FR-84: a library image: %d", code)
	}
}

// NFR-01: an action without the right answers 403 and changes nothing;
// one on nothing answers 404; a malformed one 400.
func TestWikiRefusals(t *testing.T) {
	e := startWiki(t)
	admin, guest := webtest.Client(t), webtest.Client(t)
	webtest.Get(t, admin, e.URL+"/")
	webtest.Get(t, guest, e.URL+"/")
	space, home := wikiSpace(t, e, admin, "ENG")
	page := wikiPage(t, e, admin, space, home, "Notes")
	// The guest acts once while the space is open, then becomes a viewer of
	// the closed space.
	act(t, e, guest, "/cmd/pages/watch", "tab2", map[string]any{"page": page, "watch": true})
	var guestID string
	e.DB.View(context.Background(), func(tx *sql.Tx) error {
		return tx.QueryRow(`SELECT person_id FROM page_watchers WHERE page_id = ? AND person_id != (SELECT created_by FROM pages WHERE id = ?)`, page, page).Scan(&guestID)
	})
	e.Do(t, writer.Func(func(tx *writer.Tx) error {
		if _, err := tx.Exec(`UPDATE scopes SET open = 0 WHERE id = ?`, space); err != nil {
			return err
		}
		return access.SetMember(tx, access.SpaceScope(space), guestID, access.Viewer, guestID, timeNow())
	}))
	state := func() string {
		var s string
		e.DB.View(context.Background(), func(tx *sql.Tx) error {
			return tx.QueryRow(`SELECT (SELECT count(*) FROM lith_events) || '/' || (SELECT group_concat(title || state || labels) FROM pages) || '/' || (SELECT count(*) FROM page_titles)`).Scan(&s)
		})
		return s
	}
	before := state()
	for _, a := range []struct {
		path   string
		fields map[string]any
	}{
		{"/cmd/pages/create", map[string]any{"space": space, "title": "Mine"}},
		{"/cmd/pages/rename", map[string]any{"page": page, "title": "Theirs"}},
		{"/cmd/pages/trash", map[string]any{"page": page}},
		{"/cmd/pages/restore-version", map[string]any{"page": page, "number": 1}},
		{"/cmd/pages/labels", map[string]any{"page": page, "add": []string{"x"}}},
	} {
		if code, _ := act(t, e, guest, a.path, "tab2", a.fields); code != http.StatusForbidden {
			t.Errorf("a viewer's %s: %d", a.path, code)
		}
	}
	if state() != before {
		t.Error("refused actions changed pages or the event log")
	}
	for path, body := range map[string]string{
		"/cmd/pages/rename":                  `{"tab":"t","op":"o","page":"nope","title":"x"}`,
		"/cmd/pages/" + page + "/commit":     `{"tab":"t","epoch":"e","base":1,"ref":"r","client":"0123456789ab","steps":"no"}`,
		"/cmd/pages/" + page + "/commit?x=1": `{"tab":"t","epoch":"e","base":1,"ref":"","client":"0123456789ab","steps":[]}`,
		"/cmd/pages/move":                    `{"tab":"t","op":"o","page":"` + page + `","target":"elsewhere"}`,
	} {
		code, _ := webtest.Post(t, admin, e.URL+path, body)
		if code != http.StatusBadRequest && code != http.StatusNotFound {
			t.Errorf("%s with %s: %d", path, body, code)
		}
	}
}

func timeNow() time.Time { return time.Now() }

func wikiBy(p people.Person, op string) tabs.By { return tabs.By{Actor: p, Op: op, At: time.Now()} }

// The commit's answers (docs/editor.md, "Wire format"): 204, 409, 422,
// 403 and 429.
func TestCommitAnswers(t *testing.T) {
	e := startWiki(t)
	c := webtest.Client(t)
	webtest.Get(t, c, e.URL+"/")
	space, home := wikiSpace(t, e, c, "ENG")
	page := wikiPage(t, e, c, space, home, "Notes")
	h := head(t, e, page)
	if code, _ := act(t, e, c, "/cmd/pages/"+page+"/open", "tab1", map[string]any{"base": h.Version, "client": "0123456789ab"}); code != http.StatusNoContent {
		t.Fatalf("open: %d", code)
	}
	commit := func(ref, epoch string, base int64, steps string) int {
		code, _ := webtest.Post(t, c, e.URL+"/cmd/pages/"+page+"/commit",
			fmt.Sprintf(`{"tab":"tab1","epoch":%q,"base":%d,"ref":%q,"client":"0123456789ab","steps":%s}`, epoch, base, ref, steps))
		return code
	}
	text := `[{"stepType":"replace","from":1,"to":1,"slice":{"content":[{"type":"text","text":"Hi"}]}}]`
	if code := commit("r1", h.Epoch, h.Version, text); code != http.StatusNoContent {
		t.Errorf("applied: %d", code)
	}
	if code := commit("r1", h.Epoch, h.Version, text); code != http.StatusNoContent {
		t.Errorf("applied before: %d", code)
	}
	if code := commit("r2", "e-other", h.Version, text); code != http.StatusConflict {
		t.Errorf("MP-13.2, another epoch: %d", code)
	}
	bad := `[{"stepType":"replace","from":1,"to":1,"slice":{"content":[{"type":"page_link","attrs":{"pageId":"not-an-id"}}]}}]`
	if code := commit("r3", h.Epoch, h.Version+1, bad); code != http.StatusUnprocessableEntity {
		t.Errorf("a rule: %d", code)
	}
	var refusal string
	e.DB.View(context.Background(), func(tx *sql.Tx) error {
		return tx.QueryRow(`SELECT refusal FROM page_editors WHERE tab_id = 'tab1'`).Scan(&refusal)
	})
	if !strings.Contains(refusal, `"ref":"r3"`) {
		t.Errorf("the refusal in the editor's row: %q", refusal)
	}
	// DM-04: 10 batches a second, 50 at once.
	limited := 0
	for i := range 80 {
		if commit(fmt.Sprintf("x%d", i), h.Epoch, h.Version+1, `[]`) == http.StatusTooManyRequests {
			limited++
		}
	}
	if limited == 0 {
		t.Error("no commit over the rate limit answered 429")
	}
	// A reader's commit answers 403.
	other := webtest.Client(t)
	webtest.Get(t, other, e.URL+"/")
	e.Do(t, writer.Func(func(tx *writer.Tx) error {
		_, err := tx.Exec(`UPDATE scopes SET open = 0 WHERE id = ?`, space)
		return err
	}))
	code, _ := webtest.Post(t, other, e.URL+"/cmd/pages/"+page+"/commit",
		fmt.Sprintf(`{"tab":"tab9","epoch":%q,"base":2,"ref":"o1","client":"0123456789ab","steps":%s}`, h.Epoch, text))
	if code != http.StatusForbidden && code != http.StatusConflict {
		t.Errorf("an outsider's commit: %d", code)
	}
}

func head(t *testing.T, e *webtest.Env, page string) wiki.Head {
	t.Helper()
	var h wiki.Head
	if err := e.DB.View(context.Background(), func(tx *sql.Tx) (err error) { h, err = wiki.HeadOf(context.Background(), tx, page); return err }); err != nil {
		t.Fatal(err)
	}
	return h
}

// FR-80.3 (Q18), docs/editor.md: a reader sees another's edit in the
// next frame; an editing tab's view brings every commit after its ack;
// the tree shows a new page (FR-78.3); presence marks the editor
// (MP-07.3).
func TestWikiLive(t *testing.T) {
	e := startWiki(t)
	editor, reader := webtest.Client(t), webtest.Client(t)
	webtest.Get(t, editor, e.URL+"/")
	webtest.Get(t, reader, e.URL+"/")
	space, home := wikiSpace(t, e, editor, "ENG")
	page := wikiPage(t, e, editor, space, home, "Notes")
	read := webtest.Listen(t, reader, e.URL+"/stream?tab=rtab&v=pagedoc:"+page+",tree:"+page+",pagepeople:"+page, nil)
	webtest.Next(t, read, `id="page-body"`)
	edit := webtest.Listen(t, editor, e.URL+"/stream?tab=etab&v=carets:"+page+",pagepeople:"+page, nil)
	h := head(t, e, page)
	if code, _ := act(t, e, editor, "/cmd/pages/"+page+"/open", "etab", map[string]any{"base": h.Version, "client": "0123456789ab"}); code != http.StatusNoContent {
		t.Fatalf("open: %d", code)
	}
	webtest.Next(t, edit, `<sb-rich-editor id="editor"`)
	webtest.Next(t, read, `, editing"`)
	code, _ := webtest.Post(t, editor, e.URL+"/cmd/pages/"+page+"/commit",
		fmt.Sprintf(`{"tab":"etab","epoch":%q,"base":%d,"ref":"k1","client":"0123456789ab","steps":[{"stepType":"replace","from":1,"to":1,"slice":{"content":[{"type":"text","text":"Typed live"}]}}]}`, h.Epoch, h.Version))
	if code != http.StatusNoContent {
		t.Fatalf("commit: %d", code)
	}
	webtest.Next(t, read, `Typed live`)
	webtest.Next(t, edit, `&#34;ref&#34;:&#34;k1&#34;`)
	// Presence moves the caret in the shared carets view.
	webtest.Post(t, editor, e.URL+"/cmd/pages/"+page+"/presence", fmt.Sprintf(`{"tab":"etab","epoch":%q,"ack":%d,"v":%d,"anchor":3,"head":5,"seq":1}`, h.Epoch, h.Version+1, h.Version+1))
	webtest.Next(t, edit, `\"anchor\":3,\"head\":5`)
	wikiPage(t, e, editor, space, home, "Brand new")
	webtest.Next(t, read, `Brand new`)
}

// FR-100.2: a chip on a page follows its issue's status.
func TestChipsLive(t *testing.T) {
	e := startWiki(t)
	c := webtest.Client(t)
	webtest.Get(t, c, e.URL+"/")
	space, home := wikiSpace(t, e, c, "ENG")
	page := wikiPage(t, e, c, space, home, "Notes")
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
	h := head(t, e, page)
	act(t, e, c, "/cmd/pages/"+page+"/open", "tab1", map[string]any{"base": h.Version, "client": "0123456789ab"})
	webtest.Post(t, c, e.URL+"/cmd/pages/"+page+"/commit", fmt.Sprintf(`{"tab":"tab1","epoch":%q,"base":%d,"ref":"c1","client":"0123456789ab","steps":[{"stepType":"replace","from":1,"to":1,"slice":{"content":[{"type":"issue_chip","attrs":{"key":"WEB-1"}}]}}]}`, h.Epoch, h.Version))
	read := webtest.Listen(t, c, e.URL+"/stream?tab=rtab&v=pagedoc:"+page, nil)
	webtest.Next(t, read, `data-cat="todo">To Do</span>`)
	e.Do(t, tracker.SetStatus{By: wikiBy(ada, "s1"), Issue: issue, Seen: 1 << 40, Status: tracker.StatusInReview})
	webtest.Next(t, read, `data-cat="progress">In Review</span>`)
	// FR-101: the issue lists the page, and stops when its chip goes.
	if code, html := webtest.Get(t, c, e.URL+"/WEB-1"); code != http.StatusOK || !strings.Contains(html, `data-page="`+page+`"`) {
		t.Errorf("FR-101.1: the issue page does not list the page: %d", code)
	}
	issueView := webtest.Listen(t, c, e.URL+"/stream?tab=itab&v=issue:"+issue, nil)
	webtest.Next(t, issueView, `<span class="tk-issue__wording">mentions it</span>`)
	webtest.Post(t, c, e.URL+"/cmd/pages/"+page+"/commit", fmt.Sprintf(`{"tab":"tab1","epoch":%q,"base":%d,"ref":"c2","client":"0123456789ab","steps":[{"stepType":"replace","from":1,"to":2}]}`, h.Epoch, h.Version+1))
	webtest.Next(t, issueView, `No page shows or links this issue yet`)
}

// FR-90 (as FR-66 for issues): the author edits their own page comment,
// which then says "edited" on every open page; someone else may not.
func TestPageCommentEdit(t *testing.T) {
	e := startWiki(t)
	c, o := webtest.Client(t), webtest.Client(t)
	webtest.Get(t, c, e.URL+"/")
	webtest.Get(t, o, e.URL+"/")
	space, home := wikiSpace(t, e, c, "ENG")
	page := wikiPage(t, e, c, space, home, "Notes")
	if code, body := act(t, e, c, "/cmd/pages/comment", "tab1", map[string]any{"page": page, "body": "First words"}); code != http.StatusNoContent {
		t.Fatalf("comment: %d %s", code, body)
	}
	var id string
	if err := e.DB.R.QueryRow(`SELECT id FROM comments WHERE subject = 'page' AND subject_id = ?`, page).Scan(&id); err != nil {
		t.Fatal(err)
	}
	read := webtest.Listen(t, o, e.URL+"/stream?tab=rtab&v=page:"+page, nil)
	webtest.Next(t, read, "First words")
	if _, html := webtest.Get(t, c, e.URL+wiki.PageURL("ENG", page, "Notes")); !strings.Contains(html, `data-body="First words"`) || !strings.Contains(html, `id="comment-edit"`) {
		t.Error("the page offers no Edit for a comment")
	}
	if code, _ := act(t, e, o, "/cmd/pages/comment/edit", "tabo", map[string]any{"comment": id, "body": "Not mine"}); code != http.StatusForbidden {
		t.Errorf("someone else's edit: %d", code)
	}
	if code, body := act(t, e, c, "/cmd/pages/comment/edit", "tab1", map[string]any{"comment": id, "body": "Second words"}); code != http.StatusNoContent {
		t.Fatalf("edit: %d %s", code, body)
	}
	frame := webtest.Next(t, read, "Second words")
	if !strings.Contains(frame, `>edited</span>`) || strings.Contains(frame, "First words") || strings.Contains(frame, "Not mine") {
		t.Errorf("the edited comment: %s", frame)
	}
}

// FR-78.1, FR-78.3: the page tree sends the branches off the current
// page's path without their children, and a tab asks for them with
// GET /spaces/{key}/tree?parent=, which answers a list for that item only.
func TestPageTreeLazy(t *testing.T) {
	e := startWiki(t)
	c := webtest.Client(t)
	webtest.Get(t, c, e.URL+"/")
	space, home := wikiSpace(t, e, c, "ENG")
	a := wikiPage(t, e, c, space, home, "Section A")
	b := wikiPage(t, e, c, space, home, "Section B")
	a1 := wikiPage(t, e, c, space, a, "Inside A")
	b1 := wikiPage(t, e, c, space, b, "Inside B")
	wikiPage(t, e, c, space, b1, "Deep in B")

	_, page := webtest.Get(t, c, e.URL+wiki.PageURL("ENG", a1, "Inside A"))
	tree := page[strings.Index(page, `id="page-tree"`):]
	tree = tree[:strings.Index(tree, "</sb-tree>")]
	if !strings.Contains(tree, `data-id="`+a+`" data-open`) || !strings.Contains(tree, "Inside A") {
		t.Errorf("the current page's branch is not open: %s", tree)
	}
	if !strings.Contains(tree, `data-id="`+b+`" data-lazy`) || strings.Contains(tree, "Inside B") {
		t.Errorf("the other branch is not lazy: %s", tree)
	}
	code, list := webtest.Get(t, c, e.URL+"/spaces/ENG/tree?parent="+b)
	if code != http.StatusOK || !strings.HasPrefix(list, "<ul>") || !strings.Contains(list, "Inside B") || !strings.Contains(list, `data-id="`+b1+`" data-lazy`) || strings.Contains(list, "Deep in B") {
		t.Errorf("the branch: %d %s", code, list)
	}
	if code, _ := webtest.Get(t, c, e.URL+"/spaces/OTHER/tree?parent="+b); code != http.StatusNotFound {
		t.Errorf("another space's key: %d", code)
	}
	if code, _ := webtest.Get(t, c, e.URL+"/spaces/ENG/tree?parent=nope"); code != http.StatusNotFound {
		t.Errorf("no such page: %d", code)
	}
	// FR-78: a change deep in a closed branch changes the tree's rev,
	// so a tab fetches the branches it opened again.
	rev := regexp.MustCompile(`data-rev="([^"]+)"`)
	before := rev.FindStringSubmatch(tree)
	events := webtest.Listen(t, c, e.URL+"/stream?tab=tab1&v=tree:"+a1, nil)
	webtest.Next(t, events, `id="page-tree"`)
	if before == nil {
		t.Fatal("the tree has no rev")
	}
	if code, body := act(t, e, c, "/cmd/pages/rename", "tab1", map[string]any{"page": b1, "title": "Inside B renamed"}); code != http.StatusNoContent {
		t.Fatalf("rename: %d %s", code, body)
	}
	frame := webtest.Next(t, events, `id="page-tree"`)
	if after := rev.FindStringSubmatch(frame); after == nil || after[1] == before[1] || strings.Contains(frame, "Inside B renamed") {
		t.Errorf("after a rename in a closed branch: %v, was %v", after, before)
	}
}

// FR-103.1: the editor's link dialog searches pages through the page
// picker's JSON: pages the reader may read alone, limited as one types.
func TestPickPagesJSON(t *testing.T) {
	e := seededEnv(t)
	g := webtest.Client(t)
	webtest.Get(t, g, e.URL+"/")
	var page, space string
	if err := e.DB.R.QueryRow(`SELECT id, space_id FROM pages WHERE title = 'Deploy to production'`).Scan(&page, &space); err != nil {
		t.Fatal(err)
	}
	pick := func() (int, []map[string]string) {
		t.Helper()
		code, body := webtest.Get(t, g, e.URL+"/wiki/pick?kind=page&as=json&q=deploy%20to")
		var list []map[string]string
		if code == http.StatusOK {
			if err := json.Unmarshal([]byte(body), &list); err != nil {
				t.Fatalf("not JSON: %s", body)
			}
		}
		return code, list
	}
	code, list := pick()
	if code != http.StatusOK || len(list) == 0 || list[0]["id"] != page || list[0]["label"] != "Deploy to production" || list[0]["meta"] == "" {
		t.Fatalf("the pages found: %d %v", code, list)
	}
	e.Do(t, writer.Func(func(tx *writer.Tx) error {
		_, err := tx.Exec(`UPDATE scopes SET open = 0 WHERE id = ?`, space)
		return err
	}))
	if _, list = pick(); len(list) != 0 {
		t.Errorf("a closed space's page found by a guest: %v", list)
	}
	limited := false
	for range 40 {
		if code, _ := pick(); code == http.StatusTooManyRequests {
			limited = true
			break
		}
	}
	if !limited {
		t.Error("the page search has no limit")
	}
}

// FR-100.1, NFR-06: the editor's issue picker offers issues of projects
// the reader may read alone; a closed project's summaries stay out.
func TestPickIssuesReadable(t *testing.T) {
	e := seededEnv(t)
	g := webtest.Client(t)
	webtest.Get(t, g, e.URL+"/")
	var project, summary string
	if err := e.DB.R.QueryRow(`SELECT project_id, summary FROM issues WHERE key = 'WEB-1'`).Scan(&project, &summary); err != nil {
		t.Fatal(err)
	}
	if _, body := webtest.Get(t, g, e.URL+"/wiki/pick?kind=issue&q=web-1"); !strings.Contains(body, "WEB-1") {
		t.Fatalf("an open project's issue not offered: %s", body)
	}
	e.Do(t, writer.Func(func(tx *writer.Tx) error {
		_, err := tx.Exec(`UPDATE scopes SET open = 0 WHERE id = ?`, project)
		return err
	}))
	if _, body := webtest.Get(t, g, e.URL+"/wiki/pick?kind=issue&q=web-1"); strings.Contains(body, "WEB-1") || strings.Contains(body, summary) {
		t.Errorf("a closed project's issue offered to a guest: %s", body)
	}
}

// FR-87.2, FR-90.2: a page shows its newest wiki.Shown threads and its history the
// newest wiki.Shown versions, each with a link that shows older ones too
// and a view that follows new ones.
func TestPageShowsNewest(t *testing.T) {
	e := startWiki(t)
	c := webtest.Client(t)
	webtest.Get(t, c, e.URL+"/")
	space, home := wikiSpace(t, e, c, "ENG")
	page := wikiPage(t, e, c, space, home, "Notes")
	ada := people.Seeded[0]
	e.Do(t, people.SeedPeople{At: time.Now()})
	for i := range wiki.Shown + 2 {
		e.Do(t, wiki.AddComment{By: wikiBy(ada, fmt.Sprint("c", i)), Page: page, Body: tracker.PlainDoc(fmt.Sprintf("Remark %03d", i))})
	}
	e.Do(t, writer.Func(func(tx *writer.Tx) error {
		for n := 2; n <= wiki.Shown+3; n++ {
			if _, err := tx.Exec(`INSERT INTO page_versions (page_id, number, upto, title, doc, reason, created_by, created_at)
				VALUES (?, ?, 1, 'Notes', '{"type":"doc","content":[{"type":"paragraph"}]}', 'save', ?, ?)`, page, n, ada.ID, n); err != nil {
				return err
			}
		}
		return nil
	}))
	url := wiki.PageURL("ENG", page, "Notes")
	_, html := webtest.Get(t, c, e.URL+url)
	older := `href="?comments=` + strconv.Itoa(2*wiki.Shown) + `#page-comments"`
	if strings.Contains(html, "Remark 000") || strings.Contains(html, "Remark 001") || !strings.Contains(html, "Remark 002") || !strings.Contains(html, older) {
		t.Errorf("the newest comments and a link to older ones: %v %v", strings.Contains(html, "Remark 001"), strings.Contains(html, older))
	}
	_, html = webtest.Get(t, c, e.URL+url+"?comments="+strconv.Itoa(2*wiki.Shown))
	if !strings.Contains(html, "Remark 000") || strings.Contains(html, "Show older comments") || !strings.Contains(html, `page:`+page+`.`+strconv.Itoa(2*wiki.Shown)) {
		t.Errorf("all comments: %v", strings.Contains(html, "Remark 000"))
	}
	events := webtest.Listen(t, c, e.URL+"/stream?tab=t1&v=page:"+page+"."+strconv.Itoa(2*wiki.Shown), nil)
	webtest.Next(t, events, `id="page-comments"`)
	e.Do(t, wiki.AddComment{By: wikiBy(ada, "late"), Page: page, Body: tracker.PlainDoc("A late remark")})
	if frame := webtest.Next(t, events, "A late remark"); !strings.Contains(frame, "Remark 000") {
		t.Errorf("the wider view lost the oldest")
	}

	_, html = webtest.Get(t, c, e.URL+"/spaces/ENG/pages/"+page+"/history")
	if n := strings.Count(html, `name="from"`); n != wiki.Shown || !strings.Contains(html, `href="?versions=`+strconv.Itoa(2*wiki.Shown)+`"`) ||
		strings.Contains(html, "Compare from version 1\"") || !strings.Contains(html, "_wk: {cmp: {from: &#39;"+strconv.Itoa(wiki.Shown+2)) {
		t.Errorf("the history shows %d versions", n)
	}
	_, html = webtest.Get(t, c, e.URL+"/spaces/ENG/pages/"+page+"/history?versions="+strconv.Itoa(2*wiki.Shown))
	if n := strings.Count(html, `name="from"`); n != wiki.Shown+3 || strings.Contains(html, "Show older versions") {
		t.Errorf("all of the history: %d versions", n)
	}
	if code, _ := webtest.Get(t, c, e.URL+"/stream?tab=t2&v=history:"+page+".7"); code != http.StatusBadRequest {
		t.Errorf("a count off the steps: %d", code)
	}
}
