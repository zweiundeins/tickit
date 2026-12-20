package api

import (
	"context"
	"net/http"
	"strconv"
)

// The routes of the wiki's spaces and pages (FR-158).

func (h *Handler) registerPages() {
	h.read("GET "+Prefix+"spaces", h.spaces)
	h.read("GET "+Prefix+"spaces/{key}/pages", h.pages)
	h.read("GET "+Prefix+"spaces/{key}/pages/{title}", h.pageByTitle)
	h.read("GET "+Prefix+"pages/{id}", h.page)
	h.write("POST "+Prefix+"spaces", ClassCreate, h.createSpace)
	h.write("POST "+Prefix+"spaces/{key}/pages", ClassCreate, h.createPage)
	h.write("POST "+Prefix+"spaces/{key}/append", ClassWrite, h.appendByTitle)
	h.write("POST "+Prefix+"pages/{id}/append", ClassWrite, h.appendByID)
	h.write("PUT "+Prefix+"pages/{id}", ClassWrite, h.replacePage)
	h.write("DELETE "+Prefix+"pages/{id}", ClassWrite, h.trashPage)
}

func (h *Handler) spaces(w http.ResponseWriter, r *http.Request, c Caller) {
	list, err := h.svc.Spaces(r.Context(), c)
	h.answer(w, struct {
		Spaces []Space `json:"spaces"`
	}{list}, err)
}

func (h *Handler) pages(w http.ResponseWriter, r *http.Request, c Caller) {
	q := PageQuery{Cursor: r.URL.Query().Get("cursor")}
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			h.fail(w, invalid("limit", "The limit is a number from 1 to 100."))
			return
		}
		q.Limit = n
	}
	list, err := h.svc.Pages(r.Context(), c, r.PathValue("key"), q)
	h.answer(w, list, err)
}

func (h *Handler) page(w http.ResponseWriter, r *http.Request, c Caller) {
	h.answerPage(w, r, c, PageRef{ID: r.PathValue("id")})
}

func (h *Handler) pageByTitle(w http.ResponseWriter, r *http.Request, c Caller) {
	h.answerPage(w, r, c, PageRef{Space: r.PathValue("key"), Title: r.PathValue("title")})
}

// answerPage answers a page with its version as the ETag.
func (h *Handler) answerPage(w http.ResponseWriter, r *http.Request, c Caller, ref PageRef) {
	p, err := h.svc.Page(r.Context(), c, ref)
	if err == nil {
		w.Header().Set("ETag", `"`+p.Version+`"`)
	}
	h.answer(w, p, err)
}

func (h *Handler) createSpace(ctx context.Context, r *http.Request, c Caller, body []byte) Reply {
	var in NewSpace
	if err := decode(body, &in); err != nil {
		return ReplyOf(0, nil, err)
	}
	sp, err := h.svc.CreateSpace(ctx, c, in)
	return ReplyOf(http.StatusCreated, sp, err)
}

func (h *Handler) createPage(ctx context.Context, r *http.Request, c Caller, body []byte) Reply {
	var in NewPage
	if err := decode(body, &in); err != nil {
		return ReplyOf(0, nil, err)
	}
	p, err := h.svc.CreatePage(ctx, c, r.PathValue("key"), in)
	return ReplyOf(http.StatusCreated, p, err)
}

// AppendByTitle is the body of POST /api/v1/spaces/{key}/append.
type AppendByTitle struct {
	Title  string `json:"title"`
	Body   string `json:"body"`
	Create bool   `json:"create,omitempty"`
	Parent string `json:"parent,omitempty"`
}

func (h *Handler) appendByTitle(ctx context.Context, r *http.Request, c Caller, body []byte) Reply {
	var in AppendByTitle
	if err := decode(body, &in); err != nil {
		return ReplyOf(0, nil, err)
	}
	a, err := h.svc.AppendToPage(ctx, c, PageRef{Space: r.PathValue("key"), Title: in.Title}, PageAppend{Body: in.Body, Create: in.Create, Parent: in.Parent})
	return appendReply(a, err)
}

// AppendByID is the body of POST /api/v1/pages/{id}/append.
type AppendByID struct {
	Body string `json:"body"`
}

func (h *Handler) appendByID(ctx context.Context, r *http.Request, c Caller, body []byte) Reply {
	var in AppendByID
	if err := decode(body, &in); err != nil {
		return ReplyOf(0, nil, err)
	}
	a, err := h.svc.AppendToPage(ctx, c, PageRef{ID: r.PathValue("id")}, PageAppend{Body: in.Body})
	return appendReply(a, err)
}

func appendReply(a Appended, err error) Reply { return ReplyOf(a.ReplyStatus(), a, err) }

// ReplyStatus is an append's status: 201 when it made the page, else 200.
func (a Appended) ReplyStatus() int {
	if a.Created {
		return http.StatusCreated
	}
	return http.StatusOK
}

func (h *Handler) replacePage(ctx context.Context, r *http.Request, c Caller, body []byte) Reply {
	var in PageReplace
	if err := decode(body, &in); err != nil {
		return ReplyOf(0, nil, err)
	}
	in.IfMatch = r.Header.Get("If-Match")
	p, err := h.svc.ReplacePage(ctx, c, r.PathValue("id"), in)
	return ReplyOf(http.StatusOK, p, err)
}

func (h *Handler) trashPage(ctx context.Context, r *http.Request, c Caller, body []byte) Reply {
	p, err := h.svc.TrashPage(ctx, c, r.PathValue("id"))
	return ReplyOf(http.StatusOK, p, err)
}
