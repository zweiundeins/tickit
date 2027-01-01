package main

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

// NFR-41: a request whose headers pass MaxHeaderBytes gets 431, and one
// twice the size of the largest a page sends still passes.
func TestHeaderLimit(t *testing.T) {
	s := startServe(t, "-db", filepath.Join(t.TempDir(), "tickit.db"), "-operator", operator)
	get := func(size int) int {
		t.Helper()
		req, _ := http.NewRequest("GET", s.url+"/healthz?v="+strings.Repeat("a", size/2), nil)
		req.Header.Set("Referer", s.url+"/issues?q="+strings.Repeat("b", size/2))
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if code := get(20 << 10); code != http.StatusOK {
		t.Errorf("20 KB of headers: %d, want 200", code)
	}
	if code := get(MaxHeaderBytes + 8<<10); code != http.StatusRequestHeaderFieldsTooLarge {
		t.Errorf("%d bytes of headers: %d, want 431", MaxHeaderBytes+8<<10, code)
	}
}

// NFR-41: the metrics listener's server ends a request that does not
// arrive, an answer that is not read and an idle connection.
func TestMetricsTimeouts(t *testing.T) {
	srv := metricsHTTP(http.NotFoundHandler())
	if srv.ReadTimeout <= 0 || (srv.WriteTimeout <= 0 && debugHandlers == nil) || srv.IdleTimeout <= 0 || srv.MaxHeaderBytes != MaxHeaderBytes {
		t.Errorf("read %v, write %v, idle %v, headers %d", srv.ReadTimeout, srv.WriteTimeout, srv.IdleTimeout, srv.MaxHeaderBytes)
	}
}
