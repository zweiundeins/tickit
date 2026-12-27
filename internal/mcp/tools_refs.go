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
	Replace     bool     `json:"description_replace,omitempty"`
	Assignee    *string  `json:"assignee,omitempty"`
	Parent      *string  `json:"parent,omitempty"`
	Estimate    *float64 `json:"estimate,omitempty"`
	Version     string   `json:"version,omitempty"`
	idem
}

// refTools are FR-157's write tools.
func (h *handler) refTools(s *sdk.Server) {
	addWrite(h, s, &sdk.Tool{
		Name: "upsert_issue",
		Description: "Updates project's issue with ref as update_issue, or creates it (type, summary): a finding kept current. reopen restarts a done one. " +
			"Returns key, summary, status, version, url, created." + untrusted,
		InputSchema: inputSchema[upsertSchema](),
	}, api.ClassWrite, upsertIssue(h))
}

func upsertIssue(h *handler) func(args map[string]json.RawMessage) (string, write) {
	return func(args map[string]json.RawMessage) (string, write) {
		var project, ref, idemKey, version string
		var reopen, replace bool
		json.Unmarshal(args["project"], &project)
		json.Unmarshal(args["ref"], &ref)
		json.Unmarshal(args["idempotency_key"], &idemKey)
		json.Unmarshal(args["reopen"], &reopen)
		json.Unmarshal(args["description_replace"], &replace)
		json.Unmarshal(args["version"], &version)
		in := api.IssueUpsert{Fields: map[string]json.RawMessage{}, Reopen: reopen, DescriptionReplace: replace, IfMatch: version}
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
		if replace {
			body["description_replace"] = true
		}
		segs := strings.Split(strings.TrimSpace(ref), "/")
		for i := range segs {
			segs[i] = url.PathEscape(segs[i])
		}
		return idemKey, write{
			route: "PUT /api/v1/projects/" + url.PathEscape(project) + "/issues/by-ref/" + strings.Join(segs, "/"), body: body, ifMatch: version,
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
