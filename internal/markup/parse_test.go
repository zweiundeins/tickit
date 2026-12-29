package markup_test

import (
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/markup"
)

// parsesWithin fails when parsing text in Text mode takes longer than a
// bound far above what a linear parse of it needs.
func parsesWithin(t *testing.T, name, text string) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		markup.ParseMode(text, people{}, markup.Text)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Errorf("%s: parsing %d bytes took more than 3 s", name, len(text))
	}
}

// F1: an indented line trims in place; it does not copy the lines after
// it, so a text of many indented lines allocates in proportion to its size.
func TestParseIndentedLinesLinear(t *testing.T) {
	text := strings.Repeat(" a\n", 8000)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	markup.ParseMode(text, people{}, markup.Text)
	runtime.ReadMemStats(&after)
	if n := after.TotalAlloc - before.TotalAlloc; n > 100<<20 {
		t.Errorf("parsing %d bytes allocated %d MB", len(text), n>>20)
	}
}

// F1: a text past the largest document it could make is refused before
// it is read.
func TestParseRefusesLongText(t *testing.T) {
	if _, err := markup.ParseMode(strings.Repeat("a ", 120000), people{}, markup.Text); err == nil || !strings.Contains(err.Error(), "bytes") {
		t.Errorf("a text of 240,000 bytes: %v", err)
	}
}

// F1: lines that each start a table that fails only at its end are read
// once each, not once per line before them.
func TestParseFailingTablesLinear(t *testing.T) {
	parsesWithin(t, "tables", strings.Repeat("|---|\n", 30000)+"|a|b|")
}

// F5, F19: unmatched openers do not each rescan the rest of the paragraph.
func TestParseUnmatchedOpenersLinear(t *testing.T) {
	for name, unit := range map[string]string{
		"underscores":  "_a ",
		"brackets":     "[a",
		"double":       "[[a",
		"colour":       "[[color:",
		"link no href": "[a](",
		"code":         "_a `",
	} {
		parsesWithin(t, name, strings.Repeat(unit, 190000/len(unit)))
	}
	parsesWithin(t, "underscores and a closer", strings.Repeat("_a ", 63000)+"_ ")
	parsesWithin(t, "adjacent strong", strings.Repeat("**a**", 38000))
}

// The memoised scans read what the plain ones read.
func TestParseInlineUnchanged(t *testing.T) {
	cases := map[string]string{
		"_a [[x _b_ ]] c":              `[{"type":"text","text":"_a [[x _b_ ]] c"}]`,
		"[a [b](https://x.ch) c":       `[{"type":"text","text":"[a "},{"type":"text","marks":[{"type":"link","attrs":{"href":"https://x.ch"}}],"text":"b"},{"type":"text","text":" c"}]`,
		"[[a [[WEB-1]] [b](https://x)": `[{"type":"text","text":"[[a [[WEB-1]] "},{"type":"text","marks":[{"type":"link","attrs":{"href":"https://x"}}],"text":"b"}]`,
		"_a _b_ c_":                    `[{"type":"text","marks":[{"type":"em"}],"text":"a _b"},{"type":"text","text":" c_"}]`,
		"**a****b**":                   `[{"type":"text","marks":[{"type":"strong"}],"text":"ab"}]`,
		"`` a ` b `` and `c`":          `[{"type":"text","marks":[{"type":"code"}],"text":"a ` + "`" + ` b"},{"type":"text","text":" and "},{"type":"text","marks":[{"type":"code"}],"text":"c"}]`,
	}
	for in, want := range cases {
		got, err := markup.ParseMode(in, people{}, markup.Text)
		if err != nil {
			t.Errorf("%q: %v", in, err)
			continue
		}
		want = `{"type":"doc","content":[{"type":"paragraph","content":` + want + `}]}`
		if string(got) != want {
			t.Errorf("%q\n got %s\nwant %s", in, got, want)
		}
	}
}

// F20: quotes and lists nest only so deep; deeper is refused, not a
// stack that grows with every byte.
func TestParseNestingLimit(t *testing.T) {
	for name, text := range map[string]string{
		"quotes": strings.Repeat(">", 5000) + " x",
		"lists":  strings.Repeat("- ", 5000) + "x",
	} {
		if _, err := markup.ParseMode(text, people{}, markup.Text); err == nil || !strings.Contains(err.Error(), "deep") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := markup.ParseMode(strings.Repeat(">", 10)+" x\n\n"+strings.Repeat("- ", 10)+"x", people{}, markup.Text); err != nil {
		t.Errorf("ten levels: %v", err)
	}
}
