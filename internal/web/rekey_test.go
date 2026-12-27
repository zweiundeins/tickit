package web_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/web/webtest"
)

// FR-07.1, FR-07.4: a site admin changes a project's key in the
// settings: a malformed key is refused beside the field, a good one
// sends the page to the settings under the new key, and the open
// settings and board show it in the next frame. FR-07.2: the old key's
// addresses answer 302 to the key now; others get 403.
func TestChangeKey(t *testing.T) {
	e, pr := boardEnv(t, 2)
	guest := webtest.Client(t)
	webtest.Get(t, guest, e.URL+"/")
	webtest.Listen(t, guest, e.URL+"/stream?tab=g1&v=projects:", nil)
	if code, _ := webtest.Post(t, guest, e.URL+"/cmd/projects/key", `{"tab":"g1","op":"o1","project":"WEB","key":"SHOP"}`); code != http.StatusForbidden {
		t.Errorf("FR-07.1: a guest changes the key: %d", code)
	}
	e.Account(t, "ada@example.com", "correct horse battery", people.Admin)
	c := webtest.Client(t)
	e.Login(t, c, "ada@example.com", "correct horse battery")
	code, page := webtest.Get(t, c, e.URL+"/projects/WEB/settings")
	if code != http.StatusOK || !strings.Contains(page, `id="project-key" class="stack" data-key="WEB" data-issues="2"`) || !strings.Contains(page, `id="pk-change"`) {
		t.Fatalf("the settings: %d", code)
	}
	events := webtest.Listen(t, c, e.URL+"/stream?tab=tab1&v=settings:WEB,boardhead:WEB", nil)
	webtest.Next(t, events, `id="project-key"`)
	code, _ = webtest.Post(t, c, e.URL+"/cmd/projects/key", `{"tab":"tab1","op":"op1","project":"WEB","key":"W3B"}`)
	if code != http.StatusNoContent {
		t.Errorf("a malformed key: %d", code)
	}
	webtest.Next(t, events, `"op1":{"ok":false,"msg":"A key has 2 to 6 letters A to Z.","field":"key"}`)
	code, body := webtest.Post(t, c, e.URL+"/cmd/projects/key", `{"tab":"tab1","op":"op2","project":"WEB","key":"shop"}`)
	if code != http.StatusOK || !strings.Contains(body, `"_goto":"/projects/SHOP/settings"`) {
		t.Fatalf("FR-07.4: change: %d %s", code, body)
	}
	f := webtest.Next(t, events, `data-key="SHOP"`)
	if !strings.Contains(f, "The old key WEB still leads") {
		t.Errorf("FR-07.1: the old key is not named:\n%s", f)
	}
	for path, want := range map[string]string{
		"/projects/WEB":                    "/projects/SHOP",
		"/projects/web/board?type=bug":     "/projects/SHOP/board?type=bug",
		"/projects/WEB/settings":           "/projects/SHOP/settings",
		"/projects/WEB/backlog":            "/projects/SHOP/backlog",
		"/" + pr.Keys[1]:                   "/SHOP-2",
		"/" + strings.ToLower(pr.Keys[0]):  "/SHOP-1",
		"/" + pr.Keys[0] + "?comments=100": "/SHOP-1?comments=100",
		"/projects/SHOP/activity?from=0":   "",
		"/SHOP-1":                          "",
	} {
		code, _ := webtest.Get(t, c, e.URL+path)
		res, err := c.Get(e.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		switch {
		case want == "" && code != http.StatusOK:
			t.Errorf("%s: %d", path, code)
		case want != "" && (res.StatusCode != http.StatusFound || res.Header.Get("Location") != want):
			t.Errorf("FR-07.2: %s: %d to %q, want %s", path, res.StatusCode, res.Header.Get("Location"), want)
		}
	}
	if _, page := webtest.Get(t, c, e.URL+"/projects/SHOP/activity"); !strings.Contains(page, "changed the key of") || !strings.Contains(page, "<strong>WEB</strong> to <strong>SHOP</strong>") {
		t.Errorf("FR-07.3: the project's activity:\n%s", page)
	}
	if _, page := webtest.Get(t, c, e.URL+"/issues?project=WEB"); !strings.Contains(page, "SHOP-1") {
		t.Errorf("FR-07.2: a list filtered by the old key")
	} else if !strings.Contains(page, `value="SHOP" checked`) {
		t.Errorf("FR-07.2: the old key's list does not select the project")
	}
	if _, page := webtest.Get(t, c, e.URL+"/search?q=board&project=WEB"); !strings.Contains(page, "SHOP-1") {
		t.Errorf("FR-07.2: a search in the old key finds no issue")
	}
	// An action that names the project by its old key still finds it.
	code, body = webtest.Post(t, c, e.URL+"/cmd/projects/key", `{"tab":"tab1","op":"op3","project":"WEB","key":"WEB"}`)
	if code != http.StatusOK || !strings.Contains(body, `"_goto":"/projects/WEB/settings"`) {
		t.Errorf("FR-07.1: taken back by its old key: %d %s", code, body)
	}
}

// FR-07.2: chips of an old key in a page, a description and a comment
// render the issue under its key now, in the next frame.
func TestChipsOfOldKeys(t *testing.T) {
	w := newEmbedWorld(t)
	e := w.e
	chip := `{"type":"paragraph","content":[{"type":"issue_chip","attrs":{"key":"WEB-1"}}]}`
	w.commit(t, "c1", `[{"stepType":"replace","from":0,"to":0,"slice":{"content":[`+chip+`]}}]`)
	e.Do(t, tracker.SetDescription{By: wikiBy(w.ada, "d1"), Issue: w.bug, Description: json.RawMessage(`{"type":"doc","content":[` + chip + `]}`)})
	note := `{"type":"paragraph","content":[{"type":"text","text":"See "},{"type":"issue_chip","attrs":{"key":"WEB-1"}}]}`
	e.Do(t, tracker.AddComment{By: wikiBy(w.ada, "c1"), Issue: w.bug, Body: json.RawMessage(`{"type":"doc","content":[` + note + `]}`)})
	s := webtest.Listen(t, w.guest, e.URL+"/stream?tab=k1&v=pagedoc:"+w.page+",page:"+w.page+",issue-desc:"+w.bug+",issue:"+w.bug, nil)
	for _, region := range []string{`id="page-body"`, `id="issue-desc-body"`} {
		webtest.Next(t, s, region)
	}
	e.Do(t, tracker.ChangeProjectKey{By: wikiBy(w.ada, "k1"), Project: w.web, Key: "SHOP"})
	const now = `href="/SHOP-1"><svg class="tk-type" data-type="bug"`
	for _, region := range []string{`id="page-body"`, `id="issue-desc-body"`, `id="issue-main"`} {
		f := webtest.Next(t, s, region)
		if !strings.Contains(f, `data-key="WEB-1" `+now) || !strings.Contains(f, `<span class="issue-chip__key">SHOP-1</span>`) {
			t.Errorf("%s: the chip is not under the key now:\n%s", region, f)
		}
	}
	// TICK-16: the editor's chips carry the key now, as the page's editor
	// loads them and as its stream sends them.
	if _, html := webtest.Get(t, w.guest, e.URL+"/spaces/ENG/pages/"+w.page+"/edit"); !strings.Contains(html, `&#34;key&#34;:&#34;SHOP-1&#34;`) {
		t.Error("FR-07.2: the editor's chips lack the key now")
	}
	for _, view := range []string{"editchips:" + w.page, "desc-chips:" + w.bug} {
		f := webtest.Next(t, webtest.Listen(t, w.guest, e.URL+"/stream?tab=k2&v="+view, nil), "_edchips")
		if !strings.Contains(f, `\"key\":\"SHOP-1\"`) {
			t.Errorf("FR-07.2: %s lacks the key now:\n%s", view, f)
		}
	}
}
