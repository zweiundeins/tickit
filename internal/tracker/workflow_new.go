package tracker

import (
	"fmt"
	"strings"

	"github.com/zweiundeins/tickit/internal/tabs"
)

// NewWorkflow checks a workflow a project is created with (FR-157.1) as
// the workflow's commands check their changes (FR-36): 1 to 20 statuses,
// each with a name of 1 to 40 characters, unique without regard to case,
// and a category. A status without an id gets one of its name, as
// AddStatus gives it, so a name has the same id in every project; ids
// are unique. Start is a status's id or name, the first To Do status
// when empty, else the first. Every transition is allowed.
func NewWorkflow(w Workflow) (Workflow, error) {
	if len(w.Statuses) == 0 || len(w.Statuses) > MaxStatuses {
		return Workflow{}, tabs.Refuse("statuses", fmt.Sprintf("A workflow has 1 to %d statuses.", MaxStatuses))
	}
	var s ProjectState
	for _, st := range w.Statuses {
		name, err := statusName(st.Name)
		if err != nil {
			return Workflow{}, tabs.Refuse("statuses", err.Error())
		}
		if !st.Category.Valid() {
			return Workflow{}, tabs.Refuse("statuses", name+": pick the category todo, inprogress or done.")
		}
		for _, o := range s.Workflow.Statuses {
			if strings.EqualFold(o.Name, name) {
				return Workflow{}, tabs.Refuse("statuses", "The workflow has two statuses named "+name+".")
			}
		}
		id := strings.TrimSpace(st.ID)
		switch {
		case id == "":
			if id = newStatusID(s, name); ColumnLike(id) {
				id = newStatusID(s, "status "+name)
			}
		case ColumnLike(id):
			return Workflow{}, tabs.Refuse("statuses", "A status's id is not c and a number, which board columns have: "+id+" is.")
		case !validStatusID(id):
			return Workflow{}, tabs.Refuse("statuses", "A status's id has 1 to 40 lower-case letters, digits and dashes: "+id+" has not.")
		default:
			if _, taken := s.Workflow.Status(id); taken {
				return Workflow{}, tabs.Refuse("statuses", "The workflow has two statuses with the id "+id+".")
			}
		}
		if st.Dropped && st.Category != Done {
			return Workflow{}, tabs.Refuse("statuses", name+": only a status of the Done category is dropped.")
		}
		s.Workflow.Statuses = append(s.Workflow.Statuses, Status{ID: id, Name: name, Category: st.Category, Attention: st.Attention, Dropped: st.Dropped})
	}
	out := s.Workflow
	start := strings.TrimSpace(w.Start)
	for _, st := range out.Statuses {
		if start == "" && st.Category == ToDo || start != "" && (st.ID == start || strings.EqualFold(st.Name, start)) {
			out.Start = st.ID
			break
		}
	}
	switch {
	case out.Start == "" && start != "":
		return Workflow{}, tabs.Refuse("start", "The start is a status of the workflow, by id or name.")
	case out.Start == "":
		out.Start = out.Statuses[0].ID
	}
	return out, nil
}

// validStatusID reports whether id looks as newStatusID makes them: lower
// case letters and digits in runs joined by dashes, and no board
// column's id ("c" and a number, which AddStatus and AddColumn give).
func validStatusID(id string) bool {
	if len(id) > 40 || strings.HasPrefix(id, "-") || strings.HasSuffix(id, "-") || strings.Contains(id, "--") {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
			return false
		}
	}
	return id != "" && !ColumnLike(id)
}

// ColumnLike reports whether id has the form of a column's id: "c12".
func ColumnLike(id string) bool {
	return len(id) > 1 && id[0] == 'c' && strings.Trim(id[1:], "0123456789") == ""
}
