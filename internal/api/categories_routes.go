package api

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
)

// The routes of the projects' categories (FR-159.4).

func (h *Handler) registerCategories() {
	h.read("GET "+Prefix+"categories", h.categories)
	h.write("POST "+Prefix+"categories", ClassCreate, h.createCategory)
	h.write("PATCH "+Prefix+"projects/{key}", ClassWrite, h.updateProject)
}

func (h *Handler) categories(w http.ResponseWriter, r *http.Request, c Caller) {
	list, err := h.svc.Categories(r.Context(), c)
	h.answer(w, struct {
		Categories []Category `json:"categories"`
	}{list}, err)
}

func (h *Handler) createCategory(ctx context.Context, r *http.Request, c Caller, body []byte) Reply {
	var in NewCategory
	if err := decode(body, &in); err != nil {
		return ReplyOf(0, nil, err)
	}
	cat, err := h.svc.CreateCategory(ctx, c, in)
	return ReplyOf(http.StatusCreated, cat, err)
}

func (h *Handler) updateProject(ctx context.Context, r *http.Request, c Caller, body []byte) Reply {
	var fields map[string]json.RawMessage
	if err := decode(body, &fields); err != nil || fields == nil {
		return ReplyOf(0, nil, invalid("", "The body is a JSON object of the fields to change."))
	}
	for k := range fields {
		if !slices.Contains(ProjectPatchFields, k) {
			return ReplyOf(0, nil, invalid(k, "There is no field "+k+" to change."))
		}
	}
	p, err := h.svc.UpdateProject(ctx, c, r.PathValue("key"), ProjectPatch{Fields: fields})
	return ReplyOf(http.StatusOK, p, err)
}
