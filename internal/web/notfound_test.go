package web_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/zweiundeins/tickit/internal/web/webtest"
)

// lith v0.6.4: the 404 page is as long for a long address as for a short
// one, and repeats neither, not even in its login link.
func TestNotFoundKeepsNoPath(t *testing.T) {
	e := webtest.Start(t)
	c := webtest.Client(t)
	short, a := webtest.Get(t, c, e.URL+"/nowhere")
	long, b := webtest.Get(t, c, e.URL+"/"+strings.Repeat("nowhere", 2000))
	if short != http.StatusNotFound || long != http.StatusNotFound {
		t.Fatalf("answers %d and %d, want 404", short, long)
	}
	if strings.Contains(a, "nowhere") || strings.Contains(b, "nowhere") || len(b) > len(a)+200 {
		t.Errorf("404 pages of %d and %d bytes repeat the address", len(a), len(b))
	}
}
