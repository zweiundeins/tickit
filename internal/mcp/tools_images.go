package mcp

import (
	"context"
	"encoding/json"
	"net/http"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/zweiundeins/tickit/internal/api"
)

// upload_image (FR-151.16): a one-time upload URL, so that the image's
// bytes go over curl, never through the model's tool call.

type uploadIn struct {
	Page  string `json:"page,omitempty" jsonschema:"A page id; or issue."`
	Issue string `json:"issue,omitempty" jsonschema:"Its description."`
	Name  string `json:"name" jsonschema:"File path, for curl."`
	Alt   string `json:"alt,omitempty"`
}

func (h *handler) imageTools(s *sdk.Server) {
	t := &sdk.Tool{
		Name:        "upload_image",
		Description: "A one-time URL (10 min) for a PNG, JPEG or WebP up to 5 MB: run its curl line, then add its markup with append_to_page or update_issue.",
		InputSchema: inputSchema[uploadIn](),
		Annotations: &sdk.ToolAnnotations{DestructiveHint: ptr(false), OpenWorldHint: ptr(false)},
	}
	sdk.AddTool(s, t, func(ctx context.Context, req *sdk.CallToolRequest, in uploadIn) (*sdk.CallToolResult, any, error) {
		up := api.ImageUploadIn{Page: in.Page, Issue: in.Issue, Name: in.Name, Alt: in.Alt, Site: siteOf(req)}
		// The answer holds a secret: never kept, so no idempotency key.
		return h.runWrite(ctx, req, api.ClassCreate, "", write{
			route: "POST " + api.UploadPath, status: http.StatusCreated,
			out: func(_ string, body []byte) (any, error) { return json.RawMessage(body), nil },
			do:  func(ctx context.Context, c api.Caller) (any, error) { return h.svc.CreateImageUpload(ctx, c, up) },
		})
	})
}
