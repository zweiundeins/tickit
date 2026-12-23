package ui

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/a-h/templ"
)

func renderHTML(t *testing.T, c templ.Component) string {
	t.Helper()
	var b bytes.Buffer
	if err := c.Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// FR-11.4: the key of a done issue carries data-done in chips, cards and
// crumbs, and says done to a screen reader where no status shows beside it.
func TestDoneKeys(t *testing.T) {
	const note = `<span class="visually-hidden">, done</span>`
	for _, tc := range []struct {
		name       string
		c          templ.Component
		key        string
		done, said bool
	}{
		{"chip with its status", IssueChip(IssueChipProps{Key: "WEB-9", Type: Story, Status: "Done", Category: Done, Href: "/WEB-9"}), `<span class="issue-chip__key" data-done>WEB-9</span>`, true, false},
		{"chip without a status", IssueChip(IssueChipProps{Key: "WEB-9", Type: Story, Href: "/WEB-9", Glyph: true, Done: true}), `<span class="issue-chip__key" data-done>WEB-9</span>`, true, true},
		{"dropped chip", IssueChip(IssueChipProps{Key: "WEB-8", Type: Bug, Status: "Won't Do", Category: Dropped, Href: "/WEB-8"}), `<span class="issue-chip__key" data-done>WEB-8</span>`, true, false},
		{"open chip", IssueChip(IssueChipProps{Key: "WEB-7", Type: Task, Status: "To Do", Category: ToDo, Href: "/WEB-7"}), `<span class="issue-chip__key">WEB-7</span>`, false, false},
		{"deleted chip", IssueChip(IssueChipProps{Key: "WEB-4", Href: "/WEB-4", State: ChipDeleted, Done: true}), `<span class="issue-chip__key">WEB-4</span>`, false, false},
		{"card", Card(CardProps{Key: "WEB-9", Summary: "s", Href: "/WEB-9", Type: Story, Priority: Low, Done: true}), `<span class="tk-card__key" data-done>WEB-9</span>`, true, true},
		{"board card", BoardCard(CardProps{Key: "WEB-9", Summary: "s", Href: "/WEB-9", Type: Story, Priority: Low, Done: true}), `<span class="tk-card__key" data-done>WEB-9</span>`, true, true},
		{"open board card", BoardCard(CardProps{Key: "WEB-7", Summary: "s", Href: "/WEB-7", Type: Task, Priority: Low}), `<span class="tk-card__key">WEB-7</span>`, false, false},
		{"crumb", Breadcrumbs([]Crumb{{Label: "Web", Href: "/WEB"}, {Label: "WEB-9", Href: "/WEB-9", Done: true}}), `<a href="/WEB-9" data-done>WEB-9</a>`, true, true},
	} {
		got := renderHTML(t, tc.c)
		if !strings.Contains(got, tc.key) {
			t.Errorf("%s: no %s in %s", tc.name, tc.key, got)
		}
		if strings.Contains(got, note) != tc.said {
			t.Errorf("%s: says done %v, want %v: %s", tc.name, !tc.said, tc.said, got)
		}
	}
}

// FR-157.10: a dropped Done status's lozenge is the neutral one with a
// cross, not Done's tick, in lozenges, glyph rows and menus.
func TestDroppedLozenge(t *testing.T) {
	got := renderHTML(t, StatusLozenge("Won't Do", Dropped))
	if !strings.Contains(got, `<span class="tk-lozenge" data-cat="dropped"><svg class="tk-cat"`) || !strings.Contains(got, catPaths["dropped"]) || strings.Contains(got, catPaths["done"]) {
		t.Errorf("the lozenge: %s", got)
	}
	if catPaths["dropped"] == "" || catPaths["dropped"] == catPaths["done"] {
		t.Error("Dropped has no marker of its own")
	}
	if got := renderHTML(t, StatusGlyph("Won't Do", Dropped)); !strings.Contains(got, `data-cat="dropped"><i data-cat="dropped">`) {
		t.Errorf("the glyph row: %s", got)
	}
	if !strings.Contains(glyphSheet(), `i[data-cat="dropped"]::before`) {
		t.Error("the glyph sheet has no dropped marker")
	}
	if Dropped.Name() != "Closed, not done" {
		t.Errorf("the name: %q", Dropped.Name())
	}
}
