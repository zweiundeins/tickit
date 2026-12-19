package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/zweiundeins/tickit/internal/api"
)

// FR-157.7 to FR-157.9: a project's default_session through POST and
// PATCH of projects and in their list; an issue's session on create (the
// default when absent), PATCH with If-Match and null, the upsert, reads,
// and ?session= with commas and none.
func TestAPISessions(t *testing.T) {
	w := newWorld(t, worldOptions{})
	res, b := w.call("POST", "/api/v1/projects", tokOwner, `{"key":"ses","name":"Sessions","default_session":"tickit"}`)
	var p api.Project
	if res.StatusCode != http.StatusCreated || json.Unmarshal([]byte(b), &p) != nil || p.DefaultSession != "tickit" {
		t.Fatalf("FR-157.8: create a project: %d %s", res.StatusCode, b)
	}
	var is api.Issue
	if res, b := w.call("POST", "/api/v1/issues", tokOwner, `{"project":"SES","type":"task","summary":"Defaulted"}`); res.StatusCode != 201 || json.Unmarshal([]byte(b), &is) != nil || is.Session != "tickit" {
		t.Errorf("FR-157.8: an issue without a session: %d %s", res.StatusCode, b)
	}
	if res, b := w.call("POST", "/api/v1/issues", tokOwner, `{"project":"SES","type":"task","summary":"Own","session":"libretto"}`); res.StatusCode != 201 || !strings.Contains(b, `"session":"libretto"`) {
		t.Errorf("FR-157.7: an issue with a session: %d %s", res.StatusCode, b)
	}
	res, b = w.call("PUT", "/api/v1/projects/SES/issues/by-ref/ops-check:x", tokOwner, `{"type":"task","summary":"Upserted"}`)
	if res.StatusCode != 201 || !strings.Contains(b, `"session":"tickit"`) {
		t.Errorf("FR-157.8: an upsert's create: %d %s", res.StatusCode, b)
	}
	res, b = w.call("PUT", "/api/v1/projects/SES/issues/by-ref/ops-check:x", tokOwner, `{"session":"tower"}`)
	if res.StatusCode != 200 || !strings.Contains(b, `"session":"tower"`) {
		t.Errorf("FR-157.7: an upsert's change: %d %s", res.StatusCode, b)
	}
	if res, b := w.call("PATCH", "/api/v1/projects/SES", tokOwner, `{"default_session":null}`); res.StatusCode != 200 || strings.Contains(b, "default_session") {
		t.Errorf("FR-157.8: PATCH default_session null: %d %s", res.StatusCode, b)
	}
	if res, b := w.call("PATCH", "/api/v1/projects/SES", tokOwner, `{"default_session":"sessel"}`); res.StatusCode != 200 || !strings.Contains(b, `"default_session":"sessel"`) {
		t.Errorf("FR-157.8: PATCH default_session: %d %s", res.StatusCode, b)
	}
	var list struct{ Projects []api.Project }
	w.get("/api/v1/projects", tokOwner, 200, &list)
	found := false
	for _, x := range list.Projects {
		found = found || x.Key == "SES" && x.DefaultSession == "sessel"
	}
	if !found {
		t.Errorf("FR-157.8: the list %+v", list.Projects)
	}

	res, b = w.call("PATCH", "/api/v1/issues/"+is.Key, tokOwner, `{"session":"other"}`, "If-Match", `"`+is.Version+`"`)
	var now api.Issue
	if res.StatusCode != 200 || json.Unmarshal([]byte(b), &now) != nil || now.Session != "other" {
		t.Fatalf("FR-157.7: PATCH session: %d %s", res.StatusCode, b)
	}
	res, b = w.call("PATCH", "/api/v1/issues/"+is.Key, tokOwner, `{"session":"stale"}`, "If-Match", `"`+is.Version+`"`)
	if e := errorOf(t, b); res.StatusCode != 409 || len(e.Fields) != 1 || e.Fields[0] != "session" {
		t.Errorf("FR-151.7: a stale session: %d %s", res.StatusCode, b)
	}
	if res, b := w.call("PATCH", "/api/v1/issues/"+is.Key, tokOwner, `{"session":null}`); res.StatusCode != 200 || strings.Contains(b, `"session"`) {
		t.Errorf("FR-157.7: PATCH session null: %d %s", res.StatusCode, b)
	}

	keys := func(q string) string {
		t.Helper()
		var page api.IssuePage
		w.get("/api/v1/issues?project=SES&sort=key&dir=asc&"+q, tokOwner, 200, &page)
		var out []string
		for _, i := range page.Issues {
			out = append(out, i.Key+"="+i.Session)
		}
		return strings.Join(out, " ")
	}
	for q, want := range map[string]string{
		"session=libretto":               "SES-2=libretto",
		"session=libretto,tower":         "SES-2=libretto SES-3=tower",
		"session=libretto&session=tower": "SES-2=libretto SES-3=tower",
		"session=none":                   "SES-1=",
	} {
		if got := keys(q); got != want {
			t.Errorf("FR-157.9: %s: %s, want %s", q, got, want)
		}
	}

	before := w.e.Fingerprint(t)
	for _, c := range []struct {
		method, path, body, field string
		status                    int
	}{
		{"GET", "/api/v1/issues?session=a,with+space", "", "session", 400},
		{"POST", "/api/v1/issues", `{"project":"SES","type":"task","summary":"Bad","session":"none"}`, "session", 422},
		{"PATCH", "/api/v1/issues/SES-2", `{"session":"a/b"}`, "session", 422},
		{"PATCH", "/api/v1/projects/SES", `{"default_session":"with space"}`, "default_session", 422},
		{"POST", "/api/v1/projects", `{"key":"bad","name":"Bad","default_session":"` + strings.Repeat("s", 65) + `"}`, "default_session", 422},
	} {
		res, b := w.call(c.method, c.path, tokOwner, c.body)
		if e := errorOf(t, b); res.StatusCode != c.status || e.Field != c.field {
			t.Errorf("%s %s %s: %d %s", c.method, c.path, c.body, res.StatusCode, b)
		}
	}
	if w.e.Fingerprint(t) != before {
		t.Error("a refused session changed the database")
	}
}
