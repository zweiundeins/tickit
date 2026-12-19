package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/zweiundeins/tickit/internal/api"
)

// upsertSchema describes upsert_issue's input (FR-157.4); the handler
// reads it as a map, as update_issue's, so that null clears a field.
type upsertSchema struct {
	Project     string   `json:"project"`
	Ref         string   `json:"ref" jsonschema:"Such as ops-check:nats."`
	Type        string   `json:"type,omitempty"`
	Summary     string   `json:"summary,omitempty"`
	Description *string  `json:"description,omitempty" jsonschema:"Markup."`
	Priority    string   `json:"priority,omitempty"`
	Labels      []string `json:"labels,omitempty"`
	Due         *string  `json:"due,omitempty"`
	Session     *string  `json:"session,omitempty"`
	Reopen      bool     `json:"reopen,omitempty"`
	idem
}

// refTools are FR-157's write tools.
func (h *handler) refTools(s *sdk.Server) {
	addWrite(h, s, &sdk.Tool{
		Name: "upsert_issue",
		Description: "Changes the fields given of the issue with ref in project, as update_issue, or creates it (type, summary): a finding kept current. reopen restarts a done one. " +
			"Returns key, summary, status, version, url, created." + untrusted,
		InputSchema: inputSchema[upsertSchema](),
	}, api.ClassWrite, upsertIssue(h))
}

func upsertIssue(h *handler) func(args map[string]json.RawMessage) (string, write) {
	return func(args map[string]json.RawMessage) (string, write) {
		var project, ref, idemKey string
		var reopen bool
		json.Unmarshal(args["project"], &project)
		json.Unmarshal(args["ref"], &ref)
		json.Unmarshal(args["idempotency_key"], &idemKey)
		json.Unmarshal(args["reopen"], &reopen)
		in := api.IssueUpsert{Fields: map[string]json.RawMessage{}, Reopen: reopen}
		body := map[string]any{}
		for _, f := range api.PatchFields {
			if v, ok := args[f]; ok && f != "ref" {
				in.Fields[f] = v
				body[f] = v
			}
		}
		if reopen {
			body["reopen"] = true
		}
		segs := strings.Split(strings.TrimSpace(ref), "/")
		for i := range segs {
			segs[i] = url.PathEscape(segs[i])
		}
		return idemKey, write{
			route: "PUT /api/v1/projects/" + url.PathEscape(project) + "/issues/by-ref/" + strings.Join(segs, "/"), body: body,
			out: shortIssue, created: true,
			do: func(ctx context.Context, c api.Caller) (any, error) {
				i, created, err := h.svc.UpsertIssue(ctx, c, project, ref, in)
				if err != nil {
					return nil, err
				}
				if created {
					return withStatus{http.StatusCreated, i}, nil
				}
				return i, nil
			},
		}
	}
}
