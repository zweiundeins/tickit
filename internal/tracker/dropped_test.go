package tracker

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/zweiundeins/lith/events/eventstest"
)

// FR-157.10: the default workflow ends in Won't Do, a dropped Done status
// in Done's column, with the id AddStatus gives the name.
func TestDefaultWontDo(t *testing.T) {
	w := DefaultWorkflow()
	st, ok := w.Status(StatusWontDo)
	if !ok || st.Name != "Won't Do" || st.Category != Done || !st.IsDropped() || w.Order(StatusWontDo) != w.Order(StatusDone)+1 {
		t.Fatalf("Won't Do: %+v %v", st, ok)
	}
	if id := newStatusID(ProjectState{}, st.Name); id != StatusWontDo {
		t.Errorf("AddStatus gives Won't Do the id %q", id)
	}
	board := DefaultBoard(w)
	if len(board) != 6 {
		t.Errorf("the board has %d columns", len(board))
	}
	if c := board[len(board)-1]; c.ID != StatusDone || !slices.Equal(c.Statuses, []string{StatusDone, StatusWontDo}) {
		t.Errorf("the Done column: %+v", c)
	}
	// Without a Done status before it, a dropped one has a column of its own.
	alone := Workflow{Statuses: []Status{{ID: "open", Name: "Open", Category: ToDo}, {ID: "dropped", Name: "Dropped", Category: Done, Dropped: true}}}
	if b := DefaultBoard(alone); len(b) != 2 || b[1].ID != "dropped" {
		t.Errorf("a dropped status alone: %+v", b)
	}
	// A dropped status outside Done is no dropped one.
	if (Status{Category: InProgress, Dropped: true}).IsDropped() {
		t.Error("an In Progress status is dropped")
	}
	if _, err := NewWorkflow(Workflow{Statuses: []Status{{Name: "Open", Category: ToDo, Dropped: true}}}); err == nil {
		t.Error("NewWorkflow took a dropped To Do status")
	}
}

// FR-157.10: the flag's decider and AddStatus with the flags and a column.
func TestStatusDroppedDeciders(t *testing.T) {
	d := eventstest.For(setStatusDropped).Given(webCreated)
	d.When(SetStatusDropped{Status: StatusWontDo}).Then(t, StatusDroppedSet{Status: StatusWontDo})
	d.When(SetStatusDropped{Status: StatusWontDo, Dropped: true}).Then(t)
	d.When(SetStatusDropped{Status: StatusDone, Dropped: true}).Then(t, StatusDroppedSet{Status: StatusDone, Dropped: true})
	d.When(SetStatusDropped{Status: StatusBlocked, Dropped: true}).ThenError(t, errDroppedNotDone)
	d.When(SetStatusDropped{Status: "nope", Dropped: true}).ThenError(t, errNoStatus)

	var id string
	add := eventstest.For(addStatusDecider).Given(webCreated)
	add.When(addStatus{AddStatus{Name: "Duplicate", Category: Done, Dropped: true, Column: StatusDone}, &id}).
		Then(t, StatusAdded{Status: Status{ID: "duplicate", Name: "Duplicate", Category: Done, Dropped: true}, Column: StatusDone})
	add.When(addStatus{AddStatus{Name: "Parked", Category: ToDo, Dropped: true}, &id}).ThenError(t, errDroppedNotDone)
	add.When(addStatus{AddStatus{Name: "Parked", Category: ToDo, Column: "nope"}, &id}).ThenError(t, errNoColumn)
}

// FR-157.10 through the commands: the flag is the Admin's and kept in
// statuses; a drop on the Done column never ends in Won't Do; a dropped
// issue is resolved (FR-38) but its points count in no sprint's progress.
func TestStatusDropped(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	p := e.project("WEB", false)
	if err := e.do(SetStatusDropped{By: e.by(member), Project: p, Status: StatusDone, Dropped: true}); err == nil {
		t.Error("a Member set the flag")
	}
	e.must(SetStatusDropped{By: e.by(admin), Project: p, Status: StatusWontDo})
	if got := e.row(`SELECT dropped FROM statuses WHERE project_id = ? AND id = ?`, p, StatusWontDo); got != "0" {
		t.Errorf("dropped is %s after the unset", got)
	}
	e.must(SetStatusDropped{By: e.by(admin), Project: p, Status: StatusWontDo, Dropped: true})

	sp := e.result(CreateSprint{By: e.by(admin), Project: p, Name: "S1"})["id"]
	done := e.issue(member, CreateIssue{Project: p, Points: ptr(3)})
	dropped := e.issue(member, CreateIssue{Project: p, Points: ptr(5)})
	open := e.issue(member, CreateIssue{Project: p, Points: ptr(2)})
	for _, id := range []string{done, dropped, open} {
		e.must(SetSprint{By: e.by(member), Issue: id, Seen: 1 << 40, Sprint: sp})
	}
	e.must(SetStatus{By: e.by(member), Issue: done, Seen: 1 << 40, Status: StatusDone})
	e.must(SetStatus{By: e.by(member), Issue: dropped, Seen: 1 << 40, Status: StatusWontDo})
	if got := e.row(`SELECT resolved_at IS NOT NULL FROM issues WHERE id = ?`, dropped); got != "1" {
		t.Error("FR-38: a Won't Do issue has no resolved time")
	}
	pr, err := ProgressOf(ctx, e.DB.R, sp)
	if err != nil {
		t.Fatal(err)
	}
	if pr != (SprintProgress{Issues: 3, Open: 1, Points: 5, Done: 3}) {
		t.Errorf("the sprint's progress: %+v", pr)
	}
	i, err := IssueDetail(ctx, e.DB.R, dropped)
	if err != nil || !i.Dropped {
		t.Errorf("the issue is not dropped: %v", err)
	}

	// The rule of Done refuses a drop on its column, not a move to Won't Do.
	e.must(SetTransitionRule{By: e.by(admin), Project: p, Status: StatusDone, From: []string{StatusInReview}})
	if err := e.do(Move{By: e.by(member), Issue: open, Column: StatusDone, Seen: 1 << 40}); err == nil {
		t.Errorf("the drop on Done took %s", e.state(open).Status)
	}

	// An added status lands in the column named.
	id := e.result(AddStatus{By: e.by(admin), Project: p, Name: "Duplicate", Category: Done, Dropped: true, Column: StatusDone})["id"]
	if got := e.row(`SELECT board_column || ':' || dropped FROM statuses WHERE project_id = ? AND id = ?`, p, id); got != "done:1" {
		t.Errorf("the added status: %s", got)
	}
}

// FR-40.1: a workflow with more statuses than a board has columns puts
// each of them on a column, at creation and when one is added later.
func TestFullBoardKeepsEveryStatus(t *testing.T) {
	var w Workflow
	for i := range MaxColumns {
		w.Statuses = append(w.Statuses, Status{ID: fmt.Sprint("s", i), Name: fmt.Sprint("Step ", i), Category: InProgress})
	}
	w.Statuses = append(w.Statuses, Status{ID: StatusDone, Name: "Done", Category: Done}, Status{ID: StatusWontDo, Name: "Won't Do", Category: Done, Dropped: true})
	board := DefaultBoard(w)
	for _, s := range w.Statuses {
		if !slices.ContainsFunc(board, func(c BoardColumn) bool { return slices.Contains(c.Statuses, s.ID) }) {
			t.Errorf("%s has no column of %d", s.ID, len(board))
		}
	}
	e := newEnv(t)
	p := e.project("WEB", true)
	for i := range MaxColumns {
		e.result(AddStatus{By: e.by(admin), Project: p, Name: fmt.Sprint("Extra ", i), Category: ToDo})
	}
	statuses, err := Statuses(context.Background(), e.DB.R, p)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range statuses {
		if s.ID != StatusBacklog && s.Column == "" {
			t.Errorf("%s has no column", s.ID)
		}
	}
}
