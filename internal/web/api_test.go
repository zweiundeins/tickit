package web_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/api"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tabs"
	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/web/webtest"
	"github.com/zweiundeins/tickit/internal/wiki"
)

// apiEnv is a server with -api, an account ada logged in on a page, and
// her project WEB with WEB-1 and WEB-2.
type apiEnv struct {
	t       *testing.T
	e       *webtest.Env
	ada, bo people.Person // bo is a member of WEB
	c       *http.Client  // ada's browser
	project string
	n       int
}

func startAPI(t *testing.T) *apiEnv { t.Helper(); return startAPIWith(t, webtest.Options{}) }

// startAPIWith is startAPI with o, whose API and Private it sets.
func startAPIWith(t *testing.T, o webtest.Options) *apiEnv {
	t.Helper()
	o.API, o.Private = true, true // the API runs without the demo alone (FR-151.1)
	e := webtest.StartWith(t, o)
	id := e.Account(t, "ada@example.com", "a long password 1", people.NoRole)
	c := webtest.Client(t)
	e.Login(t, c, "ada@example.com", "a long password 1")
	ada, err := people.Get(context.Background(), e.DB.R, id)
	if err != nil {
		t.Fatal(err)
	}
	boID := e.Account(t, "bo@example.com", "a long password 2", people.NoRole)
	bo, err := people.Get(context.Background(), e.DB.R, boID)
	if err != nil {
		t.Fatal(err)
	}
	project := tracker.NewID()
	a := &apiEnv{t: t, e: e, ada: ada, bo: bo, c: c, project: project}
	e.Do(t, tracker.CreateProject{By: a.by(), ID: project, Key: "WEB", Name: "Website", Lead: id})
	e.Do(t, writer.Func(func(tx *writer.Tx) error {
		return access.SetMember(tx, access.ProjectScope(project), boID, access.Member, id, time.Now())
	}))
	e.Do(t, tracker.CreateIssue{By: a.by(), Project: project, Type: tracker.Epic, Summary: "The first"})
	e.Do(t, tracker.CreateIssue{By: a.by(), Project: project, Type: tracker.Story, Summary: "The second", Description: tracker.PlainDoc("Some text")})
	return a
}

// boClient is bo's browser, logged in.
func (a *apiEnv) boClient() *http.Client {
	c := webtest.Client(a.t)
	a.e.Login(a.t, c, "bo@example.com", "a long password 2")
	return c
}

func (a *apiEnv) by() tabs.By {
	a.n++
	return tabs.By{Actor: a.ada, Op: fmt.Sprintf("seed%d", a.n), At: time.Now()}
}

func (a *apiEnv) boBy() tabs.By {
	a.n++
	return tabs.By{Actor: a.bo, Op: fmt.Sprintf("bo%d", a.n), At: time.Now()}
}

func (a *apiEnv) issueID(key string) string {
	a.t.Helper()
	var id string
	if err := a.e.DB.R.QueryRow(`SELECT id FROM issues WHERE key = ?`, key).Scan(&id); err != nil {
		a.t.Fatal(err)
	}
	return id
}

// token creates a token of ada's through /account's create action (FR-153.3).
func (a *apiEnv) token(name string, write bool) string {
	a.t.Helper()
	return a.tokenOf(a.c, name, write)
}

// tokenOf creates a token of the account c is logged in as.
func (a *apiEnv) tokenOf(c *http.Client, name string, write bool) string {
	a.t.Helper()
	a.n++
	body := fmt.Sprintf(`{"tab":"tab1","op":"tok%d","name":%q,"write":%t,"expiry":"90"}`, a.n, name, write)
	_, answer := webtest.Post(a.t, c, a.e.URL+"/cmd/tokens/create", body)
	m := tokenRe.FindStringSubmatch(answer)
	if m == nil {
		a.t.Fatalf("create a token: %s", answer)
	}
	webtest.Secret(m[1])
	return m[1]
}

// call sends a request with a bearer token and no cookie.
func (a *apiEnv) call(method, path, token, body string, header ...string) (*http.Response, string) {
	a.t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, a.e.URL+path, r)
	if err != nil {
		a.t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

// want calls and fails unless the status is status; v gets the body.
func (a *apiEnv) want(status int, v any, method, path, token, body string, header ...string) *http.Response {
	a.t.Helper()
	res, got := a.call(method, path, token, body, header...)
	if res.StatusCode != status {
		a.t.Fatalf("%s %s: %d, want %d: %s", method, path, res.StatusCode, status, got)
	}
	if v != nil {
		if err := json.Unmarshal([]byte(got), v); err != nil {
			a.t.Fatalf("%s %s: %v in %s", method, path, err, got)
		}
	}
	return res
}

func apiErrorOf(t *testing.T, body string) (api.Error, *api.Issue) {
	t.Helper()
	var e struct {
		Error api.Error  `json:"error"`
		Issue *api.Issue `json:"issue"`
	}
	if err := json.Unmarshal([]byte(body), &e); err != nil {
		t.Fatalf("%v in %s", err, body)
	}
	return e.Error, e.Issue
}

// FR-151, FR-153: a token made on /account reads and writes /api/v1 as
// its account: fields in the API's formats, If-Match on fields and the
// description, a conflict with the issue as it is, transitions, comments,
// links, idempotent replays and mismatches; a read-only token may not
// write, a revoked one answers 401, and an address that sent bad tokens
// waits with 429.
func TestAPIWithAccountToken(t *testing.T) {
	a := startAPI(t)
	tok := a.token("script", true)
	ro := a.token("reader", false)

	var projects struct{ Projects []api.Project }
	a.want(200, &projects, "GET", "/api/v1/projects", tok, "")
	if len(projects.Projects) != 1 || projects.Projects[0].Key != "WEB" || projects.Projects[0].OpenIssues != 2 {
		t.Errorf("projects: %+v", projects)
	}

	var is api.Issue
	res := a.want(201, &is, "POST", "/api/v1/issues", tok, `{"project":"WEB","type":"Task","summary":"From the API","description":"Some **text**","labels":["api"]}`)
	if is.Key != "WEB-3" || is.Reporter == nil || is.Reporter.ID != a.ada.ID || is.Description != "Some **text**" || !is.DescriptionExact ||
		res.Header.Get("ETag") != `"`+is.Version+`"` || !slices.Equal(is.Labels, []string{"api"}) {
		t.Fatalf("FR-151.5: created %+v, ETag %s", is, res.Header.Get("ETag"))
	}
	etag := a.want(200, nil, "GET", "/api/v1/issues/WEB-3", tok, "").Header.Get("ETag")
	if etag != `"`+is.Version+`"` || !strings.HasSuffix(is.Version, ".0") && !strings.HasSuffix(is.Version, ".1") {
		t.Errorf("FR-151.7: ETag %s, version %s", etag, is.Version)
	}

	// FR-151.6, FR-151.13: the fields in the formats the reads give.
	res = a.want(200, &is, "PATCH", "/api/v1/issues/WEB-3", tok,
		`{"summary":"Renamed","estimate":1.5,"due":"2027-01-15","assignee":"`+a.ada.ID+`","parent":"WEB-1","priority":"high"}`, "If-Match", etag)
	if is.Summary != "Renamed" || is.Estimate == nil || *is.Estimate != 1.5 || is.Due != "2027-01-15" || is.Assignee == nil || is.Assignee.ID != a.ada.ID ||
		is.Parent != "WEB-1" || is.Priority != "high" {
		t.Errorf("FR-151.6: patched %+v", is)
	}
	newTag := res.Header.Get("ETag")
	if newTag == etag || newTag != `"`+is.Version+`"` {
		t.Errorf("FR-151.7: ETag %s after %s", newTag, etag)
	}
	var cleared api.Issue
	a.want(200, &cleared, "PATCH", "/api/v1/issues/WEB-3", tok, `{"parent":null,"estimate":null,"due":null}`, "If-Match", newTag)
	if cleared.Parent != "" || cleared.Estimate != nil || cleared.Due != "" {
		t.Errorf("FR-151.6: null clears: %+v", cleared)
	}

	// FR-151.7, FR-151.8: a field someone else changed since the ETag
	// answers 409 with the issue as it is now; so does a stale description.
	a.e.Do(t, tracker.UpdateIssue{By: a.boBy(), Issue: a.issueID("WEB-3"), Seen: tracker.AnyVersion, Edits: []tracker.FieldEdit{{Field: tracker.FieldSummary, Text: "Bo's words"}}})
	_, body := a.call("PATCH", "/api/v1/issues/WEB-3", tok, `{"summary":"Stale"}`, "If-Match", etag)
	e, now := apiErrorOf(t, body)
	if e.Code != api.CodeConflict || !slices.Equal(e.Fields, []string{"summary"}) || now == nil || now.Summary != "Bo's words" {
		t.Errorf("FR-151.8: a stale summary: %s", body)
	}
	cur := a.want(200, &is, "GET", "/api/v1/issues/WEB-3", tok, "").Header.Get("ETag")
	descBefore := is.Version[strings.Index(is.Version, ".")+1:]
	res = a.want(200, &is, "PATCH", "/api/v1/issues/WEB-3", tok, `{"description":"New text"}`, "If-Match", cur)
	if is.Description != "New text" || is.Version[strings.Index(is.Version, ".")+1:] == descBefore {
		t.Errorf("FR-151.7: the description %q, version %s after %s", is.Description, is.Version, cur)
	}
	res2, body := a.call("PATCH", "/api/v1/issues/WEB-3", tok, `{"description":"Other text"}`, "If-Match", cur)
	if e, _ := apiErrorOf(t, body); res2.StatusCode != 409 || !slices.Contains(e.Fields, "description") {
		t.Errorf("FR-151.7: a stale description: %d %s", res2.StatusCode, body)
	}
	cur = res.Header.Get("ETag")

	a.want(200, &is, "POST", "/api/v1/issues/WEB-3/transitions", tok, `{"status":"In Progress"}`, "If-Match", cur)
	if is.Status.Name != "In Progress" {
		t.Errorf("FR-16: status %+v", is.Status)
	}
	var cm api.Comment
	a.want(201, &cm, "POST", "/api/v1/issues/WEB-3/comments", tok, `{"body":"Looks good"}`)
	if cm.Author.ID != a.ada.ID || cm.Body != "Looks good" {
		t.Errorf("FR-65: comment %+v", cm)
	}
	a.want(201, &is, "POST", "/api/v1/issues/WEB-3/links", tok, `{"kind":"blocks","issue":"WEB-1"}`)
	if !slices.Contains(is.Links, api.IssueLink{Kind: "blocks", Issue: "WEB-1"}) {
		t.Errorf("FR-22: links %+v", is.Links)
	}
	var other api.Issue
	a.want(200, &other, "GET", "/api/v1/issues/WEB-1", tok, "")
	if !slices.Contains(other.Links, api.IssueLink{Kind: "is blocked by", Issue: "WEB-3"}) {
		t.Errorf("FR-22: the other side's links %+v", other.Links)
	}

	// FR-151.10: history names the token's person.
	var hist api.HistoryPage
	a.want(200, &hist, "GET", "/api/v1/issues/WEB-3/history", tok, "")
	if len(hist.History) == 0 || slices.ContainsFunc(hist.History, func(h api.HistoryEntry) bool { return h.Person.ID != a.ada.ID && h.Person.ID != a.bo.ID }) ||
		hist.History[0].Person.ID != a.ada.ID {
		t.Errorf("FR-151.10: history %+v", hist.History)
	}

	// FR-151.9: the same key and body replays; another body is a mismatch.
	var first, again api.Issue
	a.want(201, &first, "POST", "/api/v1/issues", tok, `{"project":"WEB","type":"Bug","summary":"Once"}`, "Idempotency-Key", "create-once")
	res = a.want(201, &again, "POST", "/api/v1/issues", tok, `{ "summary": "Once", "type": "Bug", "project": "WEB" }`, "Idempotency-Key", "create-once")
	if res.Header.Get("Idempotent-Replayed") != "true" || !reflect.DeepEqual(first, again) {
		t.Errorf("FR-151.9: the replay %+v", again)
	}
	var n int
	a.e.DB.R.QueryRow(`SELECT count(*) FROM issues WHERE summary = 'Once'`).Scan(&n)
	if n != 1 {
		t.Errorf("FR-151.9: %d issues after a replay", n)
	}
	_, body = a.call("POST", "/api/v1/issues", tok, `{"project":"WEB","type":"Bug","summary":"Twice"}`, "Idempotency-Key", "create-once")
	if e, _ := apiErrorOf(t, body); e.Code != api.CodeIdempotencyMismatch {
		t.Errorf("FR-151.9: a mismatch: %s", body)
	}

	// FR-151.3: a read-only token reads and may not write.
	a.want(200, nil, "GET", "/api/v1/issues/WEB-3", ro, "")
	_, body = a.call("POST", "/api/v1/issues/WEB-3/comments", ro, `{"body":"No"}`)
	if e, _ := apiErrorOf(t, body); e.Code != api.CodeForbidden {
		t.Errorf("FR-151.3: a read-only write: %s", body)
	}

	// FR-151.5: a project, created as the token's account, its lead and
	// Admin (FR-02.3); a read-only token creates none.
	var pr api.Project
	a.want(201, &pr, "POST", "/api/v1/projects", tok, `{"key":"api","name":"From the API"}`)
	if pr.Key != "API" || pr.Lead == nil || pr.Lead.ID != a.ada.ID {
		t.Errorf("FR-151.5: created %+v", pr)
	}
	var role string
	a.e.DB.R.QueryRow(`SELECT m.role FROM memberships m JOIN projects p ON p.id = m.scope_id WHERE p.key = 'API' AND m.person_id = ?`, a.ada.ID).Scan(&role)
	if role != "admin" {
		t.Errorf("FR-02.3: ada's role in API is %q", role)
	}
	_, body = a.call("POST", "/api/v1/projects", ro, `{"key":"ROP","name":"Read only"}`)
	if e, _ := apiErrorOf(t, body); e.Code != api.CodeForbidden {
		t.Errorf("FR-151.3: a read-only create: %s", body)
	}

	// FR-153.4: revoked on /account, its next call answers 401.
	var id int64
	a.e.DB.R.QueryRow(`SELECT id FROM api_tokens WHERE name = 'reader'`).Scan(&id)
	if code, _ := webtest.Post(t, a.c, a.e.URL+"/cmd/tokens/revoke", fmt.Sprintf(`{"tab":"tab1","op":"rv1","token":%d}`, id)); code != http.StatusNoContent {
		t.Fatalf("revoke: %d", code)
	}
	res, body = a.call("GET", "/api/v1/projects", ro, "")
	if res.StatusCode != 401 || res.Header.Get("WWW-Authenticate") != "Bearer" {
		t.Errorf("FR-153.4: a revoked token: %d %s", res.StatusCode, body)
	}

	// FR-153.6: a password change keeps the tokens.
	var hashBefore, hashAfter string
	a.e.DB.R.QueryRow(`SELECT password_hash FROM accounts WHERE person_id = ?`, a.ada.ID).Scan(&hashBefore)
	if code, _ := webtest.Post(t, a.c, a.e.URL+"/cmd/account/password",
		`{"tab":"tab1","op":"pw1","current":"a long password 1","password":"another long password","again":"another long password"}`); code != http.StatusNoContent {
		t.Fatalf("the password change: %d", code)
	}
	a.e.DB.R.QueryRow(`SELECT password_hash FROM accounts WHERE person_id = ?`, a.ada.ID).Scan(&hashAfter)
	if hashAfter == hashBefore {
		t.Fatal("the password did not change")
	}
	a.want(200, nil, "GET", "/api/v1/projects", tok, "")

	// FR-153.8: an address that keeps sending bad tokens waits, on /api/
	// and /mcp alike; a good token from it still passes.
	bad := "tk_" + strings.Repeat("x", 43)
	blocked := false
	for i := 0; i < 10 && !blocked; i++ {
		res, _ = a.call("GET", "/api/v1/projects", bad, "")
		blocked = res.StatusCode == http.StatusTooManyRequests
	}
	if !blocked {
		t.Fatal("FR-153.8: bad tokens are never limited")
	}
	for _, path := range []string{"/api/v1/projects", "/mcp"} {
		method := "GET"
		if path == "/mcp" {
			method = "POST"
		}
		res, body = a.call(method, path, bad, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
		if e, _ := apiErrorOf(t, body); res.StatusCode != 429 || res.Header.Get("Retry-After") != "900" || e.Code != api.CodeRateLimited {
			t.Errorf("FR-153.8: %s with a bad token from a blocked address: %d Retry-After %q %s", path, res.StatusCode, res.Header.Get("Retry-After"), body)
		}
		res, body = a.call(method, path, tok, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, "Accept", "application/json, text/event-stream", "Content-Type", "application/json")
		if res.StatusCode != 200 {
			t.Errorf("FR-153.8: %s with a good token from a blocked address: %d %s", path, res.StatusCode, body)
		}
	}
}

// DM-12.5, FR-151.3: without the demo a moderator's token has no site
// role: a closed project they are no member of answers 404, is absent
// from their projects, and they are not among its people.
func TestAPIModeratorWithoutDemo(t *testing.T) {
	a := startAPI(t)
	a.e.Account(t, "mod@example.com", "a long password 3", people.Moderator)
	c := webtest.Client(t)
	a.e.Login(t, c, "mod@example.com", "a long password 3")
	mod := a.tokenOf(c, "mod", true)
	var projects struct{ Projects []api.Project }
	a.want(200, &projects, "GET", "/api/v1/projects", mod, "")
	if len(projects.Projects) != 0 {
		t.Errorf("a moderator's projects: %+v", projects.Projects)
	}
	a.want(404, nil, "GET", "/api/v1/issues/WEB-1", mod, "")
	a.want(404, nil, "PATCH", "/api/v1/issues/WEB-1", mod, `{"summary":"Moderated"}`)
	var ps struct{ People []api.Person }
	a.want(200, &ps, "GET", "/api/v1/projects/WEB/people", a.token("ada", false), "")
	for _, p := range ps.People {
		if p.Name == "mod" || p.ID != a.ada.ID && p.ID != a.bo.ID {
			t.Errorf("WEB's people hold %+v", p)
		}
	}
	if len(ps.People) != 2 {
		t.Errorf("WEB's people: %+v", ps.People)
	}
}

// FR-151.5, NFR-01: a page link in an API write names only a page the
// token's person may read; another stays text, by title or by id.
func TestAPIPageLinksReadable(t *testing.T) {
	a := startAPI(t)
	space, home, page := tracker.NewID(), tracker.NewID(), tracker.NewID()
	a.e.Do(t, wiki.CreateSpace{By: a.by(), ID: space, Home: home, Key: "SECS", Name: "Secret space"})
	a.e.Do(t, wiki.CreatePage{By: a.by(), ID: page, Space: space, Parent: home, Title: "Plans"})
	boTok, adaTok := a.tokenOf(a.boClient(), "bo", true), a.token("ada", true)
	linked := func() bool {
		var is api.Issue
		a.want(200, &is, "GET", "/api/v1/issues/WEB-2", adaTok, "")
		return strings.Contains(is.Description, "[[page:SECS/Plans]]") && !strings.Contains(is.DescriptionMarkdown, "[[")
	}
	for _, ref := range []string{"SECS/Plans", page} {
		a.want(200, nil, "PATCH", "/api/v1/issues/WEB-2", boTok, `{"description":"See [[page:`+ref+`]]"}`)
		if linked() {
			t.Errorf("bo linked a page of a space he may not read as %s", ref)
		}
		var cm api.Comment
		a.want(201, &cm, "POST", "/api/v1/issues/WEB-2/comments", boTok, `{"body":"See [[page:`+ref+`]]"}`)
		if strings.Contains(cm.Markdown, "Plans](") || strings.Contains(cm.Markdown, "/wiki/") {
			t.Errorf("bo's comment with %s links the page: %+v", ref, cm)
		}
	}
	a.want(200, nil, "PATCH", "/api/v1/issues/WEB-2", adaTok, `{"description":"See [[page:SECS/Plans]]"}`)
	if !linked() {
		var is api.Issue
		a.want(200, &is, "GET", "/api/v1/issues/WEB-2", adaTok, "")
		t.Errorf("ada, who reads the space, did not link its page: %q %q", is.Description, is.DescriptionMarkdown)
	}
}

// mcpSession connects the MCP Go SDK's client to /mcp with a token.
func mcpSession(t *testing.T, endpoint, token string) *sdk.ClientSession {
	t.Helper()
	c := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "v0"}, nil)
	s, err := c.Connect(context.Background(), &sdk.StreamableClientTransport{
		Endpoint:             endpoint,
		HTTPClient:           &http.Client{Transport: bearerTransport{token, http.DefaultTransport}},
		DisableStandaloneSSE: true,
		MaxRetries:           -1,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

type bearerTransport struct {
	token string
	next  http.RoundTripper
}

func (b bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return b.next.RoundTrip(r)
}

// sameJSONText fails unless two JSON texts hold the same value.
func sameJSONText(t *testing.T, what, got, want string) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal([]byte(got), &g); err != nil {
		t.Fatalf("%s: %v in %s", what, err, got)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatalf("%s: %v in %s", what, err, want)
	}
	if !reflect.DeepEqual(g, w) {
		t.Errorf("%s:\nMCP  %s\nJSON %s", what, got, want)
	}
}

// markupOnly is a JSON route's answer as its MCP tool gives it: without
// the Markdown copies of descriptions and comments (FR-154.3).
func markupOnly(t *testing.T, body string) string {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		t.Fatalf("%v in %s", err, body)
	}
	var drop func(any)
	drop = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			delete(x, "description_markdown")
			delete(x, "body_markdown")
			for _, c := range x {
				drop(c)
			}
		case []any:
			for _, c := range x {
				drop(c)
			}
		}
	}
	drop(v)
	b, _ := json.Marshal(v)
	return string(b)
}

// shortOf is a write tool's answer of the issue its route answers
// (FR-154.4): key, summary, status, version and the page's URL.
func shortOf(t *testing.T, site, body string) string {
	t.Helper()
	var is api.Issue
	if err := json.Unmarshal([]byte(body), &is); err != nil {
		t.Fatalf("%v in %s", err, body)
	}
	b, _ := json.Marshal(map[string]string{"key": is.Key, "summary": is.Summary, "status": is.Status.Name, "version": is.Version, "url": site + "/" + is.Key})
	return string(b)
}

// FR-154.7, FR-154.3, FR-154.5: every MCP tool, called through the SDK's
// client with a real token, answers what its JSON route answers: a read
// the same body in markup only, a write the short result of the issue
// the route then reads, an error the route's error, and an idempotency
// key one answer for both.
func TestMCPToolsMatchRoutes(t *testing.T) {
	a := startAPI(t)
	tok := a.token("agent", true)
	since := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	s := mcpSession(t, a.e.URL+"/mcp", tok)
	a.e.Do(t, tracker.CreateSprint{By: a.by(), Project: a.project, Name: "Sprint 1", Goal: "Ship"})
	a.e.Do(t, tracker.DefineComponent{By: a.by(), Project: a.project, Name: "Search"})
	a.e.Do(t, tracker.SetDue{By: a.by(), Issue: a.issueID("WEB-2"), Due: "2027-01-20", Seen: tracker.AnyVersion})
	repo := "/develop/web"
	a.e.Do(t, tracker.EditProject{By: a.by(), Project: a.project, Repo: &repo})
	// FR-159.5: a category of a site admin's, WEB in it.
	rootID := a.e.Account(t, "root@example.com", "a long password 3", people.Admin)
	root, err := people.Get(context.Background(), a.e.DB.R, rootID)
	if err != nil {
		t.Fatal(err)
	}
	a.e.Do(t, tracker.CreateProjectCategory{By: tabs.By{Actor: root, Op: "cat1", At: time.Now()}, Name: "acme", Description: "The agency"})
	cat := "acme"
	a.e.Do(t, writer.Func(func(tx *writer.Tx) error {
		c, err := tracker.ProjectCategoryByRef(tx.Context(), tx, cat)
		if err != nil {
			return err
		}
		return tracker.EditProject{By: a.by(), Project: a.project, Category: &c.ID}.Apply(tx)
	}))
	called := map[string]bool{}
	tool := func(name string, args map[string]any) (*sdk.CallToolResult, string) {
		t.Helper()
		called[name] = true
		res, err := s.CallTool(context.Background(), &sdk.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		b, _ := json.Marshal(res.StructuredContent)
		return res, string(b)
	}
	route := func(status int, method, path, body string, header ...string) string {
		t.Helper()
		res, got := a.call(method, path, tok, body, header...)
		if res.StatusCode != status {
			t.Fatalf("%s %s: %d, want %d: %s", method, path, res.StatusCode, status, got)
		}
		return got
	}
	ok := func(name string, res *sdk.CallToolResult) {
		t.Helper()
		if res.IsError {
			var text []string
			for _, c := range res.Content {
				if tc, ok := c.(*sdk.TextContent); ok {
					text = append(text, tc.Text)
				}
			}
			t.Fatalf("%s: an error: %s", name, strings.Join(text, " "))
		}
	}

	// The reads.
	reads := []struct {
		name string
		args map[string]any
		path string
	}{
		{"whoami", map[string]any{}, "/api/v1/me"},
		{"list_projects", map[string]any{}, "/api/v1/projects"},
		{"list_people", map[string]any{"project": "WEB"}, "/api/v1/projects/WEB/people"},
		{"list_sprints", map[string]any{"project": "web"}, "/api/v1/projects/web/sprints"},
		{"list_components", map[string]any{"project": "WEB"}, "/api/v1/projects/WEB/components"},
		{"search_issues", map[string]any{"project": []string{"WEB"}, "limit": 1}, "/api/v1/issues?project=WEB&limit=1"},
		{"search_issues", map[string]any{"status": []string{"To Do"}, "assignee": []string{"unassigned"}}, "/api/v1/issues?status=To+Do&assignee=unassigned"},
		{"search_issues", map[string]any{"priority": []string{"Medium"}, "type": []string{"STORY", "bug"}}, "/api/v1/issues?priority=Medium&type=STORY&type=bug"},
		// FR-157.5: south's question, open issues due by a day in every project.
		{"search_issues", map[string]any{"due_to": "2027-01-31", "category": []string{"todo", "inprogress"}, "sort": "due", "dir": "asc"},
			"/api/v1/issues?due_to=2027-01-31&category=todo&category=inprogress&sort=due&dir=asc"},
		{"list_projects", map[string]any{"repo": "/develop/web"}, "/api/v1/projects?repo=/develop/web"},
		{"get_issue", map[string]any{"key": "WEB-2"}, "/api/v1/issues/WEB-2"},
		{"get_issue", map[string]any{"key": "WEB-2", "comments": 0, "history": 5}, "/api/v1/issues/WEB-2?comments=0&history=5"},
		{"recent_activity", map[string]any{"since": since, "project": "WEB"}, "/api/v1/activity?project=WEB&since=" + url.QueryEscape(since)},
	}
	for _, r := range reads {
		res, got := tool(r.name, r.args)
		ok(r.name, res)
		want := route(200, "GET", r.path, "")
		if strings.Contains(got, "_markdown") || len(got) < 20 {
			t.Errorf("%s: %s", r.name, got)
		}
		sameJSONText(t, r.name, got, markupOnly(t, want))
	}
	res, got := tool("get_issue", map[string]any{"key": "WEB-99"})
	if !res.IsError {
		t.Error("FR-154.5: a missing issue is no error result")
	}
	sameJSONText(t, "get_issue of a missing issue", got, route(404, "GET", "/api/v1/issues/WEB-99", ""))
	// FR-151.4: a filter value the list does not have is an error, not dropped.
	res, got = tool("search_issues", map[string]any{"status": []string{"Nowhere"}})
	if !res.IsError {
		t.Errorf("search_issues with an unknown status: %s", got)
	}
	sameJSONText(t, "search_issues with an unknown status", got, route(400, "GET", "/api/v1/issues?status=Nowhere", ""))

	// create_issue: the short result of the issue the route reads, and its
	// key answers the route the kept result.
	createArgs := map[string]any{"project": "WEB", "type": "Task", "priority": "High", "summary": "By an agent", "description": "Steps *here*",
		"labels": []string{"mcp"}, "assignee": "me", "due": "2027-01-15", "estimate": 1.5, "idempotency_key": "mcp-create"}
	res, created := tool("create_issue", createArgs)
	ok("create_issue", res)
	var short struct{ Key, URL string }
	json.Unmarshal([]byte(created), &short)
	read := route(200, "GET", "/api/v1/issues/"+short.Key, "")
	sameJSONText(t, "create_issue and GET", created, shortOf(t, a.e.URL, read))
	var is api.Issue
	json.Unmarshal([]byte(read), &is)
	if is.Priority != "high" || is.Type != "task" || is.Due != "2027-01-15" || is.Estimate == nil || *is.Estimate != 1.5 || is.Assignee == nil || is.Assignee.ID != a.ada.ID {
		t.Errorf("FR-151.5: the created issue %s", read)
	}
	res2, replay := a.call("POST", "/api/v1/issues", tok, `{"project":"WEB","type":"Task","priority":"High","summary":"By an agent","description":"Steps *here*","labels":["mcp"],"assignee":"me","due":"2027-01-15","estimate":1.5}`,
		"Idempotency-Key", "mcp-create")
	if res2.StatusCode != 201 || res2.Header.Get("Idempotent-Replayed") != "true" {
		t.Errorf("FR-154.4: the route with the tool's key: %d %s", res2.StatusCode, res2.Header.Get("Idempotent-Replayed"))
	}
	sameJSONText(t, "create_issue and the route's replay", created, shortOf(t, a.e.URL, replay))

	// update_issue with the version, then a stale one: the route's 409.
	old := is.Version
	res, got = tool("update_issue", map[string]any{"key": is.Key, "summary": "Renamed by an agent", "priority": "high", "estimate": 2, "due": "2027-02-01", "assignee": a.ada.ID, "version": old})
	ok("update_issue", res)
	sameJSONText(t, "update_issue and GET", got, shortOf(t, a.e.URL, route(200, "GET", "/api/v1/issues/"+is.Key, "")))
	a.e.Do(t, tracker.UpdateIssue{By: a.boBy(), Issue: a.issueID(is.Key), Seen: tracker.AnyVersion, Edits: []tracker.FieldEdit{{Field: tracker.FieldSummary, Text: "Bo's words"}}})
	res, got = tool("update_issue", map[string]any{"key": is.Key, "summary": "Stale", "version": old})
	if !res.IsError {
		t.Error("FR-154.5: a conflict is no error result")
	}
	sameJSONText(t, "update_issue's conflict", got, markupOnly(t, route(409, "PATCH", "/api/v1/issues/"+is.Key, `{"summary":"Stale"}`, "If-Match", `"`+old+`"`)))

	// move_issue, and a status the workflow does not have.
	res, got = tool("move_issue", map[string]any{"key": is.Key, "status": "In Progress"})
	ok("move_issue", res)
	sameJSONText(t, "move_issue and GET", got, shortOf(t, a.e.URL, route(200, "GET", "/api/v1/issues/"+is.Key, "")))
	if !strings.Contains(got, `"In Progress"`) || !strings.Contains(got, `"url":"`+a.e.URL+"/"+is.Key+`"`) {
		t.Errorf("move_issue: %s", got)
	}
	res, got = tool("move_issue", map[string]any{"key": is.Key, "status": "Nowhere"})
	if !res.IsError {
		t.Error("FR-154.5: a refusal is no error result")
	}
	sameJSONText(t, "move_issue's refusal", got, route(422, "POST", "/api/v1/issues/"+is.Key+"/transitions", `{"status":"Nowhere"}`))

	// add_comment: the comment the route lists; a key used on the route
	// first answers the tool the route's answer.
	commentOut := func(id string) string {
		b, _ := json.Marshal(map[string]string{"key": is.Key, "comment": id, "url": a.e.URL + "/" + is.Key})
		return string(b)
	}
	res, got = tool("add_comment", map[string]any{"key": is.Key, "body": "Started"})
	ok("add_comment", res)
	var cm struct{ Comment string }
	json.Unmarshal([]byte(got), &cm)
	var page api.CommentPage
	json.Unmarshal([]byte(route(200, "GET", "/api/v1/issues/"+is.Key+"/comments", "")), &page)
	if len(page.Comments) == 0 || page.Comments[0].ID != cm.Comment || page.Comments[0].Body != "Started" {
		t.Errorf("add_comment: %s not the newest of %+v", got, page.Comments)
	}
	sameJSONText(t, "add_comment", got, commentOut(cm.Comment))
	var first api.Comment
	json.Unmarshal([]byte(route(201, "POST", "/api/v1/issues/"+is.Key+"/comments", `{"body":"From the route"}`, "Idempotency-Key", "route-comment")), &first)
	res, got = tool("add_comment", map[string]any{"key": is.Key, "body": "From the route", "idempotency_key": "route-comment"})
	ok("add_comment again", res)
	sameJSONText(t, "add_comment with the route's key", got, commentOut(first.ID))
	// FR-151.9: a mismatch names the key as each transport takes it.
	res, got = tool("add_comment", map[string]any{"key": is.Key, "body": "Something else", "idempotency_key": "route-comment"})
	if e, _ := apiErrorOf(t, got); !res.IsError || e.Code != api.CodeIdempotencyMismatch || e.Field != "idempotency_key" || !strings.Contains(e.Message, "idempotency_key") {
		t.Errorf("FR-154.4: a mismatch through MCP: %s", got)
	}
	_, body := a.call("POST", "/api/v1/issues/"+is.Key+"/comments", tok, `{"body":"Something else"}`, "Idempotency-Key", "route-comment")
	if e, _ := apiErrorOf(t, body); e.Code != api.CodeIdempotencyMismatch || e.Field != "Idempotency-Key" || !strings.Contains(e.Message, "Idempotency-Key") {
		t.Errorf("FR-151.9: a mismatch through the route: %s", body)
	}

	// link_issues and unlink_issues.
	res, got = tool("link_issues", map[string]any{"key": is.Key, "kind": "relates to", "issue": "WEB-1"})
	ok("link_issues", res)
	read = route(200, "GET", "/api/v1/issues/"+is.Key, "")
	sameJSONText(t, "link_issues and GET", got, shortOf(t, a.e.URL, read))
	if !strings.Contains(read, `"relates to"`) {
		t.Errorf("link_issues: %s", read)
	}
	res, got = tool("unlink_issues", map[string]any{"key": "WEB-1", "kind": "relates to", "issue": is.Key, "idempotency_key": "unlink"})
	ok("unlink_issues", res)
	read = route(200, "GET", "/api/v1/issues/WEB-1", "")
	sameJSONText(t, "unlink_issues and GET", got, shortOf(t, a.e.URL, read))
	if strings.Contains(read, is.Key) {
		t.Errorf("unlink_issues: %s", read)
	}
	res2, replay = a.call("DELETE", "/api/v1/issues/WEB-1/links", tok, `{"kind":"relates to","issue":"`+is.Key+`"}`, "Idempotency-Key", "unlink")
	if res2.StatusCode != 200 || res2.Header.Get("Idempotent-Replayed") != "true" {
		t.Errorf("FR-154.4: DELETE with the tool's key: %d %s", res2.StatusCode, replay)
	}

	// create_project (FR-154.3): key, name and the board's URL of the
	// project the route lists; its key answers the route the kept project.
	res, got = tool("create_project", map[string]any{"key": "ops", "name": "Operations", "category": "acme", "idempotency_key": "mcp-project"})
	ok("create_project", res)
	b, _ := json.Marshal(map[string]string{"key": "OPS", "name": "Operations", "url": a.e.URL + "/projects/OPS"})
	sameJSONText(t, "create_project", got, string(b))
	var projects struct{ Projects []api.Project }
	json.Unmarshal([]byte(route(200, "GET", "/api/v1/projects", "")), &projects)
	i := slices.IndexFunc(projects.Projects, func(p api.Project) bool { return p.Key == "OPS" })
	if i < 0 || projects.Projects[i].Lead == nil || projects.Projects[i].Lead.ID != a.ada.ID || projects.Projects[i].Category != "acme" {
		t.Fatalf("FR-02: the projects after create_project: %+v", projects.Projects)
	}
	res2, replay = a.call("POST", "/api/v1/projects", tok, `{"key":"ops","name":"Operations","category":"acme"}`, "Idempotency-Key", "mcp-project")
	var kept api.Project
	if json.Unmarshal([]byte(replay), &kept); res2.StatusCode != 201 || res2.Header.Get("Idempotent-Replayed") != "true" || !reflect.DeepEqual(kept, projects.Projects[i]) {
		t.Errorf("FR-154.3: the route with create_project's key: %d %s", res2.StatusCode, replay)
	}
	if code, _ := webtest.Get(t, a.c, a.e.URL+"/projects/OPS/board"); code != 200 {
		t.Errorf("the new project's board: %d", code)
	}

	// upsert_issue (FR-157.4): the short result and created, first true
	// and then false; its key answers the route the kept result.
	upserted := func(got string, created bool) string {
		var short map[string]any
		var u struct{ Key string }
		json.Unmarshal([]byte(got), &u)
		json.Unmarshal([]byte(shortOf(t, a.e.URL, route(200, "GET", "/api/v1/issues/"+u.Key, ""))), &short)
		short["created"] = created
		b, _ := json.Marshal(short)
		return string(b)
	}
	res, got = tool("upsert_issue", map[string]any{"project": "WEB", "ref": "ops-check:nats", "type": "task", "summary": "Old nats", "idempotency_key": "mcp-upsert"})
	ok("upsert_issue", res)
	sameJSONText(t, "upsert_issue, created", got, upserted(got, true))
	res2, replay = a.call("PUT", "/api/v1/projects/WEB/issues/by-ref/ops-check:nats", tok, `{"type":"task","summary":"Old nats"}`, "Idempotency-Key", "mcp-upsert")
	if res2.StatusCode != 201 || res2.Header.Get("Idempotent-Replayed") != "true" {
		t.Errorf("FR-154.4: PUT with upsert_issue's key: %d %s", res2.StatusCode, replay)
	}
	res, got = tool("upsert_issue", map[string]any{"project": "WEB", "ref": "ops-check:nats", "summary": "Still old", "due": nil})
	ok("upsert_issue again", res)
	sameJSONText(t, "upsert_issue, changed", got, upserted(got, false))

	matchPageTools(t, a, called)  // api_pages_test.go
	matchImageTools(t, a, called) // api_images_test.go

	// FR-159.5: the categories, with a token of their own, as the reads
	// above spend this one's.
	catTok := a.token("categories", true)
	cs := mcpSession(t, a.e.URL+"/mcp", catTok)
	for _, r := range []struct {
		name string
		args map[string]any
		path string
	}{
		{"list_projects", map[string]any{"category": "ACME"}, "/api/v1/projects?category=ACME"},
		{"list_categories", map[string]any{}, "/api/v1/categories"},
	} {
		called[r.name] = true
		res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: r.name, Arguments: r.args})
		if err != nil {
			t.Fatal(err)
		}
		ok(r.name, res)
		got, _ := json.Marshal(res.StructuredContent)
		answer, want := a.call("GET", r.path, catTok, "")
		if answer.StatusCode != 200 || !strings.Contains(want, `"acme"`) {
			t.Fatalf("GET %s: %d %s", r.path, answer.StatusCode, want)
		}
		sameJSONText(t, r.name, string(got), want)
	}
	// update_project (FR-159.4): the short result of the project the route
	// lists; its key answers the route the kept result.
	called["update_project"] = true
	res, err = cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "update_project",
		Arguments: map[string]any{"project": "web", "description": "Our site.", "category": nil, "idempotency_key": "mcp-settings"}})
	if err != nil {
		t.Fatal(err)
	}
	ok("update_project", res)
	settings, _ := json.Marshal(res.StructuredContent)
	b, _ = json.Marshal(map[string]string{"key": "WEB", "name": "Website", "url": a.e.URL + "/projects/WEB"})
	sameJSONText(t, "update_project", string(settings), string(b))
	res2, replay = a.call("PATCH", "/api/v1/projects/web", catTok, `{"description":"Our site.","category":null}`, "Idempotency-Key", "mcp-settings")
	if res2.StatusCode != 200 || res2.Header.Get("Idempotent-Replayed") != "true" || strings.Contains(replay, `"acme"`) {
		t.Errorf("FR-154.4: PATCH with update_project's key: %d %s", res2.StatusCode, replay)
	}

	// FR-157.7 to FR-157.9: sessions through every tool that takes or shows
	// one, with a token of its own.
	sesTok := a.token("sessions", true)
	ss := mcpSession(t, a.e.URL+"/mcp", sesTok)
	sesCall := func(name string, args map[string]any) string {
		t.Helper()
		res, err := ss.CallTool(context.Background(), &sdk.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		ok(name, res)
		b, _ := json.Marshal(res.StructuredContent)
		return string(b)
	}
	sesCall("create_project", map[string]any{"key": "SES", "name": "Sessions", "default_session": "tickit"})
	got = sesCall("create_issue", map[string]any{"project": "SES", "type": "task", "summary": "Defaulted"})
	json.Unmarshal([]byte(got), &short)
	if read := route(200, "GET", "/api/v1/issues/"+short.Key, ""); !strings.Contains(read, `"session":"tickit"`) {
		t.Errorf("FR-157.8: create_issue without a session: %s", read)
	}
	sesCall("create_issue", map[string]any{"project": "SES", "type": "task", "summary": "Own", "session": "libretto"})
	sesCall("update_issue", map[string]any{"key": short.Key, "session": "north"})
	sesCall("upsert_issue", map[string]any{"project": "SES", "ref": "ops-check:x", "type": "task", "summary": "Kept", "session": "south"})
	for _, r := range []struct {
		name string
		args map[string]any
		path string
	}{
		{"search_issues", map[string]any{"session": []string{"north", "south"}, "sort": "key", "dir": "asc"}, "/api/v1/issues?session=north,south&sort=key&dir=asc"},
		{"search_issues", map[string]any{"project": []string{"SES"}, "session": []string{"none"}}, "/api/v1/issues?project=SES&session=none"},
		{"get_issue", map[string]any{"key": short.Key}, "/api/v1/issues/" + short.Key},
		{"list_projects", map[string]any{"repo": ""}, "/api/v1/projects"},
	} {
		got := sesCall(r.name, r.args)
		answer, want := a.call("GET", r.path, sesTok, "")
		if answer.StatusCode != 200 {
			t.Fatalf("GET %s: %d %s", r.path, answer.StatusCode, want)
		}
		sameJSONText(t, r.name, got, markupOnly(t, want))
	}
	if got := sesCall("search_issues", map[string]any{"session": []string{"north", "south"}, "sort": "key", "dir": "asc"}); !strings.Contains(got, `"session":"north"`) || !strings.Contains(got, `"session":"south"`) || strings.Contains(got, "libretto") {
		t.Errorf("FR-157.9: search_issues by session: %s", got)
	}
	if got := sesCall("list_projects", map[string]any{}); !strings.Contains(got, `"default_session":"tickit"`) {
		t.Errorf("FR-157.8: list_projects: %s", got)
	}

	// Another token's session: this one's reads are spent.
	list, err := mcpSession(t, a.e.URL+"/mcp", a.token("lister", true)).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tl := range list.Tools {
		if !called[tl.Name] {
			t.Errorf("FR-154.7: the tool %s is not compared", tl.Name)
		}
	}
	if len(list.Tools) != 25 {
		t.Errorf("FR-154.3: %d tools", len(list.Tools))
	}
}

// FR-151.1, FR-151.2, FR-154.1, DM-14: without -api, /api/ and /mcp
// answer 404 to anyone, a token or a cookie; with it, a GET of /mcp
// answers 405, and a visitor's cookie meets the API's 401, not the login
// gate's redirect; neither sets a cookie.
func TestAPIAndMCPMounted(t *testing.T) {
	off := webtest.StartWith(t, webtest.Options{Private: true})
	for _, path := range []string{"/api/v1/projects", "/api/", "/mcp"} {
		for _, method := range []string{"GET", "POST"} {
			req, _ := http.NewRequest(method, off.URL+path, strings.NewReader(`{}`))
			req.Header.Set("Authorization", "Bearer tk_"+strings.Repeat("a", 43))
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			if res.StatusCode != 404 || len(res.Cookies()) > 0 {
				t.Errorf("without -api, %s %s: %d %v", method, path, res.StatusCode, res.Cookies())
			}
		}
	}
	a := startAPI(t)
	res, _ := a.call("GET", "/mcp", "", "")
	if res.StatusCode != 405 || len(res.Cookies()) > 0 {
		t.Errorf("GET /mcp: %d", res.StatusCode)
	}
	visitor := webtest.Client(t)
	visitor.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	webtest.Get(t, visitor, a.e.URL+"/login") // a session cookie
	for _, path := range []string{"/api/v1/projects", "/mcp"} {
		req, _ := http.NewRequest("POST", a.e.URL+path, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		if path != "/mcp" {
			req.Method = "GET"
		}
		res, err := visitor.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if e, _ := apiErrorOf(t, string(b)); res.StatusCode != 401 || e.Code != api.CodeUnauthorized || res.Header.Get("WWW-Authenticate") != "Bearer" ||
			len(res.Cookies()) > 0 || res.Header.Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("%s with a visitor's cookie: %d %s", path, res.StatusCode, b)
		}
	}
}

// NFR-01.2, TICK-17: an issue's link to an issue of a project the token's
// person may not read is left out of the API's and MCP's answers, and
// the history names it without its key, after that project's key
// changed (FR-07) too.
func TestAPILinksRestricted(t *testing.T) {
	a := startAPI(t)
	sec := tracker.NewID()
	a.e.Do(t, tracker.CreateProject{By: a.by(), ID: sec, Key: "SEC", Name: "Secret"})
	a.e.Do(t, tracker.CreateIssue{By: a.by(), Project: sec, Type: tracker.Task, Summary: "The secret plan"})
	a.e.Do(t, tracker.LinkIssues{By: a.by(), Issue: a.issueID("WEB-1"), Type: tracker.Blocks, Other: a.issueID("SEC-1")})
	a.e.Do(t, tracker.ChangeProjectKey{By: a.by(), Project: sec, Key: "SECX"})
	boTok, adaTok := a.tokenOf(a.boClient(), "bo", false), a.token("ada", false)
	var is api.Issue
	a.want(200, &is, "GET", "/api/v1/issues/WEB-1?history=50", adaTok, "")
	if len(is.Links) != 1 || is.Links[0].Issue != "SECX-1" {
		t.Errorf("ada, who reads SECX, sees the links %+v", is.Links)
	}
	_, body := a.call("GET", "/api/v1/issues/WEB-1?history=50", boTok, "")
	_, hist := a.call("GET", "/api/v1/issues/WEB-1/history", boTok, "")
	s := mcpSession(t, a.e.URL+"/mcp", boTok)
	res, err := s.CallTool(context.Background(), &sdk.CallToolParams{Name: "get_issue", Arguments: map[string]any{"key": "WEB-1", "history": 50}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(res.StructuredContent)
	for what, got := range map[string]string{"issue": body, "history": hist, "get_issue": string(b)} {
		if strings.Contains(got, "SECX") || strings.Contains(got, "secret plan") {
			t.Errorf("NFR-01.2: %s shows bo the closed project's issue: %s", what, got)
		}
		if !strings.Contains(got, tracker.RestrictedIssue) {
			t.Errorf("NFR-01.2: %s's history does not name the link restricted: %s", what, got)
		}
	}
}
