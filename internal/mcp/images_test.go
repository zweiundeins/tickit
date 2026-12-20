package mcp

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/api"
)

func init() {
	noPeopleText = append(noPeopleText, "upload_image") // url, curl, expires, id, markup
}

var upload = api.ImageUpload{URL: "https://tickit.example/api/v1/images/uploads?token=x", Method: "PUT", Expires: when.Add(api.UploadTTL),
	Curl: "curl -fsS -T 'shot.png' 'https://tickit.example/api/v1/images/uploads?token=x'", ID: "up-aaaaaaaaaaaaaaaaaaaaaaaaaa", Markup: "![shot](lib:up-aaaaaaaaaaaaaaaaaaaaaaaaaa)"}

func (f *fakeService) CreateImageUpload(_ context.Context, c api.Caller, in api.ImageUploadIn) (api.ImageUpload, error) {
	return upload, f.record("CreateImageUpload", c, in)
}
func (f *fakeService) PutImage(context.Context, string, time.Time, func() ([]byte, error)) (api.UploadedImage, error) {
	panic("MCP never puts an image")
}

// FR-151.16, FR-154.3: upload_image passes its target, name, alt and the
// site to CreateImageUpload, charges a create, keeps nothing and answers
// the upload as the route does.
func TestUploadImageTool(t *testing.T) {
	f := start(t, Options{BaseURL: "https://tickit.example"})
	s := f.client(t, "tk_write")
	before := len(f.guard.classes())
	res := callTool(t, s, "upload_image", map[string]any{"issue": "WEB-2", "name": "shot.png", "alt": "The board"})
	if res.IsError {
		t.Fatalf("isError: %s", structured(t, res))
	}
	c := f.svc.last(t)
	want := api.ImageUploadIn{Issue: "WEB-2", Name: "shot.png", Alt: "The board", Site: "https://tickit.example"}
	if c.Method != "CreateImageUpload" || c.Args[0] != want {
		t.Errorf("called %s %#v", c.Method, c.Args)
	}
	if got := f.guard.classes()[before:]; !slices.Equal(got, []api.Class{api.ClassCreate}) {
		t.Errorf("charged %v", got)
	}
	if len(f.guard.kept) != 0 {
		t.Errorf("kept %v", f.guard.kept)
	}
	sameJSON(t, structured(t, res), upload)
	if res := callTool(t, f.client(t, "tk_read"), "upload_image", map[string]any{"page": "p1", "name": "shot.png"}); !res.IsError {
		t.Error("FR-151.3: upload_image with a read-only token")
	}
}
