package api_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/api"
	"github.com/zweiundeins/tickit/internal/tracker"
)

// FR-157.10: an existing project gets Won't Do through the API: its
// admin's right, in the column named, once; the same name again answers
// the status it has and changes nothing.
func TestAPIAddStatus(t *testing.T) {
	w := newWorld(t, worldOptions{})
	ctx := context.Background()
	// A project from before Won't Do, with member as a Member.
	old := tracker.DefaultWorkflow()
	old.Statuses = old.Statuses[:7]
	w.e.Do(t, tracker.CreateProject{By: w.by("owner"), ID: w.nid("old"), Key: "OLD", Name: "Old", Lead: w.p["owner"].ID, Workflow: &old})
	pid := w.ids["old"]
	w.e.Do(t, writer.Func(func(tx *writer.Tx) error {
		return access.SetMember(tx, access.ProjectScope(pid), w.p["member"].ID, access.Member, w.p["owner"].ID, time.Now())
	}))
	const body = `{"name":"Won't Do","category":"done","dropped":true,"column":"done"}`
	for tok, want := range map[string]int{tokMember: 403, tokOther: 404, tokReadOnly: 403} {
		if res, b := w.call("POST", "/api/v1/projects/OLD/statuses", tok, body); res.StatusCode != want {
			t.Errorf("%s: %d %s", tok, res.StatusCode, b)
		}
	}
	version := func() string {
		var v string
		w.e.DB.R.QueryRow(`SELECT count(*) FROM lith_events WHERE stream_id = ?`, pid).Scan(&v)
		return v
	}
	res, b := w.call("POST", "/api/v1/projects/OLD/statuses", tokOwner, body)
	var st api.Status
	if res.StatusCode != 201 || json.Unmarshal([]byte(b), &st) != nil || st != (api.Status{ID: tracker.StatusWontDo, Name: "Won't Do", Category: "done", Dropped: true}) {
		t.Fatalf("the add: %d %s", res.StatusCode, b)
	}
	ws, _ := tracker.Statuses(ctx, w.e.DB.R, pid)
	if l := ws[len(ws)-1]; l.ID != tracker.StatusWontDo || l.Column != tracker.StatusDone {
		t.Errorf("Won't Do is in the column %q", l.Column)
	}
	if cols, _ := tracker.BoardColumns(ctx, w.e.DB.R, pid); len(cols) != 6 {
		t.Errorf("the board has %d columns", len(cols))
	}
	before := version()
	for _, again := range []string{body, `{"name":" won't do ","category":"todo"}`} {
		res, b := w.call("POST", "/api/v1/projects/OLD/statuses", tokOwner, again)
		if res.StatusCode != 200 || !strings.Contains(b, `"id":"wont-do"`) {
			t.Errorf("again: %d %s", res.StatusCode, b)
		}
	}
	if version() != before {
		t.Error("adding a name the workflow has changed it")
	}

	for in, field := range map[string]string{
		`{"name":"Parked","category":"todo","dropped":true}`:  "dropped",
		`{"name":"Parked","category":"done","column":"nope"}`: "column",
		`{"name":"Parked","category":"closed"}`:               "category",
	} {
		res, b := w.call("POST", "/api/v1/projects/OLD/statuses", tokOwner, in)
		if e := errorOf(t, b); res.StatusCode != 422 || e.Field != field {
			t.Errorf("%s: %d %s", in, res.StatusCode, b)
		}
	}
	// Without a column, a column of its own, as the settings add one.
	if res, b := w.call("POST", "/api/v1/projects/OPN/statuses", tokOwner, `{"name":"In QA","category":"inprogress","attention":true}`); res.StatusCode != 201 || !strings.Contains(b, `"attention":true`) {
		t.Errorf("In QA: %d %s", res.StatusCode, b)
	}
	if cols, _ := tracker.BoardColumns(ctx, w.e.DB.R, w.ids["opn"]); cols[len(cols)-1].Name != "In QA" {
		t.Errorf("In QA has no column of its own: %+v", cols[len(cols)-1])
	}
	var ps struct{ Projects []api.Project }
	w.get("/api/v1/projects", tokOwner, 200, &ps)
	if !strings.Contains(func() string { b, _ := json.Marshal(ps); return string(b) }(), `"id":"wont-do","name":"Won't Do","category":"done","dropped":true`) {
		t.Errorf("the list shows no dropped: %+v", ps.Projects)
	}
}
