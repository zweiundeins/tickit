package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/zweiundeins/tickit/internal/api"
	"github.com/zweiundeins/tickit/internal/tracker"
)

// FR-157.1, FR-157.2: POST /api/v1/projects takes a workflow and a
// repository; the list shows each status's attention and the repository,
// and ?repo= finds the projects of one exactly.
func TestAPICreateProjectWorkflow(t *testing.T) {
	w := newWorld(t, worldOptions{})
	res, b := w.call("POST", "/api/v1/projects", tokOwner, `{"key":"ops","name":"Operations","repo":"/develop/ops",
		"statuses":[{"name":"Open","category":"todo"},{"name":"Waiting for Ada","category":"InProgress","attention":true},{"id":"closed","name":"Done","category":"done"}],"start":"open"}`)
	var p api.Project
	if res.StatusCode != http.StatusCreated || json.Unmarshal([]byte(b), &p) != nil {
		t.Fatalf("create: %d %s", res.StatusCode, b)
	}
	want := []api.Status{{ID: "open", Name: "Open", Category: "todo"}, {ID: "waiting-for-ada", Name: "Waiting for Ada", Category: "inprogress", Attention: true},
		{ID: "closed", Name: "Done", Category: "done"}}
	if p.Repo != "/develop/ops" || len(p.Statuses) != 3 || p.Statuses[0] != want[0] || p.Statuses[1] != want[1] || p.Statuses[2] != want[2] {
		t.Errorf("created %+v", p)
	}
	var list struct{ Projects []api.Project }
	w.get("/api/v1/projects?repo=/develop/ops", tokOwner, 200, &list)
	if len(list.Projects) != 1 || list.Projects[0].Key != "OPS" {
		t.Errorf("?repo=: %+v", list.Projects)
	}
	w.get("/api/v1/projects?repo=/develop/ops/", tokOwner, 200, &list) // FR-157.2: trailing slashes do not count
	if len(list.Projects) != 1 || list.Projects[0].Key != "OPS" {
		t.Errorf("?repo= with a trailing slash: %+v", list.Projects)
	}
	if res, b := w.call("POST", "/api/v1/projects", tokOwner, `{"key":"slash","name":"Slash","repo":"/develop/slash//"}`); res.StatusCode != 201 || !strings.Contains(b, `"repo":"/develop/slash"`) {
		t.Errorf("FR-157.2: a repo is stored without trailing slashes: %d %s", res.StatusCode, b)
	}
	w.get("/api/v1/projects?repo=/develop", tokOwner, 200, &list)
	if len(list.Projects) != 0 {
		t.Errorf("?repo= is not exact: %+v", list.Projects)
	}
	w.get("/api/v1/projects", tokOwner, 200, &list)
	if len(list.Projects) != 4 || !strings.Contains(b, `"attention":true`) {
		t.Errorf("the list: %+v", list.Projects)
	}
	for _, c := range []struct{ body, field, msg string }{
		{`{"key":"BAD","name":"Bad","statuses":[{"name":"Open","category":"later"}]}`, "statuses", "Open: pick the category todo, inprogress or done."},
		{`{"key":"BAD","name":"Bad","statuses":[{"name":"Open","category":"todo"},{"name":"OPEN","category":"done"}]}`, "statuses", "The workflow has two statuses named OPEN."},
		{`{"key":"BAD","name":"Bad","start":"open"}`, "start", "Name the statuses of the workflow the start is one of."},
		{`{"key":"BAD","name":"Bad","repo":"` + strings.Repeat("r", 201) + `"}`, "repo", "A repository is a path or URL of at most 200 characters."},
	} {
		res, b := w.call("POST", "/api/v1/projects", tokOwner, c.body)
		if e := errorOf(t, b); res.StatusCode != 422 || e.Field != c.field || e.Message != c.msg {
			t.Errorf("%s: %d %s", c.body, res.StatusCode, b)
		}
	}

	// FR-157.1: like copies a readable project's statuses and start.
	if res, b := w.call("POST", "/api/v1/projects", tokOwner, `{"key":"src","name":"Source",
		"statuses":[{"name":"Later","category":"todo"},{"name":"Open","category":"todo"},{"name":"Blocked","category":"inprogress","attention":true},{"name":"Done","category":"done"}],"start":"open"}`); res.StatusCode != 201 {
		t.Fatalf("the source: %d %s", res.StatusCode, b)
	}
	res, b = w.call("POST", "/api/v1/projects", tokOwner, `{"key":"cpy","name":"Copy","like":"src"}`)
	var copied api.Project
	if res.StatusCode != http.StatusCreated || json.Unmarshal([]byte(b), &copied) != nil {
		t.Fatalf("like: %d %s", res.StatusCode, b)
	}
	if got, _ := json.Marshal(copied.Statuses); string(got) != `[{"id":"later","name":"Later","category":"todo"},{"id":"open","name":"Open","category":"todo"},{"id":"blocked","name":"Blocked","category":"inprogress","attention":true},{"id":"done","name":"Done","category":"done"}]` {
		t.Errorf("FR-157.1: like copied %s", got)
	}
	var is api.Issue
	if res, b := w.call("POST", "/api/v1/issues", tokOwner, `{"project":"CPY","type":"task","summary":"First"}`); res.StatusCode != 201 || json.Unmarshal([]byte(b), &is) != nil || is.Status.ID != "open" {
		t.Errorf("FR-157.1: like's start: %d %s", res.StatusCode, b)
	}
	for _, c := range []struct {
		token, body string
		status      int
	}{
		{tokOwner, `{"key":"BAD","name":"Bad","like":"ops","statuses":[{"name":"Open","category":"todo"}]}`, 400},
		{tokOther, `{"key":"BAD","name":"Bad","like":"sec"}`, 400},
		{tokOwner, `{"key":"BAD","name":"Bad","like":"nope"}`, 400},
	} {
		if res, b := w.call("POST", "/api/v1/projects", c.token, c.body); res.StatusCode != c.status || errorOf(t, b).Field != "like" {
			t.Errorf("FR-157.1: %s: %d %s", c.body, res.StatusCode, b)
		}
	}
	if res, b := w.call("POST", "/api/v1/projects", tokOther, `{"key":"BAD","name":"Bad","like":"sec"}`); strings.Contains(b, "Secret") || strings.Contains(b, "todo") {
		t.Errorf("NFR-01: like leaks a closed project: %d %s", res.StatusCode, b)
	}
}

// FR-157.3: an issue's ref is set on create and by PATCH, cleared by null,
// unique in its project, shown in reads and found by GET /issues?ref=.
func TestAPIRefs(t *testing.T) {
	w := newWorld(t, worldOptions{})
	var is api.Issue
	res, b := w.call("POST", "/api/v1/issues", tokOwner, `{"project":"OPN","type":"task","summary":"Old nats","ref":"ops-check:nats-server"}`)
	if res.StatusCode != 201 || json.Unmarshal([]byte(b), &is) != nil || is.Ref != "ops-check:nats-server" {
		t.Fatalf("create: %d %s", res.StatusCode, b)
	}
	res, b = w.call("POST", "/api/v1/issues", tokOwner, `{"project":"OPN","type":"task","summary":"Again","ref":"ops-check:nats-server"}`)
	if e := errorOf(t, b); res.StatusCode != 422 || e.Field != "ref" || e.Message != is.Key+" holds the ref ops-check:nats-server already." {
		t.Errorf("a taken ref: %d %s", res.StatusCode, b)
	}
	var page api.IssuePage
	w.get("/api/v1/issues?ref=ops-check:nats-server", tokOwner, 200, &page)
	if len(page.Issues) != 1 || page.Issues[0].Key != is.Key || page.Issues[0].Ref != "ops-check:nats-server" {
		t.Errorf("?ref=: %+v", page.Issues)
	}
	if res, b := w.call("GET", "/api/v1/issues?ref=with+space", tokOwner, ""); res.StatusCode != 400 || errorOf(t, b).Field != "ref" {
		t.Errorf("a malformed ref: %d %s", res.StatusCode, b)
	}
	res, b = w.call("PATCH", "/api/v1/issues/OPN-2", tokOwner, `{"ref":"plan/PROGRESS.md"}`)
	if res.StatusCode != 200 || !strings.Contains(b, `"ref":"plan/PROGRESS.md"`) {
		t.Errorf("PATCH ref: %d %s", res.StatusCode, b)
	}
	res, b = w.call("PATCH", "/api/v1/issues/OPN-2", tokOwner, `{"ref":null}`)
	if res.StatusCode != 200 || strings.Contains(b, `"ref"`) {
		t.Errorf("PATCH ref null: %d %s", res.StatusCode, b)
	}
	// F14: a list of labels longer than an issue holds is refused before the writer.
	labels := `["` + strings.Repeat(`a","`, tracker.MaxLabels) + `b"]`
	for _, r := range [][3]string{{"PATCH", "/api/v1/issues/OPN-2", `{"labels":` + labels + `}`},
		{"POST", "/api/v1/issues", `{"project":"OPN","type":"task","summary":"Many","labels":` + labels + `}`}} {
		if res, b := w.call(r[0], r[1], tokOwner, r[2]); res.StatusCode != 422 || errorOf(t, b).Field != "labels" {
			t.Errorf("%s with %d labels: %d %s", r[0], tracker.MaxLabels+1, res.StatusCode, b)
		}
	}
}

// FR-157.4: PUT .../issues/by-ref/{ref} creates the issue that holds ref
// (201), then changes the fields it is given (200), reopens a done one
// with reopen, and answers what PATCH answers: conflicts, refusals, a
// read-only token's 403, a replay of its Idempotency-Key.
func TestAPIUpsertByRef(t *testing.T) {
	w := newWorld(t, worldOptions{})
	path := "/api/v1/projects/OPN/issues/by-ref/ops-check:nats-server"
	res, b := w.call("PUT", path, tokOwner, `{"project":"opn","type":"Bug","summary":"nats-server 2.10 is old","labels":["ops-check"],"due":"2027-01-15"}`, "Idempotency-Key", "u1")
	var is api.Issue
	if res.StatusCode != 201 || json.Unmarshal([]byte(b), &is) != nil || is.Ref != "ops-check:nats-server" || is.Type != "bug" || is.Due != "2027-01-15" {
		t.Fatalf("create: %d %s", res.StatusCode, b)
	}
	if res, again := w.call("PUT", path, tokOwner, `{"project":"opn","type":"Bug","summary":"nats-server 2.10 is old","labels":["ops-check"],"due":"2027-01-15"}`, "Idempotency-Key", "u1"); res.StatusCode != 201 || again != b {
		t.Errorf("FR-151.9: the replay %d %s", res.StatusCode, again)
	}
	res, b = w.call("PUT", path, tokOwner, `{"summary":"nats-server 2.10 is still old","due":null}`)
	var up api.Issue
	if res.StatusCode != 200 || json.Unmarshal([]byte(b), &up) != nil || up.Key != is.Key || up.Summary != "nats-server 2.10 is still old" || up.Due != "" || up.Type != "bug" {
		t.Fatalf("update: %d %s", res.StatusCode, b)
	}
	w.call("POST", "/api/v1/issues/"+is.Key+"/transitions", tokOwner, `{"status":"Done"}`)
	res, b = w.call("PUT", path, tokOwner, `{"summary":"Clean"}`)
	if res.StatusCode != 200 || !strings.Contains(b, `"category":"done"`) {
		t.Errorf("without reopen a done issue stays done: %d %s", res.StatusCode, b)
	}
	res, b = w.call("PUT", path, tokOwner, `{"reopen":true}`)
	if res.StatusCode != 200 || !strings.Contains(b, `"status":{"id":"todo"`) {
		t.Errorf("reopen: %d %s", res.StatusCode, b)
	}
	var now api.Issue
	json.Unmarshal([]byte(b), &now)
	w.call("PATCH", "/api/v1/issues/"+is.Key, tokMember, `{"summary":"By the member"}`)
	res, b = w.call("PUT", path, tokOwner, `{"summary":"Stale"}`, "If-Match", `"`+now.Version+`"`)
	if e := errorOf(t, b); res.StatusCode != 409 || e.Code != api.CodeConflict || !strings.Contains(b, `"issue":`) {
		t.Errorf("a stale If-Match: %d %s", res.StatusCode, b)
	}
	res, b = w.call("PUT", "/api/v1/projects/OPN/issues/by-ref/plan/HANDOFF.md", tokOwner, `{"type":"task","summary":"Handover"}`, "If-Match", `"1.1"`)
	if e := errorOf(t, b); res.StatusCode != 409 || e.Fields[0] != "ref" {
		t.Errorf("If-Match on a create: %d %s", res.StatusCode, b)
	}
	res, b = w.call("PUT", "/api/v1/projects/OPN/issues/by-ref/plan/HANDOFF.md", tokOwner, `{"type":"task","summary":"Handover"}`)
	if res.StatusCode != 201 || !strings.Contains(b, `"ref":"plan/HANDOFF.md"`) {
		t.Errorf("a ref with a slash: %d %s", res.StatusCode, b)
	}
	before := w.e.Fingerprint(t)
	for _, c := range []struct {
		token, path, body, code, field string
		status                         int
	}{
		{tokReadOnly, path, `{"summary":"x"}`, api.CodeForbidden, "", 403},
		{tokOther, "/api/v1/projects/SEC/issues/by-ref/x", `{"type":"task","summary":"x"}`, api.CodeNotFound, "", 404},
		{tokOwner, "/api/v1/projects/OPN/issues/by-ref/with%20space", `{"type":"task","summary":"x"}`, api.CodeRefused, "ref", 422},
		{tokOwner, "/api/v1/projects/OPN/issues/by-ref/new", `{"summary":"No type"}`, api.CodeRefused, "type", 422},
		{tokOwner, path, `{"ref":"other"}`, api.CodeInvalid, "ref", 400},
		{tokOwner, path, `{"project":"SEC"}`, api.CodeInvalid, "project", 400},
		{tokOwner, path, `{"summary":5}`, api.CodeInvalid, "summary", 400},
		{tokOwner, path, `{"summary":null}`, api.CodeRefused, "summary", 422},
	} {
		res, b := w.call("PUT", c.path, c.token, c.body)
		if e := errorOf(t, b); res.StatusCode != c.status || e.Code != c.code || e.Field != c.field {
			t.Errorf("%s %s: %d %s", c.path, c.body, res.StatusCode, b)
		}
	}
	if w.e.Fingerprint(t) != before {
		t.Error("a refused upsert changed the database")
	}
}

// FR-157.5: what south asks: the open issues due by a day, across every
// project the token's person reads, soonest first.
func TestAPIDueBeforeAcrossProjects(t *testing.T) {
	w := newWorld(t, worldOptions{})
	by := w.by("owner")
	for _, c := range []struct{ id, due string }{{"sec1", "2027-01-10"}, {"story", "2027-01-05"}, {"epic", "2027-03-01"}} {
		w.e.Do(t, tracker.SetDue{By: by, Issue: w.ids[c.id], Due: c.due, Seen: 1 << 40})
	}
	w.e.Do(t, tracker.CreateIssue{By: by, Project: w.ids["opn"], Type: tracker.Task, Summary: "Done already", Due: "2027-01-01", Status: tracker.StatusDone})
	keys := func(token string) string {
		var page api.IssuePage
		w.get("/api/v1/issues?due_to=2027-01-31&category=todo&category=inprogress&sort=due&dir=asc", token, 200, &page)
		var out []string
		for _, i := range page.Issues {
			out = append(out, i.Key+" "+i.Due)
		}
		return strings.Join(out, ", ")
	}
	if got := keys(tokOwner); got != "OPN-2 2027-01-05, SEC-1 2027-01-10" {
		t.Errorf("the owner's due issues: %s", got)
	}
	if got := keys(tokOther); got != "OPN-2 2027-01-05" {
		t.Errorf("FR-151.3: another's due issues: %s", got)
	}
}
