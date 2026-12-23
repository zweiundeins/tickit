package views

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/tracker"
)

// FR-11.4, NFR-37.1: a column of done statuses marks its cards' keys once,
// on its list; in a column of mixed statuses each done card marks its own.
func TestBoardDoneKeys(t *testing.T) {
	card := func(key string, c tracker.Category) tracker.Card {
		return tracker.Card{Issue: tracker.Issue{Key: key, Summary: key, Type: tracker.Task, Category: c}}
	}
	done := tracker.Status{ID: "done", Name: "Done", Category: tracker.Done}
	l := Lanes{Board: tracker.BoardView{Columns: []tracker.Column{
		{Status: tracker.Status{ID: "c1", Name: "Review"}, Statuses: []tracker.Status{{ID: "review", Name: "Review", Category: tracker.InProgress}, {ID: "wontdo", Name: "Won't do", Category: tracker.Done}}, Cards: []tracker.Card{card("WEB-1", tracker.InProgress), card("WEB-2", tracker.Done)}},
		{Status: tracker.Status{ID: "c2", Name: "Done"}, Statuses: []tracker.Status{done}, Cards: []tracker.Card{card("WEB-3", tracker.Done)}},
	}}, Now: time.Now()}
	for _, group := range []string{LanesNone, LanesAssignee} {
		l.Group = group
		var b bytes.Buffer
		if err := BoardLanes(l).Render(context.Background(), &b); err != nil {
			t.Fatal(err)
		}
		got := b.String()
		for _, want := range []string{`<span class="tk-card__key">WEB-1</span>`, `<span class="tk-card__key" data-done>WEB-2</span>`, `data-done-keys><li class="tk-card" id="c-WEB-3"`, `<span class="tk-card__key">WEB-3</span>`} {
			if !strings.Contains(got, want) {
				t.Errorf("%s: no %s", group, want)
			}
		}
		if n := strings.Count(got, "data-done-keys"); n != 1 {
			t.Errorf("%s: %d lanes mark their keys", group, n)
		}
	}
}
