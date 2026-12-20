package web_test

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/zweiundeins/tickit/internal/api"
	"github.com/zweiundeins/tickit/internal/wiki"
)

// FR-158.5, FR-154.7: every page tool, called through the SDK's client
// with a token made on /account, answers what its JSON route answers: a
// read the same body without body_markdown, a write the short result of
// the page the route then reads, an error the route's error, and an
// idempotency key one answer for both. TestMCPToolsMatchRoutes calls it
// with its own token, so the reads of the issue tools keep their limit.
func matchPageTools(t *testing.T, a *apiEnv, called map[string]bool) {
	tok := a.token("pages", true)
	s := mcpSession(t, a.e.URL+"/mcp", tok)
	a.want(201, nil, "POST", "/api/v1/spaces", tok, `{"key":"LOG","name":"Work log"}`)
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
	_, got = tool("append_to_page", map[string]any{"space": "LOG", "title": "Ops 2026-12", "body": "### 19.12.", "create": true, "parent": "ops", "idempotency_key": "mcp-month"})
	var month api.PageInfo
	read = route(200, "GET", "/api/v1/spaces/LOG/pages/Ops%202026-12", "")
	json.Unmarshal([]byte(read), &month)
	if month.Parent != ops.ID {
		t.Errorf("FR-158.6: append_to_page under a parent: %+v", month)
	}
	sameJSONText(t, "append_to_page under a parent", got, short(read, true))
	replay = route(201, "POST", "/api/v1/spaces/LOG/append", `{"title":"Ops 2026-12","body":"### 19.12.","create":true,"parent":"ops"}`, "Idempotency-Key", "mcp-month")
	sameJSONText(t, "append_to_page under a parent and the route's replay", got, short(replay, true))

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

	// update_page (FR-158.7): a rename, then a body with the version; a
	// stale version is the route's 409.
	_, got = tool("update_page", map[string]any{"id": made.ID, "title": "Web site", "idempotency_key": "mcp-rename"})
	read = route(200, "GET", "/api/v1/pages/"+made.ID, "")
	sameJSONText(t, "update_page's rename and GET", got, short(read, false))
	replay = route(200, "PUT", "/api/v1/pages/"+made.ID, `{"title":"Web site"}`, "Idempotency-Key", "mcp-rename")
	sameJSONText(t, "update_page and the route's replay", got, short(replay, false))
	json.Unmarshal([]byte(read), &page)
	_, got = tool("update_page", map[string]any{"id": made.ID, "body": "# New log", "version": page.Version})
	read = route(200, "GET", "/api/v1/pages/"+made.ID, "")
	sameJSONText(t, "update_page's body and GET", got, short(read, false))
	if json.Unmarshal([]byte(read), &page); page.Title != "Web site" || page.Body != "# New log" {
		t.Errorf("the page after update_page: %+v", page)
	}
	called["update_page"] = true
	res, err := s.CallTool(context.Background(), &sdk.CallToolParams{Name: "update_page", Arguments: map[string]any{"id": made.ID, "title": "Stale", "version": "0"}})
	if err != nil || !res.IsError {
		t.Fatalf("FR-154.5: a stale version: %v %+v", err, res)
	}
	b, _ := json.Marshal(res.StructuredContent)
	sameJSONText(t, "update_page's conflict", string(b), route(409, "PUT", "/api/v1/pages/"+made.ID, `{"title":"Stale"}`, "If-Match", `"0"`))

	// delete_page (FR-158.8): the page as it was, then gone from reads; its
	// key answers the route the kept result.
	_, got = tool("delete_page", map[string]any{"id": ops.ID, "idempotency_key": "mcp-trash"})
	replay = route(200, "DELETE", "/api/v1/pages/"+ops.ID, "", "Idempotency-Key", "mcp-trash")
	sameJSONText(t, "delete_page and the route's replay", got, short(replay, false))
	route(404, "GET", "/api/v1/pages/"+ops.ID, "")
	if month := route(200, "GET", "/api/v1/spaces/LOG/pages/Ops%202026-12", ""); !strings.Contains(month, `"parent":"`) || strings.Contains(month, ops.ID) {
		t.Errorf("FR-94.1: the child of a trashed page: %s", month)
	}

	called["get_page"] = true
	res, err = s.CallTool(context.Background(), &sdk.CallToolParams{Name: "get_page", Arguments: map[string]any{"space": "LOG", "title": "Nowhere"}})
	if err != nil || !res.IsError {
		t.Fatalf("FR-154.5: a missing page: %v %+v", err, res)
	}
	b, _ = json.Marshal(res.StructuredContent)
	_, want := a.call("GET", "/api/v1/spaces/LOG/pages/"+url.PathEscape("Nowhere"), tok, "")
	sameJSONText(t, "get_page of a missing page", string(b), want)
}
