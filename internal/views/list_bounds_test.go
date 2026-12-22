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
