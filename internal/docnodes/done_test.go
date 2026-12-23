package docnodes

import (
	"strings"
	"testing"
)

// FR-11.4: a chip of a done issue marks its key, and a cache renders the
// block again when only that changes.
func TestDoneChip(t *testing.T) {
	d := mustDoc(t, inPara(`{"type":"issue_chip","attrs":{"key":"WEB-12"}}`))
	r := StaticResolver{Issues: map[string]Chip{"WEB-12": {Summary: "Fix", Status: "Shipped", Category: "attention", Type: "bug"}}}
	var c BlockCache
	if got := c.Render(d, r); strings.Contains(got, "data-done") {
		t.Errorf("an open issue's key is marked: %s", got)
	}
	r.Issues = map[string]Chip{"WEB-12": {Summary: "Fix", Status: "Shipped", Category: "attention", Type: "bug", Done: true}}
	if got := c.Render(d, r); !strings.Contains(got, `<span class="issue-chip__key" data-done>WEB-12</span>`) {
		t.Errorf("a done issue's key is not marked: %s", got)
	}
	r.Issues = map[string]Chip{"WEB-12": {Deleted: true, Done: true}}
	if got := RenderHTML(d, r); strings.Contains(got, "data-done") {
		t.Errorf("a deleted issue's key is marked: %s", got)
	}
}
