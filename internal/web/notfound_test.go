package web_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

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

// lith v0.6.4: a HEAD on the stream's route gets the headers and ends, so
// it holds no stream open behind a proxy.
func TestStreamHead(t *testing.T) {
	e := webtest.Start(t)
	c := webtest.Client(t)
	c.Timeout = 5 * time.Second
	if code, _ := webtest.Get(t, c, e.URL+"/"); code != http.StatusOK {
		t.Fatalf("GET /: %d", code)
	}
	res, err := c.Head(e.URL + "/stream?tab=h1&v=home")
	if err != nil {
		t.Fatalf("HEAD /stream: %v", err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "text/event-stream" {
		t.Errorf("HEAD /stream: %d, %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	if n := e.Hub.Stats().Streams; n != 0 {
		t.Errorf("%d streams open after a HEAD", n)
	}
}
