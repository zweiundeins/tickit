package views

import (
	"strconv"

	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/ui"
)

func sectionID(id string) string {
	if id == "" {
		return "backlog"
	}
	return id
}

func sprintMeta(s tracker.Sprint) string {
	switch {
	case s.Start != "" && s.End != "":
		return tracker.Date(s.Start) + " to " + tracker.Date(s.End)
	case s.End != "":
		return "ends " + tracker.Date(s.End)
	}
	return ""
}

// backlogFaces are the faces the backlog's frame refers to.
func backlogFaces(d BacklogData) []ui.Person {
	var out []ui.Person
	seen := map[string]bool{}
	add := func(cards []tracker.Card) {
		for _, c := range cards {
			if c.Assignee != "" && !seen[c.Assignee] {
				seen[c.Assignee] = true
				out = append(out, UIPerson(d.People[c.Assignee]))
			}
		}
	}
	for _, s := range d.View.Sprints {
		add(s.Cards)
	}
	add(d.View.Cards)
	return out
}

// backlogMoreHref is the backlog with tracker.BacklogStep more issues in
// no sprint (NFR-39).
func backlogMoreHref(b tracker.BacklogView) string {
	return "/projects/" + b.Project.Key + "/backlog?show=" + strconv.Itoa(b.Shown+tracker.BacklogStep) + "#bls-backlog"
}

// backlogListHref is the issue list of the backlog's open issues in no
// sprint in rank order.
func backlogListHref(b tracker.BacklogView) string {
	q := tracker.Query{Filter: tracker.Filter{Projects: []string{b.Project.Key}, Categories: []tracker.Category{tracker.ToDo, tracker.InProgress}, Sprints: []string{tracker.NoSprint}}, Sort: tracker.Sort{By: tracker.SortRank}}
	return "/issues?" + q.Values().Encode()
}

// sprintListHref is the issue list of a future sprint's open issues in
// rank order.
func sprintListHref(b tracker.BacklogView, sprint string) string {
	q := tracker.Query{Filter: tracker.Filter{Projects: []string{b.Project.Key}, Categories: []tracker.Category{tracker.ToDo, tracker.InProgress}, Sprints: []string{sprint}}, Sort: tracker.Sort{By: tracker.SortRank}}
	return "/issues?" + q.Values().Encode()
}
