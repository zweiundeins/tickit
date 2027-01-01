package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/api"
	"github.com/zweiundeins/tickit/internal/wiki"
)

// pageWorld adds to the world a closed space SECS of owner's, with member
// as Viewer, holding the page "Plans".
func pageWorld(t *testing.T) *world {
	t.Helper()
	w := newWorld(t, worldOptions{})
	w.e.Do(t, wiki.CreateSpace{By: w.by("owner"), ID: w.nid("secs"), Home: w.nid("secsHome"), Key: "SECS", Name: "Secret space"})
	w.e.Do(t, writer.Func(func(tx *writer.Tx) error {
		return access.SetMember(tx, access.SpaceScope(w.ids["secs"]), w.p["member"].ID, access.Viewer, w.p["owner"].ID, time.Now())
	}))
	w.e.Do(t, wiki.CreatePage{By: w.by("owner"), ID: w.nid("plans"), Space: w.ids["secs"], Parent: w.ids["secsHome"], Title: "Plans"})
	return w
}

// want calls and fails unless the status is want; v gets the body.
func (w *world) want(status int, v any, method, path, token, body string, header ...string) *http.Response {
	w.t.Helper()
	res, got := w.call(method, path, token, body, header...)
	if res.StatusCode != status {
		w.t.Fatalf("%s %s: %d, want %d: %s", method, path, res.StatusCode, status, got)
	}
	if v != nil {
		if err := json.Unmarshal([]byte(got), v); err != nil {
			w.t.Fatalf("%s %s: %v in %s", method, path, err, got)
		}
	}
	return res
}

// FR-158.1, FR-158.2, FR-158.3: spaces and pages as the token's person
// may read them; a space created through the API, its pages by title a
// page at a time, a page by id and by title with its body in markup and
// its version as the ETag; what the person may not read answers 404.
func TestAPISpacesAndPages(t *testing.T) {
	w := pageWorld(t)
	var spaces struct{ Spaces []api.Space }
	w.get("/api/v1/spaces", tokOther, 200, &spaces)
	if len(spaces.Spaces) != 0 {
		t.Errorf("other's spaces: %+v", spaces.Spaces)
	}
	for _, p := range []string{"/api/v1/spaces/SECS/pages", "/api/v1/spaces/secs/pages/Plans", "/api/v1/pages/" + w.ids["plans"],
		"/api/v1/pages/not-an-id", "/api/v1/spaces/NOPE/pages", "/api/v1/spaces/x/pages"} {
		res, body := w.call("GET", p, tokOther, "")
		if res.StatusCode != http.StatusNotFound || errorOf(t, body).Code != api.CodeNotFound {
			t.Errorf("other GET %s: %d %s", p, res.StatusCode, body)
		}
	}

	var sp api.Space
	w.want(201, &sp, "POST", "/api/v1/spaces", tokOwner, `{"key":"work","name":"Work log","description":"What we did."}`)
	if sp.Key != "WORK" || sp.Name != "Work log" || sp.Home == "" {
		t.Errorf("the new space: %+v", sp)
	}
	w.get("/api/v1/spaces", tokOther, 200, &spaces)
	if len(spaces.Spaces) != 1 || spaces.Spaces[0] != sp {
		t.Errorf("FR-76: other reads the open space: %+v", spaces.Spaces)
	}
	w.get("/api/v1/spaces", tokMember, 200, &spaces)
	if len(spaces.Spaces) != 2 {
		t.Errorf("member's spaces: %+v", spaces.Spaces)
	}
	res, body := w.call("POST", "/api/v1/spaces", tokOwner, `{"key":"WORK","name":"Again"}`)
	if e := errorOf(t, body); res.StatusCode != 422 || e.Code != api.CodeRefused {
		t.Errorf("a taken key: %d %s", res.StatusCode, body)
	}

	var info api.PageInfo
	w.want(201, &info, "POST", "/api/v1/spaces/work/pages", tokOwner, `{"title":"Website","body":"# Log\n\nStarted on [[OPN-1]]."}`)
	if info.Space != "WORK" || info.Parent != sp.Home || info.Title != "Website" || info.Author == nil || info.Author.ID != w.p["owner"].ID {
		t.Errorf("the new page: %+v", info)
	}
	var page api.Page
	h := w.get("/api/v1/pages/"+info.ID, tokOther, 200, &page)
	if !reflect.DeepEqual(page.PageInfo, info) || page.Body != "# Log\n\nStarted on [[OPN-1]]." || !page.BodyExact || !strings.Contains(page.BodyMarkdown, "# Log") ||
		h.Get("ETag") != `"`+info.Version+`"` {
		t.Errorf("GET of the page: %+v %s", page, h.Get("ETag"))
	}
	var again api.Page
	w.get("/api/v1/spaces/Work/pages/WEBSITE", tokOther, 200, &again)
	if again.ID != page.ID || again.Body != page.Body {
		t.Errorf("the page by title: %+v", again)
	}
	w.want(201, nil, "POST", "/api/v1/spaces/WORK/pages", tokOwner, `{"title":"Ops / infra","parent":"`+info.ID+`"}`)
	w.get("/api/v1/spaces/WORK/pages/"+url.PathEscape("ops / INFRA"), tokOther, 200, &again)
	if again.Title != "Ops / infra" || again.Parent != info.ID || again.Body != "" {
		t.Errorf("a child page by an escaped title: %+v", again)
	}
	for _, body := range []string{`{"title":"website"}`, `{"title":""}`, `{"title":"Elsewhere","parent":"` + w.ids["plans"] + `"}`} {
		res, got := w.call("POST", "/api/v1/spaces/WORK/pages", tokOwner, body)
		if e := errorOf(t, got); res.StatusCode != 422 || e.Code != api.CodeRefused || e.Field == "" {
			t.Errorf("POST %s: %d %s", body, res.StatusCode, got)
		}
	}

	var titles []string
	cursor := ""
	for range 5 {
		var list api.PageList
		w.get("/api/v1/spaces/WORK/pages?limit=2&cursor="+url.QueryEscape(cursor), tokMember, 200, &list)
		for _, p := range list.Pages {
			titles = append(titles, p.Title)
		}
		if cursor = list.Next; cursor == "" {
			break
		}
	}
	if !slices.Equal(titles, []string{"Ops / infra", "Website", "Work log"}) {
		t.Errorf("FR-158.1: the pages a page at a time: %v", titles)
	}
	// FR-158.1: a valid cursor of another space's list answers 422.
	var first api.PageList
	w.get("/api/v1/spaces/WORK/pages?limit=2", tokMember, 200, &first)
	if first.Next == "" {
		t.Fatal("no cursor after the first page")
	}
	res, body = w.call("GET", "/api/v1/spaces/SECS/pages?limit=2&cursor="+url.QueryEscape(first.Next), tokMember, "")
	if e := errorOf(t, body); res.StatusCode != 422 || e.Field != "cursor" {
		t.Errorf("a cursor of another space: %d %s", res.StatusCode, body)
	}
	if res, body = w.call("GET", "/api/v1/spaces/SECS/pages?cursor=x", tokMember, ""); res.StatusCode != 422 {
		t.Errorf("a garbled cursor: %d %s", res.StatusCode, body)
	}
}

// FR-158.3: writes respect the token's rights, its permission
// and idempotency keys.
func TestAPIPageWriteRights(t *testing.T) {
	w := pageWorld(t)
	plans := "/api/v1/pages/" + w.ids["plans"] + "/append"
	cases := []struct {
		token, method, path, body string
		status                    int
		code                      string
	}{
		{tokReadOnly, "POST", "/api/v1/spaces", `{"key":"RO","name":"x"}`, 403, api.CodeForbidden},
		{tokReadOnly, "POST", plans, `{"body":"x"}`, 403, api.CodeForbidden},
		{tokMember, "POST", plans, `{"body":"x"}`, 403, api.CodeForbidden},
		{tokMember, "POST", "/api/v1/spaces/SECS/pages", `{"title":"Mine"}`, 403, api.CodeForbidden},
		{tokMember, "PUT", "/api/v1/pages/" + w.ids["plans"], `{"body":"x"}`, 403, api.CodeForbidden},
		{tokOther, "POST", plans, `{"body":"x"}`, 404, api.CodeNotFound},
		{tokOther, "POST", "/api/v1/spaces/SECS/append", `{"title":"Plans","body":"x","create":true}`, 404, api.CodeNotFound},
		{tokOwner, "POST", plans, `{"body":"  "}`, 422, api.CodeRefused},
		{tokOwner, "POST", plans, `{"body":"x","extra":1}`, 400, api.CodeInvalid},
		{tokOwner, "POST", "/api/v1/spaces/SECS/append", `{"title":"Nope","body":"x"}`, 404, api.CodeNotFound},
	}
	for _, c := range cases {
		res, body := w.call(c.method, c.path, c.token, c.body)
		if e := errorOf(t, body); res.StatusCode != c.status || e.Code != c.code {
			t.Errorf("%s %s %s as %s: %d %s", c.method, c.path, c.body, c.token, res.StatusCode, body)
		}
	}
	var first, replay api.Appended
	r1 := w.want(200, &first, "POST", plans, tokOwner, `{"body":"## Once"}`, "Idempotency-Key", "log-1")
	r2 := w.want(200, &replay, "POST", plans, tokOwner, `{"body":"## Once"}`, "Idempotency-Key", "log-1")
	if !reflect.DeepEqual(replay, first) || r2.Header.Get("Idempotent-Replayed") != "true" || r1.Header.Get("ETag") != `"`+first.Version+`"` {
		t.Errorf("FR-151.9: the replay %+v of %+v", replay, first)
	}
	var page api.Page
	w.get("/api/v1/pages/"+w.ids["plans"], tokOwner, 200, &page)
	if strings.Count(page.Body, "Once") != 1 {
		t.Errorf("a replayed append wrote again: %q", page.Body)
	}
	res, body := w.call("POST", plans, tokOwner, `{"body":"## Twice"}`, "Idempotency-Key", "log-1")
	if res.StatusCode != 422 || errorOf(t, body).Code != api.CodeIdempotencyMismatch {
		t.Errorf("another body with the key: %d %s", res.StatusCode, body)
	}
}

// FR-158.4: appends go at the end as one change each, need no version
// and never lose each other, also at once; with create, an append by
// title makes the page it names (201), and appends to it after (200).
func TestAPIAppend(t *testing.T) {
	w := pageWorld(t)
	var made api.Appended
	w.want(201, &made, "POST", "/api/v1/spaces/SECS/append", tokOwner, `{"title":"Website","body":"## Monday\n\nSet up.","create":true}`)
	if !made.Created || made.Title != "Website" || made.Space != "SECS" || made.Parent != w.ids["secsHome"] {
		t.Errorf("the page an append made: %+v", made)
	}
	var next api.Appended
	w.want(200, &next, "POST", "/api/v1/spaces/secs/append", tokOwner, `{"title":"website","body":"## Tuesday","create":true}`)
	if next.Created || next.ID != made.ID || next.Version == made.Version {
		t.Errorf("the second append: %+v after %+v", next, made)
	}
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, body := w.call("POST", "/api/v1/pages/"+made.ID+"/append", tokOwner, fmt.Sprintf(`{"body":"- entry %d"}`, i))
			if res.StatusCode != 200 {
				t.Errorf("append %d: %d %s", i, res.StatusCode, body)
			}
		}()
	}
	wg.Wait()
	var page api.Page
	w.get("/api/v1/pages/"+made.ID, tokOwner, 200, &page)
	if !strings.HasPrefix(page.Body, "## Monday\n\nSet up.\n\n## Tuesday\n\n") {
		t.Errorf("the appends' order: %q", page.Body)
	}
	for i := range 12 {
		if !strings.Contains(page.Body, fmt.Sprintf("entry %d\n", i)) && !strings.HasSuffix(page.Body, fmt.Sprintf("entry %d", i)) {
			t.Errorf("FR-158.4: entry %d is lost: %q", i, page.Body)
		}
	}
}

// FR-158.6: an append that makes its page puts it under parent, a page
// of the space by title or id; parent leaves a page that exists where it
// is, and one that names no page of the space answers 400 and makes
// nothing. Create page takes a parent's title too.
func TestAPIAppendUnderParent(t *testing.T) {
	w := pageWorld(t)
	plans := w.ids["plans"]
	var made api.Appended
	w.want(201, &made, "POST", "/api/v1/spaces/SECS/append", tokOwner, `{"title":"Plans 2026-12","body":"### 19.12.","create":true,"parent":"PLANS"}`)
	if !made.Created || made.Parent != plans {
		t.Errorf("under a parent by title: %+v", made)
	}
	w.want(201, &made, "POST", "/api/v1/spaces/SECS/append", tokOwner, `{"title":"Plans 2027-01","body":"### 02.01.","create":true,"parent":"`+plans+`"}`)
	if !made.Created || made.Parent != plans {
		t.Errorf("under a parent by id: %+v", made)
	}
	var next api.Appended
	w.want(200, &next, "POST", "/api/v1/spaces/SECS/append", tokOwner, `{"title":"Plans","body":"- more","create":true,"parent":"Plans 2027-01"}`)
	if next.Created || next.ID != plans || next.Parent != w.ids["secsHome"] {
		t.Errorf("an append moved the page it found: %+v", next)
	}
	w.want(200, nil, "POST", "/api/v1/spaces/SECS/append", tokOwner, `{"title":"Plans","body":"- more","parent":"nope"}`)

	var work api.Space
	w.want(201, &work, "POST", "/api/v1/spaces", tokOwner, `{"key":"WORK","name":"Work"}`)
	cases := []struct{ token, space, parent string }{
		{tokOwner, "SECS", "Nope"},
		{tokOwner, "SECS", work.Home},
		{tokOwner, "SECS", "0192a000-0000-7000-8000-000000000000"},
		{tokOther, "WORK", plans},
		{tokOther, "WORK", "Plans"},
	}
	for _, c := range cases {
		body := `{"title":"Orphan","body":"x","create":true,"parent":"` + c.parent + `"}`
		res, got := w.call("POST", "/api/v1/spaces/"+c.space+"/append", c.token, body)
		if e := errorOf(t, got); res.StatusCode != 400 || e.Code != api.CodeInvalid || e.Field != "parent" {
			t.Errorf("parent %q in %s as %s: %d %s", c.parent, c.space, c.token, res.StatusCode, got)
		}
		w.want(404, nil, "GET", "/api/v1/spaces/"+c.space+"/pages/Orphan", tokOwner, "")
	}
	for _, c := range []struct {
		token  string
		status int
	}{{tokOther, 404}, {tokMember, 403}, {tokReadOnly, 403}} {
		res, got := w.call("POST", "/api/v1/spaces/SECS/append", c.token, `{"title":"Theirs","body":"x","create":true,"parent":"Plans"}`)
		if res.StatusCode != c.status {
			t.Errorf("FR-158.3: an append under a parent as %s: %d %s", c.token, res.StatusCode, got)
		}
	}

	var info api.PageInfo
	w.want(201, &info, "POST", "/api/v1/spaces/SECS/pages", tokOwner, `{"title":"Child","parent":"plans"}`)
	if info.Parent != plans {
		t.Errorf("create page under a parent by title: %+v", info)
	}
}

// FR-158.3: PUT replaces a page's body with If-Match on its version: a
// stale one is 409, one the markup cannot say needs replace.
func TestAPIReplacePage(t *testing.T) {
	w := pageWorld(t)
	path := "/api/v1/pages/" + w.ids["plans"]
	var page api.Page
	w.get(path, tokOwner, 200, &page)
	var info api.PageInfo
	w.want(200, &info, "PUT", path, tokOwner, `{"body":"New *text*."}`, "If-Match", `"`+page.Version+`"`)
	w.get(path, tokOwner, 200, &page)
	if page.Body != "New _text_." || page.Version != info.Version {
		t.Errorf("after PUT: %+v", page)
	}
	res, body := w.call("PUT", path, tokOwner, `{"body":"Stale"}`, "If-Match", `"0"`)
	if e := errorOf(t, body); res.StatusCode != 409 || e.Code != api.CodeConflict || !slices.Equal(e.Fields, []string{"body"}) {
		t.Errorf("a stale If-Match: %d %s", res.StatusCode, body)
	}
	res, body = w.call("PUT", path, tokOwner, `{"body":"x"}`, "If-Match", `W/"1"`)
	if res.StatusCode != 400 {
		t.Errorf("a weak If-Match: %d %s", res.StatusCode, body)
	}
	// A mention of someone who is gone, which the markup cannot say.
	w.e.Do(t, wiki.SetDocument{By: w.by("owner"), Page: w.ids["plans"],
		Doc: json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"mention","attrs":{"personId":"a-00000000-0000-7000-8000-000000000000","label":"Ghost"}}]}]}`)})
	w.get(path, tokOwner, 200, &page)
	if page.BodyExact {
		t.Fatalf("a status reads back exactly: %+v", page)
	}
	res, body = w.call("PUT", path, tokOwner, `{"body":"Plain"}`)
	if e := errorOf(t, body); res.StatusCode != 422 || e.Field != "body" {
		t.Errorf("a PUT over what markup cannot say: %d %s", res.StatusCode, body)
	}
	w.want(200, nil, "PUT", path, tokOwner, `{"body":"Plain","replace":true}`)
}

// FR-158.7: PUT renames a page with title, the body optional then, as the
// page's Rename does: a title another page of the space has is refused,
// and If-Match still guards the document.
func TestAPIRenamePage(t *testing.T) {
	w := pageWorld(t)
	w.e.Do(t, wiki.CreatePage{By: w.by("owner"), ID: w.nid("other"), Space: w.ids["secs"], Parent: w.ids["secsHome"], Title: "Other"})
	path := "/api/v1/pages/" + w.ids["plans"]
	var page api.Page
	w.get(path, tokOwner, 200, &page)
	var info api.PageInfo
	w.want(200, &info, "PUT", path, tokOwner, `{"title":"Roadmap"}`, "If-Match", `"`+page.Version+`"`)
	var after api.Page
	w.get("/api/v1/spaces/SECS/pages/roadmap", tokOwner, 200, &after)
	if info.Title != "Roadmap" || after.ID != page.ID || after.Body != page.Body || after.Version != page.Version {
		t.Errorf("after a rename: %+v %+v", info, after)
	}
	w.want(404, nil, "GET", "/api/v1/spaces/SECS/pages/Plans", tokOwner, "")

	w.want(200, &info, "PUT", path, tokOwner, `{"title":"Plans","body":"Both *at once*."}`)
	w.get(path, tokOwner, 200, &after)
	if after.Title != "Plans" || after.Body != "Both _at once_." {
		t.Errorf("a rename with a body: %+v", after)
	}

	for _, c := range []struct {
		body, field string
		status      int
	}{
		{`{"title":"other"}`, "title", 422},
		{`{"title":"OTHER","body":"Lost"}`, "title", 422},
		{`{"title":"   "}`, "title", 422},
		{`{}`, "body", 400},
		{`{"replace":true}`, "body", 400},
	} {
		res, got := w.call("PUT", path, tokOwner, c.body)
		if e := errorOf(t, got); res.StatusCode != c.status || e.Field != c.field {
			t.Errorf("PUT %s: %d %s", c.body, res.StatusCode, got)
		}
	}
	w.get(path, tokOwner, 200, &page)
	if page.Title != "Plans" || page.Body != "Both _at once_." {
		t.Errorf("a refused PUT changed the page: %+v", page)
	}
	res, got := w.call("PUT", path, tokOwner, `{"title":"Stale"}`, "If-Match", `"0"`)
	if e := errorOf(t, got); res.StatusCode != 409 || e.Code != api.CodeConflict || !slices.Equal(e.Fields, []string{"title"}) {
		t.Errorf("a rename with a stale If-Match: %d %s", res.StatusCode, got)
	}
	for _, c := range []struct {
		token  string
		status int
	}{{tokMember, 403}, {tokReadOnly, 403}, {tokOther, 404}} {
		if res, got := w.call("PUT", path, c.token, `{"title":"Theirs"}`); res.StatusCode != c.status {
			t.Errorf("a rename as %s: %d %s", c.token, res.StatusCode, got)
		}
	}
}

// FR-158.8: DELETE moves a page to its space's trash as the page's Move
// to trash does, its children up to its place; reads then answer 404, the
// trash holds it, and a key answers the first result again.
func TestAPITrashPage(t *testing.T) {
	w := pageWorld(t)
	plans := w.ids["plans"]
	w.e.Do(t, wiki.CreatePage{By: w.by("owner"), ID: w.nid("child"), Space: w.ids["secs"], Parent: plans, Title: "Child"})
	path := "/api/v1/pages/" + plans
	for _, c := range []struct {
		token  string
		status int
	}{{tokMember, 403}, {tokReadOnly, 403}, {tokOther, 404}} {
		if res, got := w.call("DELETE", path, c.token, ""); res.StatusCode != c.status {
			t.Errorf("DELETE as %s: %d %s", c.token, res.StatusCode, got)
		}
	}
	var info, replay api.PageInfo
	w.want(200, &info, "DELETE", path, tokOwner, "", "Idempotency-Key", "trash-1")
	if info.ID != plans || info.Title != "Plans" || info.Space != "SECS" {
		t.Errorf("the trashed page: %+v", info)
	}
	r := w.want(200, &replay, "DELETE", path, tokOwner, "", "Idempotency-Key", "trash-1")
	if r.Header.Get("Idempotent-Replayed") != "true" || !reflect.DeepEqual(replay, info) {
		t.Errorf("FR-151.9: the replay %+v of %+v", replay, info)
	}
	w.want(404, nil, "GET", path, tokOwner, "")
	w.want(404, nil, "GET", "/api/v1/spaces/SECS/pages/Plans", tokOwner, "")
	w.want(404, nil, "DELETE", path, tokOwner, "")
	var child api.PageInfo
	w.get("/api/v1/pages/"+w.ids["child"], tokOwner, 200, &child)
	if child.Parent != w.ids["secsHome"] {
		t.Errorf("FR-94.1: the child after its parent's trash: %+v", child)
	}
	var list api.PageList
	w.get("/api/v1/spaces/SECS/pages", tokOwner, 200, &list)
	if slices.ContainsFunc(list.Pages, func(p api.PageSummary) bool { return p.ID == plans }) {
		t.Errorf("the list holds a trashed page: %+v", list.Pages)
	}
	trash, err := wiki.Trash(t.Context(), w.e.DB.R, w.ids["secs"])
	if err != nil || len(trash) != 1 || trash[0].ID != plans {
		t.Errorf("FR-94.2: the trash: %+v %v", trash, err)
	}
	res, got := w.call("DELETE", "/api/v1/pages/"+w.ids["secsHome"], tokOwner, "")
	if e := errorOf(t, got); res.StatusCode != 422 || e.Code != api.CodeRefused {
		t.Errorf("DELETE of the home page: %d %s", res.StatusCode, got)
	}
	// FR-94.3: the trashed page holds no title. An append makes a new page
	// of it, which reads by title and links by title find.
	var made api.Appended
	w.want(201, &made, "POST", "/api/v1/spaces/SECS/append", tokOwner, `{"title":"plans","body":"Again.","create":true}`)
	var again api.Page
	w.get("/api/v1/spaces/SECS/pages/Plans", tokOwner, 200, &again)
	if made.ID == plans || again.ID != made.ID || again.Body != "Again." {
		t.Errorf("the new page of a trashed title: %+v %+v", made, again)
	}
	w.want(200, nil, "POST", "/api/v1/pages/"+w.ids["secsHome"]+"/append", tokOwner, `{"body":"See [[page:SECS/Plans]]."}`)
	head, err := wiki.HeadOf(t.Context(), w.e.DB.R, w.ids["secsHome"])
	if raw, _ := json.Marshal(head.Doc); err != nil || !strings.Contains(string(raw), made.ID) {
		t.Errorf("a link by title to the new page: %s %v", raw, err)
	}
}

// FR-158.10: PUT moves a page with parent, a page of its space by id or
// title or "" for the top, as the page's Move does: its children move
// with it, a move under itself or another space's page is refused, and
// If-Match guards it as it does a rename.
func TestAPIMovePage(t *testing.T) {
	w := pageWorld(t)
	plans, home := w.ids["plans"], w.ids["secsHome"]
	w.e.Do(t, wiki.CreatePage{By: w.by("owner"), ID: w.nid("projects"), Space: w.ids["secs"], Parent: home, Title: "Projects"})
	w.e.Do(t, wiki.CreatePage{By: w.by("owner"), ID: w.nid("child"), Space: w.ids["secs"], Parent: plans, Title: "Child"})
	w.e.Do(t, wiki.CreateSpace{By: w.by("owner"), ID: w.nid("else"), Home: w.nid("elseHome"), Key: "ELSE", Name: "Elsewhere"})
	w.e.Do(t, wiki.CreatePage{By: w.by("owner"), ID: w.nid("far"), Space: w.ids["else"], Parent: w.ids["elseHome"], Title: "Far"})
	path := "/api/v1/pages/" + plans
	var page api.Page
	w.get(path, tokOwner, 200, &page)
	var info api.PageInfo
	w.want(200, &info, "PUT", path, tokOwner, `{"parent":"projects"}`, "If-Match", `"`+page.Version+`"`)
	var child api.PageInfo
	w.get("/api/v1/pages/"+w.ids["child"], tokOwner, 200, &child)
	if info.Parent != w.ids["projects"] || child.Parent != plans {
		t.Errorf("a move by title: %+v, its child %+v", info, child)
	}
	w.want(200, &info, "PUT", path, tokOwner, `{"parent":"`+home+`","title":"Plan"}`)
	if info.Parent != home || info.Title != "Plan" {
		t.Errorf("a move by id with a rename: %+v", info)
	}
	var top api.PageInfo
	w.want(200, &top, "PUT", path, tokOwner, `{"parent":""}`)
	if top.Parent != "" || top.Title != "Plan" {
		t.Errorf("a move to the top: %+v", top)
	}
	for _, c := range []struct {
		body, field string
		status      int
	}{
		{`{"parent":"Child"}`, "parent", 422},
		{`{"parent":"` + plans + `"}`, "parent", 422},
		{`{"parent":"Nowhere"}`, "parent", 400},
		{`{"parent":"Far"}`, "parent", 400},
		{`{"parent":"` + w.ids["far"] + `"}`, "parent", 400},
	} {
		res, got := w.call("PUT", path, tokOwner, c.body)
		if e := errorOf(t, got); res.StatusCode != c.status || e.Field != c.field {
			t.Errorf("PUT %s: %d %s", c.body, res.StatusCode, got)
		}
	}
	res, got := w.call("PUT", "/api/v1/pages/"+home, tokOwner, `{"parent":"Projects"}`)
	if e := errorOf(t, got); res.StatusCode != 422 || e.Field != "parent" {
		t.Errorf("a move of the home page: %d %s", res.StatusCode, got)
	}
	res, got = w.call("PUT", path, tokOwner, `{"parent":"Projects"}`, "If-Match", `"0"`)
	if e := errorOf(t, got); res.StatusCode != 409 || !slices.Equal(e.Fields, []string{"parent"}) {
		t.Errorf("a move with a stale If-Match: %d %s", res.StatusCode, got)
	}
	if res, got := w.call("PUT", path, tokMember, `{"parent":"Projects"}`); res.StatusCode != 403 {
		t.Errorf("a move by a viewer: %d %s", res.StatusCode, got)
	}
	var after api.Page
	w.get(path, tokOwner, 200, &after)
	if after.Parent != "" {
		t.Errorf("a refused move moved the page: %+v", after)
	}
}

// FR-158.11: a month page an append creates without a parent goes under
// the page of its name, "Plans" for "Plans 2027-02", when the space has
// one; other titles, and a month page without its name's page, under the
// home. A parent given still wins.
func TestAPIAppendMonthPage(t *testing.T) {
	w := pageWorld(t)
	plans, home := w.ids["plans"], w.ids["secsHome"]
	w.e.Do(t, wiki.CreatePage{By: w.by("owner"), ID: w.nid("ops"), Space: w.ids["secs"], Parent: home, Title: "Ops"})
	for _, c := range []struct{ title, parent, want string }{
		{"plans 2027-02", "", plans},
		{"Plans 2027-13", "", home},
		{"Plans 2027-1", "", home},
		{"Plans2027-03", "", home},
		{"Roadmap 2027-02", "", home},
		{"Plans 2027-04", "Ops", w.ids["ops"]},
	} {
		body := `{"title":"` + c.title + `","body":"x","create":true,"parent":"` + c.parent + `"}`
		var made api.Appended
		w.want(201, &made, "POST", "/api/v1/spaces/SECS/append", tokOwner, body)
		if made.Parent != c.want {
			t.Errorf("%q under %q: parent %s, want %s", c.title, c.parent, made.Parent, c.want)
		}
	}
}
