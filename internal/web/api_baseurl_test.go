package web_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/web/webtest"
	"github.com/zweiundeins/tickit/internal/wiki"
)

// FR-151.15: with a base URL, the URLs MCP's tools answer and the OpenAPI
// description's server start with it, whatever host the request named;
// without one, they take the request's host and the description names no
// server.
func TestBaseURL(t *testing.T) {
	for _, c := range []struct {
		name, base string
	}{
		{"without", ""},
		{"with a host", "http://intranet:7106"},
		{"with a path", "https://tickit.example/tracker"},
	} {
		t.Run(c.name, func(t *testing.T) {
			a := startAPIWith(t, webtest.Options{BaseURL: c.base})
			site := c.base
			if site == "" {
				site = a.e.URL
			}
			space := tracker.NewID()
			a.e.Do(t, wiki.CreateSpace{By: a.by(), ID: space, Home: tracker.NewID(), Key: "LOG", Name: "Work log"})
			s := mcpSession(t, a.e.URL+"/mcp", a.token("agent", true))
			call := func(name string, args map[string]any) map[string]any {
				t.Helper()
				res, err := s.CallTool(context.Background(), &sdk.CallToolParams{Name: name, Arguments: args})
				if err != nil || res.IsError {
					t.Fatalf("%s: %v %+v", name, err, res)
				}
				b, _ := json.Marshal(res.StructuredContent)
				var out map[string]any
				json.Unmarshal(b, &out)
				return out
			}
			for _, r := range []struct {
				tool string
				args map[string]any
				want string
			}{
				{"move_issue", map[string]any{"key": "WEB-1", "status": "In Progress"}, site + "/WEB-1"},
				{"add_comment", map[string]any{"key": "WEB-1", "body": "Started"}, site + "/WEB-1"},
				{"create_project", map[string]any{"key": "OPS", "name": "Operations"}, site + "/projects/OPS"},
			} {
				if got := call(r.tool, r.args)["url"]; got != r.want {
					t.Errorf("%s: url %v, want %s", r.tool, got, r.want)
				}
			}
			page := call("append_to_page", map[string]any{"space": "LOG", "title": "Today", "body": "Done", "create": true})
			if u, _ := page["url"].(string); !strings.HasPrefix(u, site+"/spaces/LOG/pages/") {
				t.Errorf("append_to_page: url %q, want it under %s", u, site)
			}

			var doc struct {
				Servers []struct{ URL string } `json:"servers"`
			}
			_, body := a.call("GET", "/api/v1/openapi.json", "", "")
			if err := json.Unmarshal([]byte(body), &doc); err != nil {
				t.Fatal(err)
			}
			switch {
			case c.base == "" && doc.Servers != nil:
				t.Errorf("without a base URL the description names servers %+v", doc.Servers)
			case c.base != "" && (len(doc.Servers) != 1 || doc.Servers[0].URL != c.base):
				t.Errorf("servers %+v, want %s", doc.Servers, c.base)
			}
		})
	}
}
