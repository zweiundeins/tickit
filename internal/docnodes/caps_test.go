package docnodes

import (
	"strings"
	"testing"
)

// F18: past 3, a toc says the contents are above instead of listing
// every heading again, so the HTML grows with tocs plus headings.
func TestTocCap(t *testing.T) {
	var blocks []string
	for range 500 {
		blocks = append(blocks, `{"type":"heading","attrs":{"level":1}}`, `{"type":"toc"}`)
	}
	d := mustDoc(t, docOf(blocks...))
	html := RenderHTML(d, nil)
	if len(html) > 1<<20 {
		t.Errorf("500 tocs of 500 headings render %d bytes", len(html))
	}
	if n := strings.Count(html, "The contents are listed above"); n != 500-MaxTocs {
		t.Errorf("%d tocs past the cap, want %d", n, 500-MaxTocs)
	}
	if md := Markdown(d, nil); len(md) > 1<<20 {
		t.Errorf("Markdown of 500 tocs of 500 headings is %d bytes", len(md))
	}
	var c BlockCache
	if got := c.Render(d, nil); got != html {
		t.Error("the block cache renders the tocs past the cap otherwise")
	}
}

// F18: heading ids count on from the last suffix of their slug, as the
// search from -2 found them.
func TestOutlineDuplicateIDs(t *testing.T) {
	d := mustDoc(t, docOf(heading(1, "a 3"), heading(1, "a"), heading(1, "a"), heading(1, "a"), heading(1, "A 2"), heading(1, "a")))
	var ids []string
	for _, h := range Outline(d) {
		ids = append(ids, h.ID)
	}
	if got, want := strings.Join(ids, " "), "h-a-3 h-a h-a-2 h-a-4 h-a-2-2 h-a-5"; got != want {
		t.Errorf("ids %s, want %s", got, want)
	}
}
