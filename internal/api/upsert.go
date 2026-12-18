package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/tracker"
)

// Work tracking for agents (FR-157): a new project's workflow and an
// issue found and changed by its external reference.

// newWorkflow is the workflow a create names, nil for the default; the
// tracker checks it (tracker.NewWorkflow).
func newWorkflow(in NewProject) (*tracker.Workflow, error) {
	if len(in.Statuses) == 0 {
		if strings.TrimSpace(in.Start) != "" {
			return nil, writeRefused("start", "Name the statuses of the workflow the start is one of.")
		}
		return nil, nil
	}
	w := &tracker.Workflow{Start: in.Start}
	for _, st := range in.Statuses {
		w.Statuses = append(w.Statuses, tracker.Status{ID: st.ID, Name: st.Name, Category: tracker.Category(strings.ToLower(strings.TrimSpace(st.Category))), Attention: st.Attention})
	}
	return w, nil
}

// UpsertIssue is PUT /api/v1/projects/{key}/issues/by-ref/{ref}
// (FR-157.4): in one command, it creates the issue with the body's fields
// and the ref when no issue of the project holds it, else changes the
// fields the body gives as a PATCH does, and with Reopen moves an issue of
// the Done category to the workflow's start. If-Match guards a change; a
// create with it is a conflict, since no issue has that version.
func (s *Writes) UpsertIssue(ctx context.Context, c Caller, project, ref string, in IssueUpsert) (Issue, bool, error) {
	if err := canWrite(c); err != nil {
		return Issue{}, false, err
	}
	ref, ok := tracker.NormalizeRef(ref)
	if !ok {
		return Issue{}, false, writeRefused(tracker.FieldRef, "A ref has 1 to 100 letters, digits and the characters : . _ / -.")
	}
	fields := map[string]json.RawMessage{}
	for k, v := range in.Fields {
		if k == tracker.FieldRef || !slices.Contains(PatchFields, k) {
			return Issue{}, false, writeInvalid(k, "There is no field "+k+".")
		}
		if !bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			fields[k] = v
		}
	}
	var nw NewIssue
	if b, err := json.Marshal(fields); err != nil {
		return Issue{}, false, err
	} else if err := decode(b, &nw); err != nil {
		return Issue{}, false, err
	}
	nw.Project, nw.Ref = project, ref
	create, err := s.prepareCreate(ctx, c, nw)
	if err != nil {
		return Issue{}, false, err
	}
	patch, err := s.preparePatch(ctx, c, IssuePatch{Fields: in.Fields, DescriptionReplace: in.DescriptionReplace, IfMatch: in.IfMatch})
	if err != nil {
		return Issue{}, false, err
	}
	var key string
	created := false
	_, err = s.do(ctx, func(tx *writer.Tx) ([]byte, error) {
		p, err := tracker.ProjectByKey(tx.Context(), tx, project)
		if err != nil {
			return nil, err
		}
		if ok, err := access.Can(tx.Context(), tx, c.Token.Person, access.Read, access.ProjectScope(p.ID)); err != nil || !ok {
			return nil, cmpErr(err, access.ErrNotFound)
		}
		i, err := tracker.IssueByRef(tx.Context(), tx, p.ID, ref)
		switch {
		case errors.Is(err, access.ErrNotFound) && strings.TrimSpace(in.IfMatch) != "":
			return nil, &Error{Status: http.StatusConflict, Code: CodeConflict, Fields: []string{tracker.FieldRef},
				Message: "No issue of " + p.Key + " holds the ref " + ref + ": send it without If-Match to create one."}
		case errors.Is(err, access.ErrNotFound):
			res, err := create.apply(tx, p.ID)
			if err != nil {
				return nil, err
			}
			var m map[string]string
			if err := json.Unmarshal(res, &m); err != nil {
				return nil, err
			}
			key, created = m["key"], true
			return nil, nil
		case err != nil:
			return nil, err
		}
		key = i.Key
		if in.Reopen && i.Category == tracker.Done {
			wf, err := tracker.ProjectWorkflow(tx.Context(), tx, p.ID)
			if err != nil {
				return nil, err
			}
			patch.cmd.Edits = append(slices.Clone(patch.cmd.Edits), tracker.FieldEdit{Field: tracker.FieldStatus, Text: wf.Start})
		}
		return nil, patch.apply(tx, i.ID)
	})
	if err != nil {
		if key != "" && !created {
			err = s.withIssue(ctx, c, key, err)
		}
		return Issue{}, false, err
	}
	is, err := s.Load(ctx, c, key)
	return is, created, err
}

// cmpErr is err, or other when err is nil.
func cmpErr(err, other error) error {
	if err != nil {
		return err
	}
	return other
}

func (h *Handler) upsertIssue(ctx context.Context, r *http.Request, c Caller, body []byte) Reply {
	var raw map[string]json.RawMessage
	if err := decode(body, &raw); err != nil || raw == nil {
		return ReplyOf(0, nil, invalid("", "The body is a JSON object of the issue's fields."))
	}
	key := r.PathValue("key")
	in := IssueUpsert{Fields: map[string]json.RawMessage{}, IfMatch: r.Header.Get("If-Match")}
	for k, v := range raw {
		switch {
		case k == "reopen" || k == "description_replace":
			var b bool
			if err := json.Unmarshal(v, &b); err != nil {
				return ReplyOf(0, nil, invalid(k, k+" is true or false."))
			}
			in.Reopen = in.Reopen || k == "reopen" && b
			in.DescriptionReplace = in.DescriptionReplace || k == "description_replace" && b
		case k == "project":
			var p string
			if json.Unmarshal(v, &p) != nil || !strings.EqualFold(strings.TrimSpace(p), key) {
				return ReplyOf(0, nil, invalid(k, "The project is the path's, "+key+"."))
			}
		case k != tracker.FieldRef && slices.Contains(PatchFields, k):
			in.Fields[k] = v
		default:
			return ReplyOf(0, nil, invalid(k, "There is no field "+k+"."))
		}
	}
	i, created, err := h.svc.UpsertIssue(ctx, c, key, r.PathValue("ref"), in)
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	return ReplyOf(status, i, err)
}
