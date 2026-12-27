package tracker

import (
	"net/url"
	"strings"
	"testing"
)

// FR-157.1: a workflow given at creation is checked as FR-36's commands
// check theirs; a status without an id gets its name's, the same in every
// project; the start is the first To Do status unless named.
func TestNewWorkflow(t *testing.T) {
	w, err := NewWorkflow(Workflow{Statuses: []Status{
		{Name: "Open", Category: ToDo}, {Name: " Waiting for Ada ", Category: InProgress, Attention: true},
		{ID: "closed", Name: "Done", Category: Done}, {Name: "C5", Category: ToDo},
	}})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, s := range w.Statuses {
		ids = append(ids, s.ID)
	}
	if strings.Join(ids, " ") != "open waiting-for-ada closed status-c5" || w.Start != "open" || !w.Statuses[1].Attention || w.Statuses[1].Name != "Waiting for Ada" || w.Follows != nil {
		t.Errorf("the workflow %+v", w)
	}
	if w, err := NewWorkflow(Workflow{Statuses: []Status{{Name: "Doing", Category: InProgress}, {Name: "Done", Category: Done}}}); err != nil || w.Start != "doing" {
		t.Errorf("without a To Do status the start is the first: %+v %v", w, err)
	}
	if w, err := NewWorkflow(Workflow{Statuses: []Status{{Name: "Open", Category: ToDo}, {Name: "Doing", Category: InProgress}}, Start: "doing"}); err != nil || w.Start != "doing" {
		t.Errorf("a start by name: %+v %v", w, err)
	}
	many := make([]Status, MaxStatuses+1)
	for i := range many {
		many[i] = Status{Name: "S" + itoa(i), Category: ToDo}
	}
	for _, c := range []struct {
		w   Workflow
		msg string
	}{
		{Workflow{}, "A workflow has 1 to 20 statuses."},
		{Workflow{Statuses: many}, "A workflow has 1 to 20 statuses."},
		{Workflow{Statuses: []Status{{Name: " ", Category: ToDo}}}, "A name has 1 to 40 characters."},
		{Workflow{Statuses: []Status{{Name: "Open", Category: "later"}}}, "Open: pick the category todo, inprogress or done."},
		{Workflow{Statuses: []Status{{Name: "Open", Category: ToDo}, {Name: "open", Category: Done}}}, "The workflow has two statuses named open."},
		{Workflow{Statuses: []Status{{ID: "x", Name: "Open", Category: ToDo}, {ID: "x", Name: "Shut", Category: Done}}}, "The workflow has two statuses with the id x."},
		{Workflow{Statuses: []Status{{ID: "In Progress", Name: "Open", Category: ToDo}}}, "A status's id has 1 to 40 lower-case letters, digits and dashes: In Progress has not."},
		{Workflow{Statuses: []Status{{ID: "c3", Name: "Open", Category: ToDo}}}, "A status's id has 1 to 40 lower-case letters, digits and dashes: c3 has not."},
		{Workflow{Statuses: []Status{{Name: "Open", Category: ToDo}}, Start: "Later"}, "The start is a status of the workflow, by id or name."},
	} {
		if _, err := NewWorkflow(c.w); err == nil || refusal(t, err) != c.msg {
			t.Errorf("%+v: %v, want %q", c.w, err, c.msg)
		}
	}
}

// FR-157.1, FR-157.2: a project created with a workflow and a repository
// holds them, its board a column per status but Backlog; the repository
// changes through EditProject and is refused past 200 characters.
func TestCreateProjectWorkflowAndRepo(t *testing.T) {
	e := newEnv(t)
	wf := Workflow{Statuses: []Status{{Name: "Backlog", Category: ToDo}, {Name: "Open", Category: ToDo},
		{Name: "Waiting for Ada", Category: InProgress, Attention: true}, {Name: "Done", Category: Done}}, Start: "Open"}
	id := e.result(CreateProject{By: e.by(admin), Key: "OPS", Name: "Ops", Repo: " /develop/ops ", Workflow: &wf})["id"]
	got := e.row(`SELECT group_concat(id || ':' || category || ':' || attention || ':' || board_column, ' ') FROM (SELECT * FROM statuses WHERE project_id = ? ORDER BY position)`, id)
	if got != "backlog:todo:0: open:todo:0:open waiting-for-ada:inprogress:1:waiting-for-ada done:done:0:done" {
		t.Errorf("statuses %s", got)
	}
	start := e.issue(admin, CreateIssue{Project: id})
	if s := e.state(start); s.Status != "open" {
		t.Errorf("a new issue's status %s, want the start", s.Status)
	}
	p, err := ProjectByID(ctx, e.DB.R, id)
	if err != nil || p.Repo != "/develop/ops" {
		t.Errorf("the repo %q %v", p.Repo, err)
	}
	repo := "git@example.com:ops.git"
	e.must(EditProject{By: e.by(admin), Project: id, Repo: &repo})
	if p, _ := ProjectByID(ctx, e.DB.R, id); p.Repo != repo {
		t.Errorf("the edited repo %q", p.Repo)
	}
	long := strings.Repeat("x", MaxRepo+1)
	if err := e.do(EditProject{By: e.by(admin), Project: id, Repo: &long}); refusal(t, err) != "A repository is a path or URL of at most 200 characters." {
		t.Errorf("a long repo: %v", err)
	}
	bad := Workflow{Statuses: []Status{{Name: "Open", Category: "x"}}}
	if err := e.do(CreateProject{By: e.by(admin), Key: "BAD", Name: "Bad", Workflow: &bad}); err == nil || e.row(`SELECT count(*) FROM projects WHERE key = 'BAD'`) != "0" {
		t.Errorf("a refused workflow: %v", err)
	}
}

// FR-157.3: an issue's ref is unique in its project among the issues not
// deleted: refused when taken, free again once its issue is deleted or
// gives it up, refused on a move into a project that holds it; the issue
// list filters by it exactly, and IssueByRef finds its issue.
func TestRefs(t *testing.T) {
	e := newEnv(t)
	web, app := e.project("WEB", true), e.project("APP", true)
	a := e.issue(admin, CreateIssue{Project: web, Ref: " ops-check:nats-server "})
	if s := e.state(a); s.Ref != "ops-check:nats-server" {
		t.Errorf("the ref %q", s.Ref)
	}
	if err := e.do(CreateIssue{By: e.by(admin), Project: web, Type: Task, Summary: "Again", Ref: "ops-check:nats-server"}); refusal(t, err) != "WEB-1 holds the ref ops-check:nats-server already." {
		t.Errorf("a taken ref: %v", err)
	}
	if err := e.do(CreateIssue{By: e.by(admin), Project: web, Type: Task, Summary: "Bad", Ref: "with space"}); refusal(t, err) != RefRefusal {
		t.Errorf("a malformed ref: %v", err)
	}
	// FR-157.3: a blank ref is no ref, as on an update.
	if s := e.state(e.issue(admin, CreateIssue{Project: web, Ref: "  "})); s.Ref != "" {
		t.Errorf("a blank ref: %q", s.Ref)
	}
	// FR-157.3: a ref is a URL path's tail (by-ref/{ref...}), which keeps
	// no empty, . or .. segment.
	for _, ref := range []string{"a//b", "a/./b", "a/../b", "/a", "a/", ".", "..", "plan/."} {
		if _, ok := NormalizeRef(ref); ok {
			t.Errorf("FR-157.3: the ref %q is taken", ref)
		}
	}
	for _, ref := range []string{"plan/HANDOFF.md", "a.b/c..d", ".hidden/x"} {
		if _, ok := NormalizeRef(ref); !ok {
			t.Errorf("FR-157.3: the ref %q is refused", ref)
		}
	}
	other := e.issue(admin, CreateIssue{Project: app, Ref: "ops-check:nats-server"})
	if err := e.do(MoveToProject{By: e.by(admin), Issue: other, Project: web}); refusal(t, err) != "WEB-1 holds the ref ops-check:nats-server already." {
		t.Errorf("a move onto a taken ref: %v", err)
	}
	b := e.issue(admin, CreateIssue{Project: web})
	if err := e.do(UpdateIssue{By: e.by(admin), Issue: b, Seen: AnyVersion, Edits: []FieldEdit{{Field: FieldRef, Text: "ops-check:nats-server"}}}); refusal(t, err) != "WEB-1 holds the ref ops-check:nats-server already." {
		t.Errorf("an update onto a taken ref: %v", err)
	}
	e.must(UpdateIssue{By: e.by(admin), Issue: b, Seen: AnyVersion, Edits: []FieldEdit{{Field: FieldRef, Text: "plan:PROGRESS.md"}}})
	found := func(ref string) []string {
		t.Helper()
		res, err := Search(ctx, e.DB.R, Query{Readable: []string{web, app}, Filter: ParseFilter(url.Values{"ref": {ref}})})
		if err != nil {
			t.Fatal(err)
		}
		var keys []string
		for _, i := range res.Issues {
			keys = append(keys, i.Key+"="+i.Ref)
		}
		return keys
	}
	if got := strings.Join(found("ops-check:nats-server"), " "); got != "APP-1=ops-check:nats-server WEB-1=ops-check:nats-server" {
		t.Errorf("the ref filter: %s", got)
	}
	if got := found("ops-check:nats"); got != nil {
		t.Errorf("the ref filter is not exact: %v", got)
	}
	if i, err := IssueByRef(ctx, e.DB.R, web, "plan:PROGRESS.md"); err != nil || i.ID != b {
		t.Errorf("IssueByRef: %+v %v", i, err)
	}
	e.must(UpdateIssue{By: e.by(admin), Issue: b, Seen: AnyVersion, Edits: []FieldEdit{{Field: FieldRef}}})
	if s := e.state(b); s.Ref != "" || e.row(`SELECT ref IS NULL FROM issues WHERE id = ?`, b) != "1" {
		t.Errorf("a cleared ref: %+v", s.Ref)
	}
	if h := e.history(b); !strings.Contains(strings.Join(h, ","), "ref by "+admin.ID) {
		t.Errorf("FR-68: the history %v", h)
	}
	e.must(DeleteIssue{By: e.by(admin), Issue: a})
	e.must(MoveToProject{By: e.by(admin), Issue: other, Project: web})
	if s := e.state(other); s.Ref != "ops-check:nats-server" || s.Project != web {
		t.Errorf("the moved issue: %+v", s)
	}
}
