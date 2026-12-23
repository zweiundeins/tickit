package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/tabs"
	"github.com/zweiundeins/tickit/internal/tracker"
)

// WorkflowService adds a status to an existing project's workflow
// (FR-157.10), as the workflow settings do.
type WorkflowService interface {
	// AddStatus is POST /api/v1/projects/{key}/statuses: created is false
	// when the workflow had a status of that name, which it answers.
	AddStatus(ctx context.Context, c Caller, key string, in StatusIn) (st Status, created bool, err error)
}

// StatusIn is a status to add: Column names a board column by id or name
// to put it in; without it, it gets a column of its own.
type StatusIn struct {
	Name      string `json:"name"`
	Category  string `json:"category"`
	Attention bool   `json:"attention,omitempty"`
	Dropped   bool   `json:"dropped,omitempty"`
	Column    string `json:"column,omitempty"`
}

var _ WorkflowService = (*Svc)(nil)

func (h *Handler) registerStatuses() {
	h.write("POST "+Prefix+"projects/{key}/statuses", ClassWrite, h.addStatus)
}

func (h *Handler) addStatus(ctx context.Context, r *http.Request, c Caller, body []byte) Reply {
	var in StatusIn
	if err := decode(body, &in); err != nil {
		return ReplyOf(0, nil, err)
	}
	st, created, err := h.svc.AddStatus(ctx, c, r.PathValue("key"), in)
	code := http.StatusOK
	if created {
		code = http.StatusCreated
	}
	return ReplyOf(code, st, err)
}

// AddStatus runs the settings' Add status with the token's person's right
// to configure the project, in one command with its flags and its column.
func (s *Svc) AddStatus(ctx context.Context, c Caller, key string, in StatusIn) (Status, bool, error) {
	if err := canWrite(c); err != nil {
		return Status{}, false, err
	}
	var id string
	created := false
	_, err := s.do(ctx, func(tx *writer.Tx) ([]byte, error) {
		p, err := tracker.ProjectByKey(tx.Context(), tx, key)
		if err != nil {
			return nil, err
		}
		if err := access.Require(tx, c.Token.Person, access.Configure, access.ProjectScope(p.ID)); err != nil {
			return nil, err
		}
		ws, err := tracker.Statuses(tx.Context(), tx, p.ID)
		if err != nil {
			return nil, err
		}
		for _, st := range ws {
			if strings.EqualFold(st.Name, strings.TrimSpace(in.Name)) {
				id = st.ID
				return nil, nil
			}
		}
		cmd := tracker.AddStatus{By: callerBy(c), Project: p.ID, Name: in.Name, Category: tracker.Category(strings.ToLower(strings.TrimSpace(in.Category))),
			Attention: in.Attention, Dropped: in.Dropped}
		if in.Column != "" {
			if cmd.Column, err = columnID(tx, p.ID, in.Column); err != nil {
				return nil, err
			}
		}
		if err := cmd.Validate(); err != nil {
			return nil, err
		}
		res, err := cmd.ApplyResult(tx)
		if err != nil {
			return nil, err
		}
		var m map[string]string
		if err := json.Unmarshal(res, &m); err != nil {
			return nil, err
		}
		id, created = m["id"], true
		return res, nil
	})
	if err != nil {
		var e *Error
		if errors.As(err, &e) && e.Status == http.StatusNotFound {
			return Status{}, false, notFound("The project " + key)
		}
		return Status{}, false, err
	}
	p, err := tracker.ProjectByKey(ctx, s.db.R, key)
	if err != nil {
		return Status{}, false, apiError(err, "The project "+key)
	}
	ws, err := tracker.Statuses(ctx, s.db.R, p.ID)
	if err != nil {
		return Status{}, false, err
	}
	for _, st := range ws {
		if st.ID == id {
			return statusOf(st.Status), created, nil
		}
	}
	return Status{}, false, notFound("The status")
}

// columnID resolves a board column by id or name in any case.
func columnID(tx *writer.Tx, project, ref string) (string, error) {
	cols, err := tracker.BoardColumns(tx.Context(), tx, project)
	if err != nil {
		return "", err
	}
	ref = strings.TrimSpace(ref)
	for _, col := range cols {
		if col.ID == ref || strings.EqualFold(col.Name, ref) {
			return col.ID, nil
		}
	}
	return "", tabs.Refuse("column", "The board has no such column.")
}

// statusOf is a workflow's status as the API shows it.
func statusOf(st tracker.Status) Status {
	return Status{ID: st.ID, Name: st.Name, Category: string(st.Category), Attention: st.Attention, Dropped: st.IsDropped()}
}
