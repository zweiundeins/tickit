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
