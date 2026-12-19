package web

import (
	"fmt"
	"io/fs"
	"math"
	"strings"
	"testing"

	"github.com/zweiundeins/tickit/internal/ui"
)

// FR-160.1, FR-160.2: the manifest's and the theme-color's colours are
// the themes' --tk-bg, as hex.
func TestAppColours(t *testing.T) {
	b, err := fs.ReadFile(staticFiles, "static/css/tokens.css")
	if err != nil {
		t.Fatal(err)
	}
	vars := map[string]string{}
	for _, m := range declaration.FindAllStringSubmatch(string(b), -1) {
		if _, seen := vars[m[1]]; !seen {
			vars[m[1]] = strings.TrimSpace(m[2])
		}
	}
	for want, side := range map[string]int{ui.AppBackgroundLight: 0, ui.AppBackground: 1} {
		c := resolver{vars: vars, side: side}.color(t, "--tk-bg")
		hex := fmt.Sprintf("#%02x%02x%02x", int(math.Round(c[0]*255)), int(math.Round(c[1]*255)), int(math.Round(c[2]*255)))
		if hex != want {
			t.Errorf("--tk-bg of side %d is %s, the app's colour %s", side, hex, want)
		}
	}
}
