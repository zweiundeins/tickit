package web_test

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/zweiundeins/tickit/internal/web"
	"github.com/zweiundeins/tickit/internal/web/webtest"
)

// A page whose handler panics answers 500 with tickit's error page: the
// shell, a short message, a link home and the request's id, which the
// log's line of the panic names; a request from a page's script gets the
// bare status.
func TestPanicPage(t *testing.T) {
	e := webtest.StartWith(t, webtest.Options{Configure: func(s *web.Server) {
		s.HandleForTest("GET /test/panic", func(http.ResponseWriter, *http.Request) { panic("a test's panic") })
	}})
	c := webtest.Client(t)
	code, body := webtest.Get(t, c, e.URL+"/test/panic")
	if code != http.StatusInternalServerError {
		t.Fatalf("status %d", code)
	}
	m := regexp.MustCompile(`Request <code>([0-9a-f]{12})</code>`).FindStringSubmatch(body)
	for _, want := range []string{`<h1 class="tk-empty__title" id="error-title">Something went wrong</h1>`, `href="/"`, `id="stream"`, `class="tk-header`} {
		if !strings.Contains(body, want) {
			t.Errorf("the error page lacks %q", want)
		}
	}
	if m == nil {
		t.Fatal("the error page shows no request id")
	}
	logs := e.Logs()
	if !regexp.MustCompile(`msg=panic .*panic="a test's panic".*request=` + m[1]).MatchString(logs) {
		t.Errorf("the log's line of the panic does not name request %s:\n%s", m[1], logs)
	}

	req, _ := http.NewRequest("GET", e.URL+"/test/panic", nil)
	req.Header.Set("Sec-Fetch-Dest", "empty")
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusInternalServerError || strings.HasPrefix(res.Header.Get("Content-Type"), "text/html") {
		t.Errorf("a fetch's panic: %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
}
