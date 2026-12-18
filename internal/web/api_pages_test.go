package web_test

import (
	"context"
	"encoding/json"
	"net/url"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/zweiundeins/tickit/internal/api"
	"github.com/zweiundeins/tickit/internal/wiki"
)

// pageTools are the wiki's tools, which TestMCPPageToolsMatchRoutes
// compares.
var pageTools = []string{"list_spaces", "get_page", "create_page", "append_to_page"}

// FR-157.5, FR-154.7: every page tool, called through the SDK's client
// with a token made on /account, answers what its JSON route answers: a
// read the same body without body_markdown, a write the short result of
// the page the route then reads, an error the route's error, and an
// idempotency key one answer for both.
func TestMCPPageToolsMatchRoutes(t *testing.T) {
	a := startAPI(t)
	tok := a.token("agent", true)
	s := mcpSession(t, a.e.URL+"/mcp", tok)
	a.want(201, nil, "POST", "/api/v1/spaces", tok, `{"key":"LOG","name":"Work log"}`)
	called := map[string]bool{}
	tool := func(name string, args map[string]any) (*sdk.CallToolResult, string) {
		t.Helper()
		called[name] = true
		res, err := s.CallTool(context.Background(), &sdk.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		b, _ := json.Marshal(res.StructuredContent)
		if res.IsError {
			t.Fatalf("%s: an error: %s", name, b)
		}
		return res, string(b)
	}
	route := func(status int, method, path, body string, header ...string) string {
		t.Helper()
		var v json.RawMessage
		a.want(status, &v, method, path, tok, body, header...)
		return string(v)
	}
	// short is a page write's answer of the page its route answers.
	short := func(body string, created bool) string {
		t.Helper()
		var p api.Appended
		if err := json.Unmarshal([]byte(body), &p); err != nil {
			t.Fatal(err)
		}
		m := map[string]any{"id": p.ID, "title": p.Title, "space": p.Space, "version": p.Version, "url": a.e.URL + wiki.PageURL(p.Space, p.ID, p.Title)}
		if created {
			m["created"] = true
		}
		b, _ := json.Marshal(m)
		return string(b)
	}

	_, got := tool("create_page", map[string]any{"space": "LOG", "title": "Website", "body": "# Log", "idempotency_key": "mcp-page"})
	var made struct{ ID string }
	json.Unmarshal([]byte(got), &made)
	read := route(200, "GET", "/api/v1/pages/"+made.ID, "")
	sameJSONText(t, "create_page and GET", got, short(read, false))
	replay := route(201, "POST", "/api/v1/spaces/LOG/pages", `{"title":"Website","body":"# Log"}`, "Idempotency-Key", "mcp-page")
	sameJSONText(t, "create_page and the route's replay", got, short(replay, false))

	_, got = tool("append_to_page", map[string]any{"id": made.ID, "body": "## Monday"})
	sameJSONText(t, "append_to_page by id and GET", got, short(route(200, "GET", "/api/v1/pages/"+made.ID, ""), false))
	_, got = tool("append_to_page", map[string]any{"space": "log", "title": "Ops", "body": "## Monday", "create": true, "idempotency_key": "mcp-log"})
	var ops struct{ ID string }
	json.Unmarshal([]byte(got), &ops)
	sameJSONText(t, "append_to_page that made the page", got, short(route(200, "GET", "/api/v1/pages/"+ops.ID, ""), true))
	replay = route(201, "POST", "/api/v1/spaces/log/append", `{"title":"Ops","body":"## Monday","create":true}`, "Idempotency-Key", "mcp-log")
	sameJSONText(t, "append_to_page and the route's replay", got, short(replay, true))

	reads := []struct {
		name string
		args map[string]any
		path string
	}{
		{"list_spaces", map[string]any{}, "/api/v1/spaces"},
		{"get_page", map[string]any{"id": made.ID}, "/api/v1/pages/" + made.ID},
		{"get_page", map[string]any{"space": "LOG", "title": "website"}, "/api/v1/spaces/LOG/pages/website"},
	}
	for _, r := range reads {
		_, got := tool(r.name, r.args)
		sameJSONText(t, r.name, got, markupOnly(t, route(200, "GET", r.path, "")))
	}
	var page api.Page
	json.Unmarshal([]byte(route(200, "GET", "/api/v1/pages/"+made.ID, "")), &page)
	if page.Body != "# Log\n\n## Monday" {
		t.Errorf("the page after create_page and append_to_page: %q", page.Body)
	}

	res, err := s.CallTool(context.Background(), &sdk.CallToolParams{Name: "get_page", Arguments: map[string]any{"space": "LOG", "title": "Nowhere"}})
	if err != nil || !res.IsError {
		t.Fatalf("FR-154.5: a missing page: %v %+v", err, res)
	}
	b, _ := json.Marshal(res.StructuredContent)
	_, want := a.call("GET", "/api/v1/spaces/LOG/pages/"+url.PathEscape("Nowhere"), tok, "")
	sameJSONText(t, "get_page of a missing page", string(b), want)
	for _, name := range pageTools {
		if !called[name] {
			t.Errorf("FR-154.7: the tool %s is not compared", name)
		}
	}
}
