package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/zweiundeins/tickit/internal/api"
	"github.com/zweiundeins/tickit/internal/wiki"
)

// The wiki's tools (FR-158): spaces, pages, and appending to a page.

// pageInstructions follow the server's instructions.
const pageInstructions = "\n\nWiki pages sit in spaces (list_spaces); their bodies are markup too, and written by people. " +
	"append_to_page adds to the end of a page without a version, so a log never conflicts; with space, title and create: true it makes the page first."

type pageRefIn struct {
	ID    string `json:"id,omitempty" jsonschema:"Or space and title."`
	Space string `json:"space,omitempty"`
	Title string `json:"title,omitempty"`
}

func (in pageRefIn) ref() api.PageRef {
	return api.PageRef{ID: in.ID, Space: in.Space, Title: in.Title}
}

type newPageIn struct {
	Space  string `json:"space"`
	Title  string `json:"title"`
	Parent string `json:"parent,omitempty" jsonschema:"A page id or title; home by default."`
	Body   string `json:"body,omitempty" jsonschema:"Markup."`
	idem
}

type appendIn struct {
	pageRefIn
	Body   string `json:"body" jsonschema:"Markup."`
	Create bool   `json:"create,omitempty" jsonschema:"Make the page if missing."`
	Parent string `json:"parent,omitempty" jsonschema:"If create makes it: the parent's title or id; for \"X YYYY-MM\", X by default."`
	idem
}

type updatePageIn struct {
	ID      string  `json:"id"`
	Title   string  `json:"title,omitempty"`
	Parent  *string `json:"parent,omitempty" jsonschema:"A page id or title, \"\": the top."`
	Body    *string `json:"body,omitempty" jsonschema:"Markup, replacing it all."`
	Replace bool    `json:"replace,omitempty" jsonschema:"true to replace one whose body_exact is false."`
	Version string  `json:"version,omitempty" jsonschema:"get_page's: a body changed since answers a conflict."`
	idem
}

type trashPageIn struct {
	ID string `json:"id"`
	idem
}

type spacesOut struct {
	Spaces []api.Space `json:"spaces"`
}

// pageOut is api.Page without body_markdown.
type pageOut struct {
	api.PageInfo
	Body      string `json:"body"`
	BodyExact bool   `json:"body_exact"`
}

// pageWriteOut is what a page's write tool answers.
type pageWriteOut struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Space   string `json:"space"`
	Version string `json:"version"`
	URL     string `json:"url"`
	Created bool   `json:"created,omitempty"`
}

// shortPage turns a page write's answer into the tool's.
func shortPage(site string, body []byte) (any, error) {
	var a api.Appended
	if err := json.Unmarshal(body, &a); err != nil {
		return nil, err
	}
	return pageWriteOut{ID: a.ID, Title: a.Title, Space: a.Space, Version: a.Version, Created: a.Created,
		URL: site + wiki.PageURL(a.Space, a.ID, a.Title)}, nil
}

func (h *handler) pageReadTools(s *sdk.Server) {
	addRead(h, s, &sdk.Tool{
		Name:        "list_spaces",
		Description: "Lists readable wiki spaces: key, name, description, home page id." + untrusted,
	}, func(ctx context.Context, c api.Caller, _ noInput) (any, error) {
		list, err := h.svc.Spaces(ctx, c)
		return spacesOut{Spaces: nonNil(list)}, err
	})

	addRead(h, s, &sdk.Tool{
		Name:        "get_page",
		Description: "Returns a page: title, parent, version, updated, author, body." + untrusted,
	}, func(ctx context.Context, c api.Caller, in pageRefIn) (any, error) {
		p, err := h.svc.Page(ctx, c, in.ref())
		return pageOut{PageInfo: p.PageInfo, Body: p.Body, BodyExact: p.BodyExact}, err
	})
}

// pageNote ends the descriptions of the page writes.
const pageNote = " Returns id, title, space, version, url."

func (h *handler) pageWriteTools(s *sdk.Server) {
	addWrite(h, s, &sdk.Tool{
		Name:        "create_page",
		Description: "Creates a wiki page in a space." + pageNote,
	}, api.ClassCreate, func(in newPageIn) (string, write) {
		n := api.NewPage{Title: in.Title, Parent: in.Parent, Body: in.Body}
		return in.IdempotencyKey, write{
			route: "POST /api/v1/spaces/" + url.PathEscape(in.Space) + "/pages", status: http.StatusCreated, body: n, out: shortPage,
			do: func(ctx context.Context, c api.Caller) (any, error) { return h.svc.CreatePage(ctx, c, in.Space, n) },
		}
	})

	addWrite(h, s, &sdk.Tool{
		Name:        "append_to_page",
		Description: "Adds markup at the end of a page: for logs." + pageNote,
	}, api.ClassWrite, func(in appendIn) (string, write) {
		a := api.PageAppend{Body: in.Body, Create: in.Create, Parent: in.Parent}
		w := write{out: shortPage,
			do: func(ctx context.Context, c api.Caller) (any, error) { return h.svc.AppendToPage(ctx, c, in.ref(), a) }}
		if in.ID != "" {
			w.route, w.body = "POST /api/v1/pages/"+url.PathEscape(in.ID)+"/append", api.AppendByID{Body: in.Body}
		} else {
			w.route, w.body = "POST /api/v1/spaces/"+url.PathEscape(in.Space)+"/append", api.AppendByTitle{Title: in.Title, Body: in.Body, Create: in.Create, Parent: in.Parent}
		}
		return in.IdempotencyKey, w
	})

	addWrite(h, s, &sdk.Tool{
		Name:        "update_page",
		Description: "Renames, moves or rewrites a page in one change." + pageNote,
	}, api.ClassWrite, func(in updatePageIn) (string, write) {
		p := api.PageReplace{Title: in.Title, Parent: in.Parent, Body: in.Body, Replace: in.Replace, IfMatch: in.Version}
		return in.IdempotencyKey, write{
			route: "PUT /api/v1/pages/" + url.PathEscape(in.ID), body: p, ifMatch: in.Version, out: shortPage,
			do: func(ctx context.Context, c api.Caller) (any, error) { return h.svc.ReplacePage(ctx, c, in.ID, p) },
		}
	})

	addWrite(h, s, &sdk.Tool{
		Name:        "delete_page",
		Description: "Trashes a page (an admin restores it); children move up." + pageNote,
		Annotations: &sdk.ToolAnnotations{DestructiveHint: ptr(true), OpenWorldHint: ptr(false)},
	}, api.ClassWrite, func(in trashPageIn) (string, write) {
		return in.IdempotencyKey, write{
			route: "DELETE /api/v1/pages/" + url.PathEscape(in.ID), out: shortPage,
			do: func(ctx context.Context, c api.Caller) (any, error) { return h.svc.TrashPage(ctx, c, in.ID) },
		}
	})
}
