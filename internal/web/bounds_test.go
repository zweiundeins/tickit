package web_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tabs"
	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/tracker/trackertest"
	"github.com/zweiundeins/tickit/internal/web/webtest"
)

// seeded runs a result command as the first seeded person at at.
func seeded(t *testing.T, w *writer.Writer, op string, at time.Time, cmd func(tabs.By) writer.ResultCommand) {
	t.Helper()
	by := tabs.By{Actor: people.Seeded[0], Op: op, At: at}
	if _, err := w.DoValue(context.Background(), func(tx *writer.Tx) ([]byte, error) { return cmd(by).ApplyResult(tx) }); err != nil {
		t.Fatal(err)
	}
}

// FR-65.2, NFR-39: an issue's page shows its newest comments with a link
// to older ones; the view of more comments still gets new ones live.
func TestIssueOlderComments(t *testing.T) {
	e := webtest.Start(t)
	pr := trackertest.Board(t, e.W, "WEB", 2)
	key := pr.Keys[1]
	id := pr.IDs[key]
	at := time.Now().Add(-time.Minute)
	for n := range tracker.CommentStep + 2 {
		seeded(t, e.W, fmt.Sprint("c", n), at.Add(time.Duration(n)*time.Millisecond), func(by tabs.By) writer.ResultCommand {
			return tracker.AddComment{By: by, Issue: id, Body: tracker.PlainDoc(fmt.Sprintf("Note number %03d", n+1))}
		})
	}
	c := webtest.Client(t)
	_, page := webtest.Get(t, c, e.URL+"/"+key)
	if !strings.Contains(page, "Show 2 older comments") || !strings.Contains(page, "?comments=100#issue-comments") ||
		strings.Contains(page, "Note number 002") || !strings.Contains(page, "Note number 003") || !strings.Contains(page, "Note number 052") {
		t.Fatalf("the newest %d comments and a link to older ones not on the page", tracker.CommentStep)
	}
	code, page := webtest.Get(t, c, e.URL+"/"+key+"?comments=100")
	if code != http.StatusOK || !strings.Contains(page, "Note number 001") || strings.Contains(page, "older comment") || !strings.Contains(page, "issue:"+id+".100") {
		t.Fatalf("all comments: %d", code)
	}
	events := webtest.Listen(t, c, e.URL+"/stream?tab=tab1&v=issue:"+id+".100", nil)
	webtest.Next(t, events, "Note number 001")
	seeded(t, e.W, "new", time.Now(), func(by tabs.By) writer.ResultCommand {
		return tracker.AddComment{By: by, Issue: id, Body: tracker.PlainDoc("A new note")}
	})
	if f := webtest.Next(t, events, "A new note"); !strings.Contains(f, "Note number 001") {
		t.Error("the frame of a new comment lost the oldest")
	}
	if code, _ := webtest.Get(t, c, e.URL+"/stream?tab=tab2&v=issue:"+id+".73"); code != http.StatusBadRequest && code != http.StatusNotFound {
		t.Errorf("a view of 73 comments: %d", code)
	}
}

// FR-40.5, NFR-39: the board's done column shows the issues resolved in
// the last tracker.DoneDays days, with a link to the rest in the issue
// list.
func TestBoardDoneCutoff(t *testing.T) {
	e := webtest.Start(t)
	pr := trackertest.Board(t, e.W, "WEB", 8)
	seeded(t, e.W, "old", time.Now().AddDate(0, 0, -30), func(by tabs.By) writer.ResultCommand {
		return tracker.CreateIssue{By: by, Project: pr.ID, Type: tracker.Task, Summary: "Shipped long ago", Status: tracker.StatusDone}
	})
	_, page := webtest.Get(t, webtest.Client(t), e.URL+"/projects/WEB/board")
	if strings.Contains(page, "Shipped long ago") || !strings.Contains(page, "Resolved in the last 14 days.") ||
		!strings.Contains(page, `href="/issues?dir=desc&amp;project=WEB&amp;sort=resolved&amp;status=done&amp;status=wont-do"`) {
		t.Errorf("the done column: %s", lane(page, "done"))
	}
}

// lane is a board page's column, for a failure's message.
func lane(page, id string) string {
	i := strings.Index(page, `data-lane="`+id+`"`)
	if i < 0 {
		return "no lane " + id
	}
	return page[i:min(len(page), i+2000)]
}

// FR-45.1, NFR-39: the backlog shows tracker.BacklogStep issues in no
// sprint and "Show more" as many again, its own view.
func TestBacklogShowMore(t *testing.T) {
	e := webtest.Start(t)
	trackertest.Board(t, e.W, "WEB", 300)
	c := webtest.Client(t)
	_, page := webtest.Get(t, c, e.URL+"/projects/WEB/backlog")
	if !strings.Contains(page, "200 of ") || !strings.Contains(page, `href="/projects/WEB/backlog?show=400#bls-backlog"`) {
		t.Fatal("no Show more on the backlog")
	}
	_, page = webtest.Get(t, c, e.URL+"/projects/WEB/backlog?show=400")
	if strings.Contains(page, "Show ") && strings.Contains(page, "show=600") || !strings.Contains(page, "backlog:WEB.400") {
		t.Fatal("the backlog of 400")
	}
	events := webtest.Listen(t, c, e.URL+"/stream?tab=tab1&v=backlog:WEB.400", nil)
	webtest.Next(t, events, `id="backlog"`)
	if code, _ := webtest.Get(t, c, e.URL+"/stream?tab=tab2&v=backlog:WEB.401"); code != http.StatusBadRequest && code != http.StatusNotFound {
		t.Errorf("a backlog of 401: %d", code)
	}
}
