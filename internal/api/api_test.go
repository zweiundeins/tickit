package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/api"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/web/webtest"
	"github.com/zweiundeins/tickit/internal/wiki"
)

// FR-151.1: without -api every path under /api/ answers 404, and no
// answer under /api/ carries a cookie (FR-151.2).
func TestAPIOff(t *testing.T) {
	e := webtest.Start(t)
	for _, p := range []string{"/api", "/api/", "/api/v1/projects", "/api/v1/openapi.json", "/api/anything/else"} {
		for _, method := range []string{"GET", "POST"} {
			req, _ := http.NewRequest(method, e.URL+p, nil)
			req.Header.Set("Authorization", "Bearer tk_whatever")
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			if res.StatusCode != http.StatusNotFound || res.Header.Get("Set-Cookie") != "" {
				t.Errorf("%s %s: %d, cookie %q", method, p, res.StatusCode, res.Header.Get("Set-Cookie"))
			}
		}
	}
}

// FR-151.2: a bearer token and nothing else authenticates; every failure
// answers the same 401 with WWW-Authenticate; no cookie, no CORS headers.
func TestAPIAuth(t *testing.T) {
	w := newWorld(t, worldOptions{})
	w.auth.block = false // this test's failures block nobody
	logged := webtest.Client(t)
	w.e.Account(t, "staff@example.com", "correct horse battery", "none")
	w.e.Login(t, logged, "staff@example.com", "correct horse battery")
	var first string
	for name, header := range map[string]string{"none": "", "basic": "Basic dXNlcjpwYXNz", "empty": "Bearer ", "unknown": "Bearer tk_nobody",
		"long": "Bearer " + strings.Repeat("a", 300), "lowercase unknown": "bearer tk_nobody"} {
		req, _ := http.NewRequest("GET", w.e.URL+"/api/v1/projects", nil)
		if header != "" {
			req.Header.Set("Authorization", header)
		}
		req.Header.Set("Origin", "https://evil.example")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		_, _ = fmt.Fprint(&b, readAll(res))
		if res.StatusCode != http.StatusUnauthorized || res.Header.Get("WWW-Authenticate") != "Bearer" {
			t.Errorf("%s: %d %q", name, res.StatusCode, res.Header.Get("WWW-Authenticate"))
		}
		if first == "" {
			first = b.String()
		} else if b.String() != first {
			t.Errorf("%s: body %s, not %s", name, b.String(), first)
		}
		checkHeaders(t, name, res.Header)
	}
	// A logged-in browser's cookie does not authenticate.
	res, err := logged.Get(w.e.URL + "/api/v1/projects")
	if err != nil {
		t.Fatal(err)
	}
	readAll(res)
	if res.StatusCode != http.StatusUnauthorized {
		t.Errorf("with a session cookie: %d", res.StatusCode)
	}
	checkHeaders(t, "cookie", res.Header)
	// A good token, "bearer" in any case.
	res, body := w.call("GET", "/api/v1/projects", "", "", "Authorization", "bEaReR "+tokOwner, "Origin", "https://evil.example")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("a good token: %d %s", res.StatusCode, body)
	}
	checkHeaders(t, "ok", res.Header)
	if ct := res.Header.Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Errorf("content type %q", ct)
	}
}

func checkHeaders(t *testing.T, name string, h http.Header) {
	t.Helper()
	if h.Get("Set-Cookie") != "" {
		t.Errorf("%s: a cookie %q", name, h.Get("Set-Cookie"))
	}
	for k := range h {
		if strings.HasPrefix(strings.ToLower(k), "access-control-") {
			t.Errorf("%s: a CORS header %s", name, k)
		}
	}
}

func readAll(res *http.Response) string {
	defer res.Body.Close()
	var b strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := res.Body.Read(buf)
		b.Write(buf[:n])
		if err != nil {
			return b.String()
		}
	}
}

// FR-153.8: tokens that do not authenticate count against the address,
// which then waits with 429 and Retry-After; a good token still passes.
func TestAPIFailuresPerAddress(t *testing.T) {
	w := newWorld(t, worldOptions{})
	for range 3 {
		if res, _ := w.call("GET", "/api/v1/projects", "tk_guess", ""); res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("a guess: %d", res.StatusCode)
		}
	}
	res, body := w.call("GET", "/api/v1/projects", "tk_guess", "")
	if res.StatusCode != http.StatusTooManyRequests || res.Header.Get("Retry-After") != "900" || errorOf(t, body).Code != api.CodeRateLimited {
		t.Errorf("after 3 failures: %d %q %s", res.StatusCode, res.Header.Get("Retry-After"), body)
	}
	if res, body := w.call("GET", "/api/v1/projects", tokOwner, ""); res.StatusCode != http.StatusOK {
		t.Errorf("a good token after 3 failures: %d %s", res.StatusCode, body)
	}
}

// FR-151.3: a project the person may not read answers 404 and is absent
// from every list.
func TestAPIReadable(t *testing.T) {
	w := newWorld(t, worldOptions{})
	var ps struct{ Projects []api.Project }
	w.get("/api/v1/projects", tokOther, 200, &ps)
	if len(ps.Projects) != 1 || ps.Projects[0].Key != "OPN" || ps.Projects[0].OpenIssues != 2 || len(ps.Projects[0].Statuses) != 8 {
		t.Errorf("other's projects: %+v", ps.Projects)
	}
	w.get("/api/v1/projects", tokMember, 200, &ps)
	if keys := keysOf(ps.Projects); !slices.Equal(keys, []string{"OPN", "SEC"}) {
		t.Errorf("member's projects: %v", keys)
	}
	for _, p := range []string{"/api/v1/issues/SEC-1", "/api/v1/issues/sec-1", "/api/v1/issues/SEC-99", "/api/v1/issues/SEC-1/comments",
		"/api/v1/issues/SEC-1/history", "/api/v1/projects/SEC/people", "/api/v1/projects/NOPE/people", "/api/v1/issues?project=SEC",
		"/api/v1/activity?project=SEC"} {
		res, body := w.call("GET", p, tokOther, "")
		if res.StatusCode != http.StatusNotFound || errorOf(t, body).Code != api.CodeNotFound {
			t.Errorf("other GET %s: %d %s", p, res.StatusCode, body)
		}
	}
	var page api.IssuePage
	w.get("/api/v1/issues?q=secret", tokOther, 200, &page)
	if len(page.Issues) != 0 {
		t.Errorf("other finds %v", page.Issues)
	}
	w.get("/api/v1/issues?q=secret", tokMember, 200, &page)
	if len(page.Issues) != 1 || page.Issues[0].Key != "SEC-1" {
		t.Errorf("member finds %v", page.Issues)
	}
	// The story links to SEC-1, which other may not read.
	var i api.Issue
	w.get("/api/v1/issues/OPN-2", tokOther, 200, &i)
	if len(i.Links) != 1 || i.Links[0].Issue != "OPN-1" {
		t.Errorf("other's links: %+v", i.Links)
	}
	var act api.ActivityPage
	w.get("/api/v1/activity?since="+url.QueryEscape(time.Now().Add(-time.Hour).Format(time.RFC3339)), tokOther, 200, &act)
	for _, c := range act.Changes {
		if strings.HasPrefix(c.Issue, "SEC") {
			t.Errorf("other's activity has %+v", c)
		}
	}
	var people struct{ People []api.Person }
	w.get("/api/v1/projects/SEC/people", tokOwner, 200, &people)
	if names := namesOf(people.People); !slices.Equal(names, []string{"The member", "The owner"}) {
		t.Errorf("SEC's people: %v", names)
	}
	w.get("/api/v1/projects/OPN/people", tokOwner, 200, &people)
	if names := namesOf(people.People); !slices.Equal(names, []string{"The member", "The other", "The owner"}) {
		t.Errorf("OPN's people: %v", names)
	}
}

func keysOf(ps []api.Project) []string {
	var out []string
	for _, p := range ps {
		out = append(out, p.Key)
	}
	slices.Sort(out)
	return out
}

func namesOf(ps []api.Person) []string {
	var out []string
	for _, p := range ps {
		out = append(out, p.Name)
	}
	return out
}

// FR-151.4, FR-151.7, FR-12: one issue with its fields, people, parent,
// children, links, description as markup and Markdown, its newest
// comments and, when asked, history; its ETag; an old key answers the
// issue under its key now.
func TestAPIIssue(t *testing.T) {
	w := newWorld(t, worldOptions{})
	var i api.Issue
	h := w.get("/api/v1/issues/opn-2", tokOwner, 200, &i)
	if i.Key != "OPN-2" || i.Project != "OPN" || i.Type != "story" || i.Summary != "The story" || i.Status.ID != tracker.StatusToDo ||
		i.Status.Name != "To Do" || i.Status.Category != "todo" || i.Priority != "medium" || i.Parent != "OPN-1" || !slices.Equal(i.Labels, []string{"api"}) {
		t.Errorf("fields: %+v", i)
	}
	if i.Assignee == nil || i.Assignee.ID != w.p["owner"].ID || i.Assignee.Name != "The owner" || i.Reporter == nil || i.Reporter.Name != "The owner" {
		t.Errorf("people: %+v %+v", i.Assignee, i.Reporter)
	}
	if i.Description != "Some text" || strings.TrimSpace(i.DescriptionMarkdown) != "Some text" || !i.DescriptionExact {
		t.Errorf("description: %q %q %v", i.Description, i.DescriptionMarkdown, i.DescriptionExact)
	}
	if len(i.Comments) != 1 || i.Comments[0].Body != "A comment" || i.Comments[0].Author.Name != "The other" || i.CommentsNext != "" {
		t.Errorf("comments: %+v", i.Comments)
	}
	// FR-151.4: no history unless asked, with a cursor of it all.
	if len(i.History) != 0 || i.HistoryNext == "" {
		t.Errorf("history by default: %+v %q", i.History, i.HistoryNext)
	}
	var hp api.HistoryPage
	w.get("/api/v1/issues/OPN-2/history?cursor="+url.QueryEscape(i.HistoryNext), tokOwner, 200, &hp)
	var full api.Issue
	w.get("/api/v1/issues/OPN-2?history=50", tokOwner, 200, &full)
	if len(full.History) == 0 || full.History[len(full.History)-1].Field != tracker.EntryCreated || full.HistoryNext != "" {
		t.Errorf("history: %+v", full.History)
	}
	if len(hp.History) != len(full.History) {
		t.Errorf("history_next reads %d entries, history=50 %d", len(hp.History), len(full.History))
	}
	if !strings.HasSuffix(i.Version, ".1") || h.Get("ETag") != `"`+i.Version+`"` {
		t.Errorf("version %q, ETag %q", i.Version, h.Get("ETag"))
	}
	// FR-151.4: comments=0 holds none, with a cursor that reads them.
	var bare api.Issue
	w.get("/api/v1/issues/OPN-2?comments=0", tokOwner, 200, &bare)
	var cp api.CommentPage
	w.get("/api/v1/issues/OPN-2/comments?cursor="+url.QueryEscape(bare.CommentsNext), tokOwner, 200, &cp)
	if len(bare.Comments) != 0 || len(cp.Comments) != 1 || cp.Comments[0].Body != "A comment" {
		t.Errorf("comments=0: %+v %q, then %+v", bare.Comments, bare.CommentsNext, cp.Comments)
	}
	for _, q := range []string{"comments=51", "comments=-1", "history=x", "history=51"} {
		if res, body := w.call("GET", "/api/v1/issues/OPN-2?"+q, tokOwner, ""); res.StatusCode != http.StatusBadRequest || errorOf(t, body).Field != strings.Split(q, "=")[0] {
			t.Errorf("%s: %d %s", q, res.StatusCode, body)
		}
	}
	if i.Created.Location() != time.UTC || i.Updated.Location() != time.UTC {
		t.Errorf("times not in UTC: %v %v", i.Created, i.Updated)
	}
	var epic api.Issue
	w.get("/api/v1/issues/OPN-1", tokOwner, 200, &epic)
	if !slices.Equal(epic.Children, []string{"OPN-2"}) || len(epic.Links) != 1 || epic.Links[0].Kind != "is blocked by" || epic.Description != "" || !epic.DescriptionExact {
		t.Errorf("the epic: %+v", epic)
	}
	// A task moves to SEC: its old key answers it under the new one.
	w.e.Do(t, tracker.CreateIssue{By: w.by("owner"), ID: w.nid("task"), Project: w.ids["opn"], Type: tracker.Task, Summary: "Moves"})
	w.e.Do(t, tracker.MoveToProject{By: w.by("owner"), Issue: w.ids["task"], Project: w.ids["sec"]})
	var moved api.Issue
	w.get("/api/v1/issues/OPN-3", tokOwner, 200, &moved)
	if moved.Key != "SEC-2" || moved.Project != "SEC" {
		t.Errorf("an old key: %s in %s", moved.Key, moved.Project)
	}
	w.get("/api/v1/issues/OPN-3", tokOther, 404, nil)
}

// FR-151.4: who the token is, a project's sprints and components, and
// the parent filter; another's project answers 404.
func TestAPIMeSprintsComponentsParent(t *testing.T) {
	w := newWorld(t, worldOptions{})
	var me api.Me
	w.get("/api/v1/me", tokOwner, 200, &me)
	if me != (api.Me{ID: w.p["owner"].ID, Name: "The owner", Permission: api.PermissionWrite}) {
		t.Errorf("me: %+v", me)
	}
	w.get("/api/v1/me", tokReadOnly, 200, &me)
	if me.Permission != api.PermissionRead {
		t.Errorf("a read-only token: %+v", me)
	}
	w.e.Do(t, tracker.CreateSprint{By: w.by("owner"), Project: w.ids["opn"], Name: "Sprint 1", Goal: "Ship"})
	w.e.Do(t, tracker.DefineComponent{By: w.by("owner"), Project: w.ids["opn"], Name: "Search", Description: "Finding things"})
	var sp struct{ Sprints []api.Sprint }
	w.get("/api/v1/projects/opn/sprints", tokOther, 200, &sp)
	if len(sp.Sprints) != 1 || sp.Sprints[0].Name != "Sprint 1" || sp.Sprints[0].State != tracker.SprintFuture || sp.Sprints[0].Goal != "Ship" || sp.Sprints[0].ID == "" {
		t.Errorf("sprints: %+v", sp)
	}
	var cs struct{ Components []api.Component }
	w.get("/api/v1/projects/OPN/components", tokOther, 200, &cs)
	if len(cs.Components) != 1 || cs.Components[0] != (api.Component{Name: "Search", Description: "Finding things"}) {
		t.Errorf("components: %+v", cs)
	}
	w.get("/api/v1/projects/SEC/sprints", tokOther, 404, nil)
	w.get("/api/v1/projects/SEC/components", tokOther, 404, nil)
	var page api.IssuePage
	w.get("/api/v1/issues?parent=opn-1&sprint="+sp.Sprints[0].ID, tokOther, 200, &page)
	if len(page.Issues) != 0 {
		t.Errorf("parent and a sprint: %+v", page.Issues)
	}
	w.get("/api/v1/issues?parent=opn-1", tokOther, 200, &page)
	if len(page.Issues) != 1 || page.Issues[0].Key != "OPN-2" {
		t.Errorf("parent OPN-1: %+v", page.Issues)
	}
	if res, body := w.call("GET", "/api/v1/issues?parent=nope", tokOther, ""); res.StatusCode != 400 || errorOf(t, body).Field != "parent" {
		t.Errorf("a parent that is no key: %d %s", res.StatusCode, body)
	}
	// F3: more values of a field than a filter reads are a 400, not values dropped.
	many := strings.TrimSuffix(strings.Repeat("a,", tracker.MaxFilterValues+1), ",")
	if res, body := w.call("GET", "/api/v1/issues?session="+many, tokOther, ""); res.StatusCode != 400 || errorOf(t, body).Field != "session" {
		t.Errorf("too many sessions: %d %s", res.StatusCode, body)
	}
	// FR-151.5: DELETE of a link, named as POST names it.
	res, body := w.call("DELETE", "/api/v1/issues/OPN-2/links", tokOwner, `{"kind":"blocks","issue":"OPN-1"}`)
	var i api.Issue
	json.Unmarshal([]byte(body), &i)
	if res.StatusCode != 200 || len(i.Links) != 1 || i.Links[0].Issue == "OPN-1" || res.Header.Get("ETag") == "" {
		t.Errorf("DELETE links: %d %s", res.StatusCode, body)
	}
	if res, _ := w.call("DELETE", "/api/v1/issues/OPN-2/links", tokReadOnly, `{"kind":"blocks","issue":"OPN-1"}`); res.StatusCode != 403 {
		t.Errorf("DELETE links with a read-only token: %d", res.StatusCode)
	}
	if res, _ := w.call("PUT", "/api/v1/issues/OPN-2/links", tokOwner, ``); res.StatusCode != 405 || res.Header.Get("Allow") != "POST, DELETE" {
		t.Errorf("PUT links: %d %q", res.StatusCode, res.Header.Get("Allow"))
	}
}

// FR-151.4: description_exact is false where the markup does not read
// back as the stored document: here a mention of nobody.
func TestAPIDescriptionExact(t *testing.T) {
	w := newWorld(t, worldOptions{})
	para := func(inline string) json.RawMessage {
		return json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[` + inline + `]}]}`)
	}
	w.e.Do(t, tracker.CreateIssue{By: w.by("owner"), Project: w.ids["opn"], Type: tracker.Task, Summary: "Exact",
		Description: para(`{"type":"text","text":"red","marks":[{"type":"text_color","attrs":{"color":"red"}}]},{"type":"text","text":" see "},{"type":"issue_chip","attrs":{"key":"SEC-1"}}`)})
	w.e.Do(t, tracker.CreateIssue{By: w.by("owner"), Project: w.ids["opn"], Type: tracker.Task, Summary: "Not exact",
		Description: para(`{"type":"text","text":"ask "},{"type":"mention","attrs":{"personId":"a-00000000-0000-7000-8000-000000000000","label":"Ghost"}}`)})
	var i api.Issue
	w.get("/api/v1/issues/OPN-3", tokOwner, 200, &i)
	if i.Description != "[[color:red:red]] see [[SEC-1]]" || !i.DescriptionExact || !strings.Contains(i.DescriptionMarkdown, "SEC-1") {
		t.Errorf("exact: %q %v %q", i.Description, i.DescriptionExact, i.DescriptionMarkdown)
	}
	w.get("/api/v1/issues/OPN-4", tokOwner, 200, &i)
	if i.DescriptionExact || i.Description != "ask @a-00000000-0000-7000-8000-000000000000" {
		t.Errorf("not exact: %q %v", i.Description, i.DescriptionExact)
	}
}

// FR-151.4: the issue list pages by cursor, 50 a page by default, at most
// 100; a page neither repeats nor skips an issue when others change; a
// cursor of another filter answers 422.
func TestAPIIssuePaging(t *testing.T) {
	w := newWorld(t, worldOptions{now: ticking()})
	for n := range 9 {
		w.e.Do(t, tracker.CreateIssue{By: w.by("owner"), ID: w.nid(fmt.Sprintf("p%d", n)), Project: w.ids["opn"], Type: tracker.Task,
			Summary: fmt.Sprintf("Item %d", n%3)}) // summaries tie in threes
	}
	all := func(query string, mutate func(page int)) []string {
		var keys []string
		cursor := ""
		for page := 0; ; page++ {
			var p api.IssuePage
			w.get("/api/v1/issues?"+query+"&limit=4&cursor="+url.QueryEscape(cursor), tokOwner, 200, &p)
			if len(p.Issues) > 4 {
				t.Fatalf("a page of %d", len(p.Issues))
			}
			for _, i := range p.Issues {
				keys = append(keys, i.Key)
			}
			if mutate != nil {
				mutate(page)
			}
			if p.Next == "" {
				return keys
			}
			cursor = p.Next
		}
	}
	for _, query := range []string{"project=OPN", "project=OPN&sort=summary&dir=asc", "project=OPN&sort=summary&dir=desc", "project=OPN&sort=key",
		"project=OPN&sort=due", "project=OPN&sort=assignee&dir=desc", "project=OPN&sort=points"} {
		before := all(query, nil)
		sorted := slices.Sorted(slices.Values(before))
		if len(before) < 11 || len(slices.Compact(sorted)) != len(before) {
			t.Fatalf("%s: %v", query, before)
		}
		n := 0
		during := all(query, func(page int) {
			if page == 0 {
				// A new issue sorts before the cursor or after it, and one
				// already seen changes: neither repeats nor drops one.
				n++
				w.e.Do(t, tracker.CreateIssue{By: w.by("owner"), Project: w.ids["opn"], Type: tracker.Task, Summary: fmt.Sprintf("New %s %d", query, n)})
				w.e.Do(t, tracker.SetPriority{By: w.by("owner"), Issue: w.ids["p0"], Priority: tracker.High})
			}
		})
		seen := map[string]int{}
		for _, k := range during {
			seen[k]++
		}
		for _, k := range before {
			if seen[k] != 1 {
				t.Errorf("%s: %s %d times in %v", query, k, seen[k], during)
			}
		}
	}
	var p api.IssuePage
	w.get("/api/v1/issues?project=OPN&limit=2", tokOwner, 200, &p)
	res, body := w.call("GET", "/api/v1/issues?project=OPN&type=task&limit=2&cursor="+url.QueryEscape(p.Next), tokOwner, "")
	if e := errorOf(t, body); res.StatusCode != http.StatusUnprocessableEntity || e.Code != api.CodeRefused || e.Field != "cursor" {
		t.Errorf("another filter's cursor: %d %s", res.StatusCode, body)
	}
	res, body = w.call("GET", "/api/v1/issues?project=OPN&sort=summary&limit=2&cursor="+url.QueryEscape(p.Next), tokOwner, "")
	if res.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("another sort's cursor: %d %s", res.StatusCode, body)
	}
	res, _ = w.call("GET", "/api/v1/issues?cursor=garbage", tokOwner, "")
	if res.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("a garbled cursor: %d", res.StatusCode)
	}
	for _, q := range []string{"limit=0", "limit=x", "page=2", "colour=red"} {
		if res, body := w.call("GET", "/api/v1/issues?"+q, tokOwner, ""); res.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: %d %s", q, res.StatusCode, body)
		}
	}
	// More issues than a page holds, so the clamp has something to cut.
	w.e.Do(t, writer.Func(func(tx *writer.Tx) error {
		for i := range api.MaxIssues + 1 {
			cmd := tracker.CreateIssue{By: w.by("owner"), Project: w.ids["opn"], Type: tracker.Task, Summary: fmt.Sprintf("Bulk %d", i)}
			if err := cmd.Apply(tx); err != nil {
				return err
			}
		}
		return nil
	}))
	w.get("/api/v1/issues?limit=500", tokOwner, 200, &p)
	if len(p.Issues) != api.MaxIssues || p.Next == "" {
		t.Errorf("limit 500 gives %d", len(p.Issues))
	}
}

// FR-151.4, FR-69: the activity, oldest first, 100 a page, its cursor a
// position in the log, the person's rights applied.
func TestAPIActivity(t *testing.T) {
	w := newWorld(t, worldOptions{now: ticking()})
	since := url.QueryEscape(time.Now().Add(-time.Hour).Format(time.RFC3339))
	var first api.ActivityPage
	w.get("/api/v1/activity?since="+since, tokOwner, 200, &first)
	if len(first.Changes) < 4 || first.Changes[0].Kind != api.KindCreated || first.Changes[0].Issue != "SEC-1" || first.Next == "" {
		t.Fatalf("activity: %+v", first)
	}
	if first.Changes[0].Person.Name != "The owner" {
		t.Errorf("person: %+v", first.Changes[0].Person)
	}
	kinds := map[string]bool{}
	for _, c := range first.Changes {
		kinds[c.Kind] = true
	}
	if !kinds[api.KindCommented] || !kinds[api.KindChanged] {
		t.Errorf("kinds: %v", kinds)
	}
	var empty api.ActivityPage
	w.get("/api/v1/activity?cursor="+first.Next, tokOwner, 200, &empty)
	if len(empty.Changes) != 0 || empty.Next != first.Next {
		t.Errorf("after the head: %+v", empty)
	}
	for range 130 {
		w.e.Do(t, tracker.SetPriority{By: w.by("member"), Issue: w.ids["sec1"], Priority: tracker.High})
		w.e.Do(t, tracker.SetPriority{By: w.by("member"), Issue: w.ids["sec1"], Priority: tracker.Low})
	}
	w.e.Do(t, tracker.SetSummary{By: w.by("owner"), Issue: w.ids["story"], Summary: "Renamed"})
	var a, b api.ActivityPage
	w.get("/api/v1/activity?cursor="+first.Next, tokOwner, 200, &a)
	if len(a.Changes) != 100 || a.Changes[0].Fields[0] != "priority" {
		t.Fatalf("a page: %d %+v", len(a.Changes), a.Changes[:1])
	}
	w.get("/api/v1/activity?cursor="+a.Next, tokOwner, 200, &b)
	if len(b.Changes) != 100 {
		t.Errorf("second page: %d changes, not 100", len(b.Changes))
	}
	total := 100
	for cur := a.Next; ; {
		var p api.ActivityPage
		w.get("/api/v1/activity?cursor="+cur, tokOwner, 200, &p)
		total += len(p.Changes)
		if len(p.Changes) == 0 {
			break
		}
		cur = p.Next
	}
	if total != 261 {
		t.Errorf("%d changes after the first page, not 261", total)
	}
	// other reads none of SEC's changes: only the rename.
	var o api.ActivityPage
	w.get("/api/v1/activity?cursor="+first.Next, tokOther, 200, &o)
	if len(o.Changes) != 1 || o.Changes[0].Issue != "OPN-2" || !slices.Equal(o.Changes[0].Fields, []string{"summary"}) {
		t.Errorf("other's: %+v", o.Changes)
	}
	for _, q := range []string{"since=yesterday", "cursor=-1", "cursor=x"} {
		if res, _ := w.call("GET", "/api/v1/activity?"+q, tokOwner, ""); res.StatusCode/100 != 4 {
			t.Errorf("%s: %d", q, res.StatusCode)
		}
	}
}

// ticking is a clock a second further on every call: no limit ends a
// test of many calls.
func ticking() func() time.Time {
	start, n := time.Now(), atomic.Int64{}
	return func() time.Time { return start.Add(time.Duration(n.Add(1)) * time.Second) }
}

// FR-151.11: reads take 40 at once, then 20 a second, per token; over it
// 429 with Retry-After.
func TestAPILimits(t *testing.T) {
	at := time.Now()
	w := newWorld(t, worldOptions{now: func() time.Time { return at }})
	for n := range 40 {
		if res, _ := w.call("GET", "/api/v1/projects", tokOther, ""); res.StatusCode != http.StatusOK {
			t.Fatalf("read %d: %d", n, res.StatusCode)
		}
	}
	res, body := w.call("GET", "/api/v1/projects", tokOther, "")
	if res.StatusCode != http.StatusTooManyRequests || res.Header.Get("Retry-After") != "1" || errorOf(t, body).Code != api.CodeRateLimited {
		t.Errorf("read 41: %d %q %s", res.StatusCode, res.Header.Get("Retry-After"), body)
	}
	if res, _ := w.call("GET", "/api/v1/projects", tokMember, ""); res.StatusCode != http.StatusOK {
		t.Errorf("another token: %d", res.StatusCode)
	}
	g := w.h.Guard()
	tok := api.Token{ID: "creator"}
	for n := range 30 {
		if e := g.Limit(tok, api.ClassCreate); e != nil {
			t.Fatalf("create %d: %v", n, e)
		}
	}
	if e := g.Limit(tok, api.ClassCreate); e == nil || e.RetryAfter != time.Second {
		t.Errorf("create 31: %+v", e)
	}
	for n := range 60 {
		if e := g.Limit(tok, api.ClassWrite); e != nil {
			t.Fatalf("change %d: %v", n, e)
		}
	}
	if e := g.Limit(tok, api.ClassWrite); e == nil {
		t.Error("change 61 went through")
	}
}

// countingSvc is the Service with a create that counts its calls.
type countingSvc struct {
	*api.Svc
	creates atomic.Int64
}

func (s *countingSvc) CreateIssue(ctx context.Context, c api.Caller, in api.NewIssue) (api.Issue, error) {
	n := s.creates.Add(1)
	if in.Summary == "" {
		return api.Issue{}, &api.Error{Status: http.StatusUnprocessableEntity, Code: api.CodeRefused, Field: "summary", Message: "The summary is empty."}
	}
	return api.Issue{IssueSummary: api.IssueSummary{Key: fmt.Sprintf("OPN-%d", 100+n), Summary: in.Summary + " " + c.Op}, Version: "1.1"}, nil
}

// FR-151.9, FR-151.3: an Idempotency-Key replays the kept answer for the
// same route and body and refuses another; a read-only token's write
// answers 403 before the Service runs.
func TestAPIIdempotency(t *testing.T) {
	svc := &countingSvc{}
	w := newWorld(t, worldOptions{service: func(s *api.Svc) api.Service { svc.Svc = s; return svc }})
	body := `{"project":"OPN","type":"task","summary":"Plan"}`
	res1, b1 := w.call("POST", "/api/v1/issues", tokOwner, body, "Idempotency-Key", "key-1")
	if res1.StatusCode != http.StatusCreated || !strings.Contains(b1, "Plan key-1") || res1.Header.Get("ETag") != `"1.1"` {
		t.Fatalf("first: %d %s", res1.StatusCode, b1)
	}
	res2, b2 := w.call("POST", "/api/v1/issues", tokOwner, body, "Idempotency-Key", "key-1")
	if res2.StatusCode != http.StatusCreated || b2 != b1 || res2.Header.Get("Idempotent-Replayed") != "true" || svc.creates.Load() != 1 {
		t.Errorf("replay: %d %s, %d calls", res2.StatusCode, b2, svc.creates.Load())
	}
	// The same body in another order and spacing is the same body, as MCP
	// sends it.
	res, b := w.call("POST", "/api/v1/issues", tokOwner, `{ "summary": "Plan", "type": "task", "project": "OPN" }`, "Idempotency-Key", "key-1")
	if res.StatusCode != http.StatusCreated || b != b1 || svc.creates.Load() != 1 {
		t.Errorf("the body reordered: %d %s", res.StatusCode, b)
	}
	res, b = w.call("POST", "/api/v1/issues", tokOwner, `{"project":"OPN","type":"task","summary":"Other"}`, "Idempotency-Key", "key-1")
	if res.StatusCode != http.StatusUnprocessableEntity || errorOf(t, b).Code != api.CodeIdempotencyMismatch {
		t.Errorf("another body: %d %s", res.StatusCode, b)
	}
	res, b = w.call("POST", "/api/v1/issues/OPN-2/comments", tokOwner, body, "Idempotency-Key", "key-1")
	if res.StatusCode != http.StatusUnprocessableEntity || errorOf(t, b).Code != api.CodeIdempotencyMismatch {
		t.Errorf("another route: %d %s", res.StatusCode, b)
	}
	// Another token's key is its own.
	res, b = w.call("POST", "/api/v1/issues", tokMember, body, "Idempotency-Key", "key-1")
	if res.StatusCode != http.StatusCreated || b == b1 {
		t.Errorf("another token: %d %s", res.StatusCode, b)
	}
	// A refusal is not kept: the same key runs again, and the corrected
	// body runs and is kept.
	n := svc.creates.Load()
	for range 2 {
		res, b = w.call("POST", "/api/v1/issues", tokOwner, `{"project":"OPN","type":"task","summary":""}`, "Idempotency-Key", "key-2")
		if res.StatusCode != http.StatusUnprocessableEntity || errorOf(t, b).Field != "summary" || res.Header.Get("Idempotent-Replayed") != "" {
			t.Errorf("a refusal: %d %s", res.StatusCode, b)
		}
	}
	if svc.creates.Load() != n+2 {
		t.Errorf("a refusal was kept: %d calls, not 2", svc.creates.Load()-n)
	}
	res, b = w.call("POST", "/api/v1/issues", tokOwner, `{"project":"OPN","type":"task","summary":"Fixed"}`, "Idempotency-Key", "key-2")
	if res.StatusCode != http.StatusCreated {
		t.Errorf("the corrected retry: %d %s", res.StatusCode, b)
	}
	if res, _ = w.call("POST", "/api/v1/issues", tokOwner, `{"project":"OPN","type":"task","summary":"Fixed"}`, "Idempotency-Key", "key-2"); res.Header.Get("Idempotent-Replayed") != "true" {
		t.Errorf("the corrected retry was not kept: %d", res.StatusCode)
	}
	n = svc.creates.Load()
	w.call("POST", "/api/v1/issues", tokOwner, body)
	w.call("POST", "/api/v1/issues", tokOwner, body)
	if svc.creates.Load() != n+2 {
		t.Errorf("without a key: %d calls, not 2", svc.creates.Load()-n)
	}
	for _, key := range []string{strings.Repeat("k", 65), "tab\there"} {
		if res, _ := w.call("POST", "/api/v1/issues", tokOwner, body, "Idempotency-Key", key); res.StatusCode != http.StatusBadRequest {
			t.Errorf("key %q: %d", key, res.StatusCode)
		}
	}
	// A read-only token writes nothing, whatever the route.
	n = svc.creates.Load()
	for _, r := range [][2]string{{"POST", "/api/v1/projects"}, {"POST", "/api/v1/issues"}, {"PATCH", "/api/v1/issues/OPN-2"}, {"POST", "/api/v1/issues/OPN-2/transitions"},
		{"POST", "/api/v1/issues/OPN-2/comments"}, {"POST", "/api/v1/issues/OPN-2/links"}} {
		res, b := w.call(r[0], r[1], tokReadOnly, body)
		if res.StatusCode != http.StatusForbidden || errorOf(t, b).Code != api.CodeForbidden {
			t.Errorf("read-only %s %s: %d %s", r[0], r[1], res.StatusCode, b)
		}
	}
	if svc.creates.Load() != n {
		t.Error("a read-only token's write ran")
	}
	// The kept answers go once a day has passed.
	w.e.Do(t, api.Prune(time.Now().Add(25*time.Hour)))
	if res, _ := w.call("POST", "/api/v1/issues", tokOwner, `{"project":"OPN","type":"task","summary":"Other"}`, "Idempotency-Key", "key-1"); res.StatusCode != http.StatusCreated {
		t.Errorf("after the prune: %d", res.StatusCode)
	}
}

// FR-151.4, FR-51: a filter value the issue list does not have answers
// 400 with its field instead of being dropped; a status filters by id or
// name, a person by id, me or unassigned.
func TestAPIIssueFilters(t *testing.T) {
	w := newWorld(t, worldOptions{})
	w.e.Do(t, tracker.SetStatus{By: w.by("owner"), Issue: w.ids["story"], Seen: tracker.AnyVersion, Status: "inprogress"})
	w.e.Do(t, tracker.SetStatus{By: w.by("owner"), Issue: w.ids["sec1"], Seen: tracker.AnyVersion, Status: "inprogress"})
	w.e.Do(t, tracker.RenameStatus{By: w.by("owner"), Project: w.ids["sec"], Status: "inprogress", Name: "QA"})
	keys := func(q string) []string {
		t.Helper()
		var page api.IssuePage
		w.get("/api/v1/issues?"+q, tokOwner, 200, &page)
		var out []string
		for _, i := range page.Issues {
			out = append(out, i.Key)
		}
		slices.Sort(out)
		return out
	}
	for q, want := range map[string][]string{
		"project=OPN&status=todo":                    {"OPN-1"},
		"project=OPN&status=To+Do":                   {"OPN-1"},
		"project=OPN&status=in+progress":             {"OPN-2"},
		"project=OPN&status=todo&status=In+Progress": {"OPN-1", "OPN-2"},
		"project=OPN&status=Done":                    nil,
		"project=OPN&assignee=me":                    {"OPN-2"},
		"project=OPN&assignee=unassigned":            {"OPN-1"},
		"project=OPN&assignee=" + w.p["owner"].ID:    {"OPN-2"},
		"project=OPN&reporter=me&type=epic":          {"OPN-1"},
		"project=OPN&q=":                             {"OPN-1", "OPN-2"},
		// A status is resolved in each project: SEC's QA is not OPN's In Progress.
		"status=QA":         {"SEC-1"},
		"status=inprogress": {"OPN-2", "SEC-1"},
	} {
		if got := keys(q); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", q, got, want)
		}
	}
	for q, field := range map[string]string{
		"status=Nowhere": "status", "priority=urgent": "priority", "type=saga": "type", "category=later": "category",
		"assignee=nobody": "assignee", "reporter=unassigned": "reporter", "due_from=2026-13-45": "due_from", "created_to=yesterday": "created_to",
		"sprint=next": "sprint", "label=" + url.QueryEscape("two words"): "label", "sort=colour": "sort", "dir=sideways": "dir",
		"due_to=2026-01-01&due_to=2026-02-01": "due_to",
	} {
		res, b := w.call("GET", "/api/v1/issues?"+q, tokOwner, "")
		if e := errorOf(t, b); res.StatusCode != http.StatusBadRequest || e.Code != api.CodeInvalid || e.Field != field {
			t.Errorf("%s: %d %s, want 400 on %s", q, res.StatusCode, b, field)
		}
	}
}

// FR-151.9: If-Match is part of the request a key names, and an expired
// answer is replaced by the next call's.
func TestAPIIdempotencyIfMatchAndExpiry(t *testing.T) {
	var mu sync.Mutex
	now := time.Now()
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	w := newWorld(t, worldOptions{now: clock})
	var is api.Issue
	etag := w.get("/api/v1/issues/OPN-2", tokOwner, 200, &is).Get("ETag")
	res, b := w.call("PATCH", "/api/v1/issues/OPN-2", tokOwner, `{"priority":"high"}`, "Idempotency-Key", "m-1", "If-Match", etag)
	if res.StatusCode != 200 {
		t.Fatalf("first: %d %s", res.StatusCode, b)
	}
	res, b = w.call("PATCH", "/api/v1/issues/OPN-2", tokOwner, `{"priority":"high"}`, "Idempotency-Key", "m-1")
	if res.StatusCode != http.StatusUnprocessableEntity || errorOf(t, b).Code != api.CodeIdempotencyMismatch {
		t.Errorf("without the If-Match: %d %s", res.StatusCode, b)
	}
	mu.Lock()
	now = now.Add(25 * time.Hour)
	mu.Unlock()
	res, b = w.call("PATCH", "/api/v1/issues/OPN-2", tokOwner, `{"priority":"low"}`, "Idempotency-Key", "m-1")
	if res.StatusCode != 200 || res.Header.Get("Idempotent-Replayed") != "" {
		t.Fatalf("after a day: %d %s", res.StatusCode, b)
	}
	res, b = w.call("PATCH", "/api/v1/issues/OPN-2", tokOwner, `{"priority":"low"}`, "Idempotency-Key", "m-1")
	if res.StatusCode != 200 || res.Header.Get("Idempotent-Replayed") != "true" {
		t.Errorf("the answer that replaced the expired one: %d %s", res.StatusCode, b)
	}
}

// FR-151.9: with a key, a write runs on to its end and keeps its answer
// when the client leaves.
func TestGuardOnceOutlivesTheClient(t *testing.T) {
	w := newWorld(t, worldOptions{})
	g := w.h.Guard()
	ctx, cancel := context.WithCancel(context.Background())
	c := api.Caller{Token: api.Token{ID: "t1", Person: w.p["owner"], Write: true}, Op: "leave-1"}
	req := api.Request{Route: "POST /api/v1/issues", Body: []byte(`{}`)}
	r, err := g.Once(ctx, c, req, func(ctx context.Context, _ api.Caller) api.Reply {
		cancel()
		if ctx.Err() != nil {
			return api.Reply{Status: 500}
		}
		return api.Reply{Status: 201, Body: []byte(`{"ok":true}`)}
	})
	if err != nil || r.Status != 201 {
		t.Fatalf("%+v %v", r, err)
	}
	r, err = g.Once(context.Background(), c, req, func(context.Context, api.Caller) api.Reply { return api.Reply{Status: 500} })
	if err != nil || !r.Replayed || r.Status != 201 {
		t.Errorf("not kept: %+v %v", r, err)
	}
}

// FR-151.5, FR-151.6: the write routes parse their bodies: unknown fields
// and malformed JSON answer 400, a known route with another method 405.
func TestAPIWriteBodies(t *testing.T) {
	w := newWorld(t, worldOptions{})
	for _, c := range []struct{ method, path, body, field string }{
		{"POST", "/api/v1/issues", `{"project":"OPN","colour":"red"}`, "colour"},
		{"POST", "/api/v1/issues", `[1]`, ""},
		{"PATCH", "/api/v1/issues/OPN-2", `{"status":"done"}`, "status"},
		{"PATCH", "/api/v1/issues/OPN-2", `{"description_replace":"yes"}`, "description_replace"},
		{"PATCH", "/api/v1/issues/OPN-2", `null`, ""},
		{"POST", "/api/v1/issues/OPN-2/transitions", `{"status":1}`, "status"},
		{"POST", "/api/v1/issues/OPN-2/links", `{"kind":"blocks","issue":"OPN-1"} {}`, ""},
		{"POST", "/api/v1/issues/OPN-2/links", `{"kind":"blocks","issue":"OPN-1"}}`, ""},
		{"POST", "/api/v1/issues/OPN-2/links", `{"kind":"blocks","issue":"OPN-1"}]`, ""},
	} {
		res, b := w.call(c.method, c.path, tokOwner, c.body)
		if e := errorOf(t, b); res.StatusCode != http.StatusBadRequest || e.Code != api.CodeInvalid || e.Field != c.field {
			t.Errorf("%s %s %s: %d %s", c.method, c.path, c.body, res.StatusCode, b)
		}
	}
	// FR-151.8: a body that is no object says so.
	for _, body := range []string{`[1]`, `[]`, `"text"`, `3`} {
		if _, b := w.call("POST", "/api/v1/issues", tokOwner, body); errorOf(t, b).Message != "The body is not a JSON object." {
			t.Errorf("%s: %s", body, b)
		}
	}
	// FR-151.9: a trailing bracket makes another body for a key.
	if api.CanonicalHash([]byte(`{"a":1}}`)) == api.CanonicalHash([]byte(`{"a":1}`)) {
		t.Error("a trailing } hashes as the body without it")
	}
	// FR-151.7: If-Match is the strong ETag; the version bare passes too,
	// as MCP sends it.
	for _, m := range []string{`W/"4.1"`, `W/4.1`, `"4"1"`, `"4.1`} {
		res, b := w.call("PATCH", "/api/v1/issues/OPN-2", tokOwner, `{"summary":"x"}`, "If-Match", m)
		if e := errorOf(t, b); res.StatusCode != http.StatusBadRequest || e.Field != "If-Match" {
			t.Errorf("If-Match %s: %d %s", m, res.StatusCode, b)
		}
	}
	res, _ := w.call("DELETE", "/api/v1/issues/OPN-2", tokOwner, "")
	if res.StatusCode != http.StatusMethodNotAllowed || !strings.Contains(res.Header.Get("Allow"), "PATCH") {
		t.Errorf("DELETE: %d %q", res.StatusCode, res.Header.Get("Allow"))
	}
	if res, _ := w.call("GET", "/api/v1/nothing", tokOwner, ""); res.StatusCode != http.StatusNotFound {
		t.Errorf("an unknown route: %d", res.StatusCode)
	}
}

// FR-151.12: the OpenAPI document lists exactly the routes the server
// registers.
func TestAPIOpenAPI(t *testing.T) {
	w := newWorld(t, worldOptions{})
	var doc struct {
		OpenAPI string                    `json:"openapi"`
		Paths   map[string]map[string]any `json:"paths"`
	}
	w.get("/api/v1/openapi.json", "", 200, &doc)
	var listed []string
	for path, ops := range doc.Paths {
		for method := range ops {
			listed = append(listed, strings.ToUpper(method)+" "+path)
		}
	}
	slices.Sort(listed)
	routes := w.h.Routes()
	slices.Sort(routes)
	if doc.OpenAPI != "3.1.0" || !slices.Equal(listed, routes) {
		t.Errorf("the document lists\n%v\nthe server registers\n%v", listed, routes)
	}
}

// FR-151.14, NFR-06: no GET of the API writes, as any token.
func TestAPIGetsWriteNothing(t *testing.T) {
	w := newWorld(t, worldOptions{})
	if err := w.e.W.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	before := w.e.Fingerprint(t)
	for _, route := range w.h.Routes() {
		method, path, _ := strings.Cut(route, " ")
		if method != "GET" {
			continue
		}
		path = strings.ReplaceAll(path, "projects/{key}", "projects/OPN")
		path = strings.ReplaceAll(path, "{key}", "OPN-2")
		for _, tok := range []string{"", tokOwner, tokOther, tokReadOnly, "tk_nobody"} {
			res, body := w.call("GET", path, tok, "")
			if res.StatusCode >= 500 {
				t.Errorf("GET %s: %d %s", path, res.StatusCode, body)
			}
		}
	}
	if err := w.e.W.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if w.e.Fingerprint(t) != before {
		t.Error("a GET of the API wrote to the database")
	}
}

// FR-151.5, FR-02: POST /api/v1/projects runs the page's Create project as
// the token's person: the project as the list holds it, its creator its
// lead unless lead names another; a taken or malformed key and a lead who
// is no active account are refusals on their field, and store nothing; a
// person who may not act is denied; a key replays the first answer.
func TestAPICreateProject(t *testing.T) {
	w := newWorld(t, worldOptions{})
	count := func() (n int) {
		if err := w.e.DB.R.QueryRow(`SELECT count(*) FROM projects`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	res, b := w.call("POST", "/api/v1/projects", tokOwner, `{"key":"ops","name":"Operations","description":"Servers."}`, "Idempotency-Key", "p-1")
	var p api.Project
	if res.StatusCode != http.StatusCreated || json.Unmarshal([]byte(b), &p) != nil {
		t.Fatalf("create: %d %s", res.StatusCode, b)
	}
	if p.Key != "OPS" || p.Name != "Operations" || p.Lead == nil || p.Lead.ID != w.p["owner"].ID || len(p.Statuses) == 0 || p.OpenIssues != 0 {
		t.Errorf("FR-02: created %+v", p)
	}
	var list struct{ Projects []api.Project }
	w.get("/api/v1/projects", tokOther, 200, &list)
	if i := slices.IndexFunc(list.Projects, func(x api.Project) bool { return x.Key == "OPS" }); i < 0 || !reflect.DeepEqual(list.Projects[i], p) {
		t.Errorf("FR-151.5: the answer %+v is not the list's %+v", p, list.Projects)
	}
	n := count()
	if n != 3 {
		t.Errorf("%d projects after creating one", n)
	}
	res, again := w.call("POST", "/api/v1/projects", tokOwner, `{ "name": "Operations", "key": "ops", "description": "Servers." }`, "Idempotency-Key", "p-1")
	if res.StatusCode != http.StatusCreated || again != b || res.Header.Get("Idempotent-Replayed") != "true" || count() != n {
		t.Errorf("FR-151.9: the replay %d %s", res.StatusCode, again)
	}

	res, b = w.call("POST", "/api/v1/projects", tokMember, `{"key":"app","name":"App","lead":"`+w.p["other"].ID+`"}`)
	if res.StatusCode != http.StatusCreated || json.Unmarshal([]byte(b), &p) != nil || p.Lead == nil || p.Lead.ID != w.p["other"].ID {
		t.Errorf("a lead named: %d %s", res.StatusCode, b)
	}

	inactive := w.p["other"]
	inactive.Inactive = true
	w.auth.tokens["tk_inactive"] = api.Token{ID: "t5", Person: inactive, Write: true}
	n = count()
	for _, c := range []struct {
		token, body, code, field, msg string
		status                        int
	}{
		{tokReadOnly, `{"key":"RO","name":"Read only"}`, api.CodeForbidden, "", "This token may only read.", 403},
		{"tk_inactive", `{"key":"NOPE","name":"Nope"}`, api.CodeForbidden, "", "You cannot create projects or spaces.", 403},
		{tokOwner, `{"key":"sec","name":"Again"}`, api.CodeRefused, "key", "The key SEC is taken.", 422}, // FR-02.2
		{tokOwner, `{"key":"W1","name":"Bad"}`, api.CodeRefused, "key", "A key has 2 to 6 letters A to Z.", 422},
		{tokOwner, `{"key":"NEW","name":" "}`, api.CodeRefused, "name", "A name has 1 to 100 characters.", 422},
		{tokOwner, `{"key":"NEW","name":"New","lead":"` + people.NewAccountID() + `"}`, api.CodeRefused, "lead", "That person does not exist.", 422},
		{tokOwner, `{"key":"NEW","name":"New","lead":"x"}`, api.CodeRefused, "lead", "That person does not exist.", 422},
		{tokOwner, `{"key":"NEW","name":"New","colour":"red"}`, api.CodeInvalid, "colour", "There is no field colour.", 400},
	} {
		res, b := w.call("POST", "/api/v1/projects", c.token, c.body)
		e := errorOf(t, b)
		if res.StatusCode != c.status || e.Code != c.code || e.Field != c.field || e.Message != c.msg {
			t.Errorf("%s: %d %s", c.body, res.StatusCode, b)
		}
	}
	if count() != n {
		t.Errorf("a refused create stored a project: %d, not %d", count(), n)
	}
}

// FR-151.9: a write whose answer could not be kept is not run again for
// its key: the retry answers 409 and changes nothing.
func TestAPIIdempotencyLostAnswer(t *testing.T) {
	w := newWorld(t, worldOptions{})
	w.e.Do(t, writer.Func(func(tx *writer.Tx) error {
		_, err := tx.Exec(`CREATE TRIGGER lose_answer BEFORE INSERT ON api_idempotency WHEN NEW.status <> 0 BEGIN SELECT RAISE(ABORT, 'lost'); END;
			CREATE TRIGGER lose_answer2 BEFORE UPDATE ON api_idempotency WHEN NEW.status <> 0 BEGIN SELECT RAISE(ABORT, 'lost'); END`)
		return err
	}))
	body := `{"project":"OPN","type":"task","summary":"Lost answer"}`
	if res, b := w.call("POST", "/api/v1/issues", tokOwner, body, "Idempotency-Key", "lost-1"); res.StatusCode != 500 {
		t.Fatalf("the first call: %d %s", res.StatusCode, b)
	}
	res, b := w.call("POST", "/api/v1/issues", tokOwner, body, "Idempotency-Key", "lost-1")
	if res.StatusCode != http.StatusConflict {
		t.Errorf("the retry: %d %s", res.StatusCode, b)
	}
	var n int
	w.e.DB.R.QueryRow(`SELECT count(*) FROM issues WHERE summary = 'Lost answer'`).Scan(&n)
	if n != 1 {
		t.Errorf("%d issues, want 1", n)
	}
}

// FR-151.5: unlinking with the inverse of a stored link changes nothing;
// a kind whose sides read alike unlinks from either side.
func TestAPIUnlinkInverse(t *testing.T) {
	w := newWorld(t, worldOptions{})
	var a, b api.Issue
	w.want(201, &a, "POST", "/api/v1/issues", tokOwner, `{"project":"OPN","type":"task","summary":"A"}`)
	w.want(201, &b, "POST", "/api/v1/issues", tokOwner, `{"project":"OPN","type":"task","summary":"B"}`)
	has := func(key, kind, other string) bool {
		var is api.Issue
		w.get("/api/v1/issues/"+key, tokOwner, 200, &is)
		return slices.Contains(is.Links, api.IssueLink{Kind: kind, Issue: other})
	}
	links := "/api/v1/issues/" + a.Key + "/links"
	w.want(201, nil, "POST", links, tokOwner, `{"kind":"blocks","issue":"`+b.Key+`"}`)
	w.want(200, nil, "DELETE", links, tokOwner, `{"kind":"is blocked by","issue":"`+b.Key+`"}`)
	if !has(a.Key, "blocks", b.Key) || !has(b.Key, "is blocked by", a.Key) {
		t.Error("unlinking the inverse removed the link")
	}
	w.want(200, nil, "DELETE", links, tokOwner, `{"kind":"blocks","issue":"`+b.Key+`"}`)
	if has(a.Key, "blocks", b.Key) || has(b.Key, "is blocked by", a.Key) {
		t.Error("the link stays")
	}
	w.want(201, nil, "POST", links, tokOwner, `{"kind":"relates to","issue":"`+b.Key+`"}`)
	w.want(200, nil, "DELETE", "/api/v1/issues/"+b.Key+"/links", tokOwner, `{"kind":"relates to","issue":"`+a.Key+`"}`)
	if has(a.Key, "relates to", b.Key) {
		t.Error("relates to stays when unlinked from the other side")
	}
}

type failingSvc struct{ *api.Svc }

func (s failingSvc) CreateIssue(context.Context, api.Caller, api.NewIssue) (api.Issue, error) {
	return api.Issue{}, fmt.Errorf("disk on fire")
}

// FR-151.8: a write's failure of the server answers a bare 500, and the log
// says what failed.
func TestAPIWriteFailureLogged(t *testing.T) {
	w := newWorld(t, worldOptions{service: func(s *api.Svc) api.Service { return failingSvc{s} }})
	res, b := w.call("POST", "/api/v1/issues", tokOwner, `{"project":"OPN","type":"task","summary":"x"}`)
	if res.StatusCode != 500 || strings.Contains(b, "disk") {
		t.Errorf("%d %s", res.StatusCode, b)
	}
	if !strings.Contains(w.e.Logs(), `err="disk on fire"`) {
		t.Errorf("the failure is not logged:\n%s", w.e.Logs())
	}
}

// FR-151.3: a write without the right answers 403 before the API checks
// the description's exactness, a page's body or a parent.
func TestAPIRightBeforeRefusal(t *testing.T) {
	w := pageWorld(t)
	ghost := json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"mention","attrs":{"personId":"a-00000000-0000-7000-8000-000000000000","label":"Ghost"}}]}]}`)
	w.e.Do(t, tracker.SetDescription{By: w.by("owner"), Issue: w.ids["sec1"], Description: ghost})
	w.e.Do(t, writer.Func(func(tx *writer.Tx) error {
		return access.SetMember(tx, access.ProjectScope(w.ids["sec"]), w.p["member"].ID, access.Viewer, w.p["owner"].ID, time.Now())
	}))
	for _, body := range []string{`{"description":"Mine"}`, `{"parent":"NOPE-1"}`} {
		if res, b := w.call("PATCH", "/api/v1/issues/SEC-1", tokMember, body); res.StatusCode != 403 {
			t.Errorf("%s by a reader: %d %s", body, res.StatusCode, b)
		}
	}
	w.e.Do(t, wiki.SetDocument{By: w.by("owner"), Page: w.ids["plans"], Doc: ghost})
	for _, h := range [][]string{nil, {"If-Match", `"0"`}} {
		if res, b := w.call("PUT", "/api/v1/pages/"+w.ids["plans"], tokMember, `{"body":"Plain"}`, h...); res.StatusCode != 403 {
			t.Errorf("a reader's PUT %v: %d %s", h, res.StatusCode, b)
		}
	}
}

type closedSvc struct{ *api.Svc }

func (s closedSvc) CreateIssue(context.Context, api.Caller, api.NewIssue) (api.Issue, error) {
	return api.Issue{}, fmt.Errorf("create: %w", writer.ErrClosed)
}

// FR-151.8: a write the stopping server did not take answers 503 with
// Retry-After, as the pages' actions do, so a client retries it.
func TestAPIWriteWhileStopping(t *testing.T) {
	w := newWorld(t, worldOptions{service: func(s *api.Svc) api.Service { return closedSvc{s} }})
	for _, key := range []string{"", "stop-1"} {
		res, b := w.call("POST", "/api/v1/issues", tokOwner, `{"project":"OPN","type":"task","summary":"x"}`, "Idempotency-Key", key)
		if res.StatusCode != 503 || res.Header.Get("Retry-After") == "" || errorOf(t, b).Code != api.CodeInternal {
			t.Errorf("key %q: %d %q %s", key, res.StatusCode, res.Header.Get("Retry-After"), b)
		}
	}
}

// FR-151.8: of several bad parameters, the answer names the same one
// every time.
func TestAPIFirstBadParameter(t *testing.T) {
	w := newWorld(t, worldOptions{})
	for range 6 { // under the read limit
		if res, b := w.call("GET", "/api/v1/issues?status=nope&project=SEC&colour=red&shade=dark", tokOther, ""); res.StatusCode != 400 || errorOf(t, b).Field != "colour" {
			t.Fatalf("unknown parameters: %d %s", res.StatusCode, b)
		}
		if res, b := w.call("GET", "/api/v1/issues?status=nope&project=SEC", tokOther, ""); res.StatusCode != 404 {
			t.Fatalf("a project other may not read and a bad status: %d %s", res.StatusCode, b)
		}
		if _, b := w.call("GET", "/api/v1/issues/OPN-2?history=x&comments=y", tokOther, ""); errorOf(t, b).Field != "comments" {
			t.Fatalf("comments and history: %s", b)
		}
	}
}

// FR-157.1: like copies a workflow with a status named like a column's
// id, also one whose id AddStatus once made of it ("c1").
func TestAPILikeColumnNamedStatus(t *testing.T) {
	w := newWorld(t, worldOptions{})
	w.e.Do(t, tracker.AddStatus{By: w.by("owner"), Project: w.ids["opn"], Name: "C1", Category: tracker.InProgress})
	var p api.Project
	w.want(201, &p, "POST", "/api/v1/projects", tokOwner, `{"key":"LIK","name":"Like","like":"OPN"}`)
	wf, err := tracker.ProjectWorkflow(context.Background(), w.e.DB.R, w.ids["opn"])
	if err != nil {
		t.Fatal(err)
	}
	if st, ok := wf.Status("c1"); ok {
		t.Errorf("AddStatus gave C1 a column's id: %+v", st)
	}
	w.e.Do(t, writer.Func(func(tx *writer.Tx) error {
		_, err := tx.Exec(`UPDATE lith_event_state SET state = replace(state, '"status-c1"', '"c1"') WHERE stream_id = ?`, w.ids["opn"])
		return err
	}))
	if wf, _ := tracker.ProjectWorkflow(context.Background(), w.e.DB.R, w.ids["opn"]); !slices.ContainsFunc(wf.Statuses, func(s tracker.Status) bool { return s.ID == "c1" }) {
		t.Fatalf("no legacy id: %+v", wf.Statuses)
	}
	w.want(201, &p, "POST", "/api/v1/projects", tokOwner, `{"key":"LIL","name":"Like legacy","like":"OPN"}`)
}
