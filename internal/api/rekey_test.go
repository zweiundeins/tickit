package api_test

import (
	"encoding/json"
	"testing"

	"github.com/zweiundeins/tickit/internal/api"
)

// FR-07.5: PATCH takes key with the other fields in one command; every
// route then takes the old key as the new, and answers with the key now.
func TestAPIProjectKey(t *testing.T) {
	w := newWorld(t, worldOptions{})
	for body, field := range map[string]string{`{"key":"O"}`: "key", `{"key":"sec"}`: "key", `{"key":"NEW","name":""}`: "name"} {
		if res, b := w.call("PATCH", "/api/v1/projects/OPN", tokOwner, body); res.StatusCode != 422 || errorOf(t, b).Field != field {
			t.Errorf("PATCH %s: %d %s", body, res.StatusCode, b)
		}
	}
	if res, b := w.call("PATCH", "/api/v1/projects/OPN", tokOwner, `{"key":null}`); res.StatusCode != 400 || errorOf(t, b).Field != "key" {
		t.Errorf("a null key: %d %s", res.StatusCode, b)
	}
	if res, b := w.call("PATCH", "/api/v1/projects/OPN", tokOther, `{"key":"MINE"}`); res.StatusCode != 403 {
		t.Errorf("FR-07.1: without the admin's right: %d %s", res.StatusCode, b)
	}
	res, b := w.call("PATCH", "/api/v1/projects/OPN", tokOwner, `{"key":"open","name":"Opened"}`)
	var p api.Project
	if res.StatusCode != 200 || json.Unmarshal([]byte(b), &p) != nil || p.Key != "OPEN" || p.Name != "Opened" {
		t.Fatalf("PATCH key: %d %s", res.StatusCode, b)
	}
	var is api.Issue
	w.get("/api/v1/issues/OPN-2", tokOther, 200, &is)
	if is.Key != "OPEN-2" || is.Parent != "OPEN-1" {
		t.Errorf("FR-07.2: an old key read: %+v", is)
	}
	var page api.IssuePage
	w.get("/api/v1/issues?project=OPN", tokOther, 200, &page)
	if len(page.Issues) != 2 || page.Issues[0].Key[:5] != "OPEN-" {
		t.Errorf("FR-07.2: a list by the old key: %+v", page.Issues)
	}
	if res, b := w.call("PATCH", "/api/v1/issues/OPN-2", tokOwner, `{"priority":"high"}`); res.StatusCode != 200 {
		t.Errorf("FR-07.5: a write by an old key: %d %s", res.StatusCode, b)
	}
	w.get("/api/v1/issues/OPEN-2", tokOwner, 200, &is)
	if is.Priority != "high" {
		t.Errorf("the write did not land: %+v", is)
	}
	if res, b := w.call("PATCH", "/api/v1/projects/SEC", tokOwner, `{"key":"OPN"}`); res.StatusCode != 422 || errorOf(t, b).Field != "key" {
		t.Errorf("FR-07.1: another project's old key: %d %s", res.StatusCode, b)
	}
}
