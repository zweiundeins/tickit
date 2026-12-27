package views

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/tracker"
)

// FR-54.1, NFR-39: a list past tracker.CountCap counts "1000+" and says
// on its last page where it ends; a bounded text filter says so.
func TestIssueListBounds(t *testing.T) {
	l := IssueList{Results: tracker.Results{Issues: []tracker.Issue{{Key: "WEB-1", Summary: "One"}}, Total: tracker.CountCap, Capped: true, Page: 40, Pages: 40, TextBounded: true}, Now: time.Now()}
	var b bytes.Buffer
	if err := IssueListRegion(l).Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"1000+ issues", "The list goes as far as 1000 issues.", "The text filter looks through the newest 5000 issues"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("no %q", want)
		}
	}
}

// FR-40.5: a lane's "All in the issue list" holds what the board reads,
// the active sprint and the quick filter too, and the backlog's link
// only the issues in no sprint (FR-45.1).
func TestListLinksOfBounds(t *testing.T) {
	b := tracker.BoardView{Project: tracker.Project{Key: "WEB"},
		Filter: tracker.Filter{Projects: []string{"WEB"}, Sprints: []string{"s1"}, Types: []tracker.IssueType{tracker.Bug}, Text: "login"}}
	col := tracker.Column{Statuses: []tracker.Status{{ID: "todo", Category: tracker.ToDo}}, Count: tracker.ColumnCap + 5, Cards: make([]tracker.Card, tracker.ColumnCap)}
	_, _, href := laneNote(Lanes{Board: b}, col)
	for _, want := range []string{"project=WEB", "status=todo", "sprint=s1", "type=bug", "q=login"} {
		if !strings.Contains(href, want) {
			t.Errorf("the lane's link %s lacks %s", href, want)
		}
	}
	if href := backlogListHref(tracker.BacklogView{Project: tracker.Project{Key: "WEB"}}); !strings.Contains(href, "sprint=none") {
		t.Errorf("the backlog's link %s", href)
	}
}
