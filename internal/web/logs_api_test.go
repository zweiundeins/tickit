package web_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/zweiundeins/tickit/internal/web"
	"github.com/zweiundeins/tickit/internal/web/webtest"
)

// NFR-28.1: the JSON API's request lines and a panic's line hold no page
// title and no issue ref.
func TestAPILogsHoldNoContent(t *testing.T) {
	a := startAPIWith(t, webtest.Options{Configure: func(s *web.Server) {
		s.HandleForTest("GET /labels/zqmarkpanic", func(http.ResponseWriter, *http.Request) { panic("a test's panic") })
	}})
	tok := a.token("logs", true)
	a.want(201, nil, "POST", "/api/v1/spaces", tok, `{"key":"LOG","name":"Work log"}`)
	a.want(201, nil, "POST", "/api/v1/spaces/LOG/pages", tok, `{"title":"zqmarktitle notice","body":"text"}`)
	a.want(200, nil, "GET", "/api/v1/spaces/LOG/pages/"+url.PathEscape("zqmarktitle notice"), tok, "")
	a.call("GET", "/api/v1/spaces/LOG/pages/"+url.PathEscape("zqmarkslash a/b"), tok, "")
	a.want(201, nil, "PUT", "/api/v1/projects/WEB/issues/by-ref/zqmarkref:a/b", tok, `{"type":"task","summary":"Checked"}`)
	webtest.Get(t, a.c, a.e.URL+"/labels/zqmarkpanic")

	logs := a.e.Logs()
	if !strings.Contains(logs, "path=/api/v1/spaces/LOG/pages/- ") || !strings.Contains(logs, "path=/api/v1/projects/WEB/issues/by-ref/- ") {
		t.Errorf("the API's requests are not in the log as LogPath writes them:\n%s", logs)
	}
	if !strings.Contains(logs, "msg=panic") {
		t.Fatal("the server logged no panic")
	}
	for _, line := range strings.Split(logs, "\n") {
		if strings.Contains(line, "zqmark") {
			t.Errorf("NFR-28: the log holds content: %s", line)
		}
	}
}
