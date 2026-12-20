package web_test

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/zweiundeins/tickit/internal/api"
)

// FR-151.16, FR-154.7: upload_image answers the upload URL as its route
// does; the URL takes the bytes without a bearer token, and the markup it
// answers goes into a page with append_to_page and into a description
// with update_issue, whose reads then show the image.
func matchImageTools(t *testing.T, a *apiEnv, called map[string]bool) {
	tok := a.token("images", true)
	s := mcpSession(t, a.e.URL+"/mcp", tok)
	a.want(201, nil, "POST", "/api/v1/spaces", tok, `{"key":"SHOT","name":"Screens"}`)
	var page api.PageInfo
	a.want(201, &page, "POST", "/api/v1/spaces/SHOT/pages", tok, `{"title":"Shots 2026-12","body":"### 20.12."}`)
	tool := func(name string, args map[string]any) string {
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
		return string(b)
	}
	img := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	img.Set(3, 3, color.NRGBA{200, 10, 10, 255})
	var shot bytes.Buffer
	png.Encode(&shot, img)
	put := func(u api.ImageUpload) api.UploadedImage {
		t.Helper()
		req, _ := http.NewRequest("PUT", u.URL, bytes.NewReader(shot.Bytes())) // as curl -T sends it, no bearer
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var up api.UploadedImage
		if res.StatusCode != 201 || json.NewDecoder(res.Body).Decode(&up) != nil || up.Markup != u.Markup {
			t.Fatalf("PUT: %d %+v", res.StatusCode, up)
		}
		return up
	}

	var u api.ImageUpload
	json.Unmarshal([]byte(tool("upload_image", map[string]any{"page": page.ID, "name": "board.png", "alt": "The board"})), &u)
	if !strings.HasPrefix(u.URL, a.e.URL+api.UploadPath+"?token=") || u.Markup != "![The board](lib:"+u.ID+")" || !strings.Contains(u.Curl, "-T 'board.png'") {
		t.Fatalf("upload_image: %+v", u)
	}
	put(u)
	tool("append_to_page", map[string]any{"id": page.ID, "body": u.Markup})
	var got struct{ Body string }
	json.Unmarshal([]byte(tool("get_page", map[string]any{"id": page.ID})), &got)
	if got.Body != "### 20.12.\n\n"+u.Markup {
		t.Errorf("get_page after the upload: %q", got.Body)
	}
	if res, _ := http.Get(a.e.URL + "/img/lib/" + u.ID); res == nil || res.StatusCode == 404 {
		t.Error("the uploaded image is not served")
	}

	json.Unmarshal([]byte(tool("upload_image", map[string]any{"issue": "WEB-2", "name": "/tmp/shots/dialog.png"})), &u)
	if u.Markup != "![dialog](lib:"+u.ID+")" {
		t.Fatalf("upload_image into an issue: %+v", u)
	}
	put(u)
	tool("update_issue", map[string]any{"key": "WEB-2", "description": "Some text\n\n" + u.Markup})
	var is struct{ Description string }
	json.Unmarshal([]byte(tool("get_issue", map[string]any{"key": "WEB-2"})), &is)
	if is.Description != "Some text\n\n"+u.Markup {
		t.Errorf("get_issue after the upload: %q", is.Description)
	}
	// The route's answer is the tool's, with a URL of its own.
	var r api.ImageUpload
	a.want(201, &r, "POST", api.UploadPath, tok, `{"issue":"WEB-2","name":"/tmp/shots/dialog.png"}`)
	if r.URL == u.URL || r.Curl == u.Curl || !strings.HasPrefix(r.Markup, "![dialog](lib:") {
		t.Errorf("the route: %+v", r)
	}
}
