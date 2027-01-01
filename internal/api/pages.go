package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/zweiundeins/lith/sqlite"
	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/docnodes"
	"github.com/zweiundeins/tickit/internal/markup"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tabs"
	"github.com/zweiundeins/tickit/internal/wiki"
)

// The wiki's spaces and pages through the API (FR-158): reads as the
// token's person may read them, writes through the wiki's commands as the
// pages' actions run them, without a tab.

// PageService is the wiki's part of the Service.
type PageService interface {
	Spaces(ctx context.Context, c Caller) ([]Space, error)
	Pages(ctx context.Context, c Caller, space string, q PageQuery) (PageList, error)
	Page(ctx context.Context, c Caller, ref PageRef) (Page, error)

	CreateSpace(ctx context.Context, c Caller, in NewSpace) (Space, error)
	CreatePage(ctx context.Context, c Caller, space string, in NewPage) (PageInfo, error)
	AppendToPage(ctx context.Context, c Caller, ref PageRef, in PageAppend) (Appended, error)
	ReplacePage(ctx context.Context, c Caller, id string, in PageReplace) (PageInfo, error)
	TrashPage(ctx context.Context, c Caller, id string) (PageInfo, error)
}

type Space struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Home        string `json:"home"` // the home page's id
	Archived    bool   `json:"archived,omitempty"`
}

// PageQuery pages a space's list.
type PageQuery struct {
	Limit  int // DefaultPages when 0, at most MaxPages
	Cursor string
}

type PageList struct {
	Pages []PageSummary `json:"pages"`
	Next  string        `json:"next,omitempty"`
}

type PageSummary struct {
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	Parent  string    `json:"parent,omitempty"`
	Home    bool      `json:"home,omitempty"`
	Updated time.Time `json:"updated"`
}

// PageRef names a page by its id, or by its space's key and its title.
type PageRef struct {
	ID    string
	Space string
	Title string
}

// PageInfo is a page without its body: what a write answers.
type PageInfo struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Space  string `json:"space"`
	Parent string `json:"parent,omitempty"`
	// Version is the document's version and the ETag.
	Version string    `json:"version"`
	Updated time.Time `json:"updated"`
	Author  *Person   `json:"author,omitempty"` // who created it
}

type Page struct {
	PageInfo
	Body         string `json:"body"`          // markup
	BodyMarkdown string `json:"body_markdown"` // for display
	BodyExact    bool   `json:"body_exact"`
}

// Appended is an append's answer: Created when it made the page.
type Appended struct {
	PageInfo
	Created bool `json:"created,omitempty"`
}

type NewSpace struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"` // plain text
}

type NewPage struct {
	Title  string `json:"title"`
	Parent string `json:"parent,omitempty"` // a page's id or title; the space's home when empty
	Body   string `json:"body,omitempty"`   // markup
}

type PageAppend struct {
	Body string `json:"body"` // markup
	// Create makes the page, under Parent or the space's home, when no
	// page of PageRef's space has its title; a month page "<name>
	// YYYY-MM" without Parent goes under the page "<name>" if there is one.
	Create bool `json:"create,omitempty"`
	// Parent is a page of the space by its id or title; only a page
	// Create makes goes under it.
	Parent string `json:"parent,omitempty"`
}

// PageReplace is a PUT's body: a new title, a new body, a new parent,
// or any of them together.
type PageReplace struct {
	Title string `json:"title,omitempty"`
	// Parent is a page of the space by its id or title, or "" for the
	// top of the space; nil keeps the page where it is.
	Parent  *string `json:"parent,omitempty"`
	Body    *string `json:"body,omitempty"` // markup; nil keeps the document
	Replace bool    `json:"replace,omitempty"`
	IfMatch string  `json:"-"`
}

// Page sizes of a space's list.
const (
	DefaultPages = 50
	MaxPages     = 100
)

var _ PageService = (*Svc)(nil)

// The reads.

func (s *Svc) Spaces(ctx context.Context, c Caller) ([]Space, error) {
	return view(ctx, s, func(tx *sql.Tx) ([]Space, error) {
		all, err := wiki.Spaces(ctx, tx)
		if err != nil {
			return nil, err
		}
		out := []Space{}
		for _, sp := range all {
			ok, err := access.Can(ctx, tx, c.Token.Person, access.Read, access.SpaceScope(sp.ID))
			switch {
			case errors.Is(err, access.ErrNotFound):
			case err != nil:
				return nil, err
			case ok:
				out = append(out, spaceOf(sp))
			}
		}
		return out, nil
	})
}

func spaceOf(sp wiki.Space) Space {
	return Space{Key: sp.Key, Name: sp.Name, Description: sp.Description, Home: sp.Home, Archived: sp.Archived}
}

// readableSpace is a space by key that actor may read; another is not
// found.
func readableSpace(ctx context.Context, q sqlite.Querier, actor people.Person, key string) (wiki.Space, error) {
	key = strings.TrimSpace(key)
	nf := notFound("The space " + key)
	if _, ok := wiki.NormalizeSpaceKey(key); !ok {
		return wiki.Space{}, nf
	}
	sp, err := wiki.SpaceByKey(ctx, q, key)
	switch {
	case errors.Is(err, access.ErrNotFound):
		return sp, nf
	case err != nil:
		return sp, err
	}
	ok, err := access.Can(ctx, q, actor, access.Read, access.SpaceScope(sp.ID))
	switch {
	case errors.Is(err, access.ErrNotFound) || err == nil && !ok:
		return sp, nf
	case err != nil:
		return sp, err
	}
	return sp, nil
}

// resolvePage is the id of the current page ref names, in a space actor
// may read; another is not found.
func resolvePage(ctx context.Context, q sqlite.Querier, actor people.Person, ref PageRef) (string, error) {
	if ref.ID != "" {
		nf := notFound("The page " + ref.ID)
		p, err := wiki.PageByID(ctx, q, ref.ID)
		switch {
		case errors.Is(err, access.ErrNotFound):
			return "", nf
		case err != nil:
			return "", err
		case p.State != wiki.Current:
			return "", nf
		}
		ok, err := access.Can(ctx, q, actor, access.Read, access.SpaceScope(p.Space))
		if err != nil && !errors.Is(err, access.ErrNotFound) {
			return "", err
		}
		if !ok {
			return "", nf
		}
		return p.ID, nil
	}
	if strings.TrimSpace(ref.Space) == "" || strings.TrimSpace(ref.Title) == "" {
		return "", invalid("page", "Name the page by its id, or by its space's key and its title.")
	}
	sp, err := readableSpace(ctx, q, actor, ref.Space)
	if err != nil {
		return "", err
	}
	id, err := wiki.PageIDByTitle(ctx, q, sp.ID, ref.Title)
	if errors.Is(err, access.ErrNotFound) {
		return "", notFound("The page " + strings.TrimSpace(ref.Title))
	}
	return id, err
}

func (s *Svc) Pages(ctx context.Context, c Caller, space string, in PageQuery) (PageList, error) {
	limit := in.Limit
	switch {
	case limit == 0:
		limit = DefaultPages
	case limit < 0:
		return PageList{}, invalid("limit", "The limit is a number from 1 to 100.")
	case limit > MaxPages:
		limit = MaxPages
	}
	return view(ctx, s, func(tx *sql.Tx) (PageList, error) {
		sp, err := readableSpace(ctx, tx, c.Token.Person, space)
		if err != nil {
			return PageList{}, err
		}
		bound := "pages." + sp.ID
		var after [2]string
		if in.Cursor != "" {
			v, err := decodeListCursor(in.Cursor, bound, 2)
			if err != nil {
				return PageList{}, err
			}
			a, ok1 := v[0].(string)
			b, ok2 := v[1].(string)
			if !ok1 || !ok2 {
				return PageList{}, refused("cursor", "The cursor belongs to another list; start again without it.")
			}
			after = [2]string{a, b}
		}
		list, err := wiki.Listing(ctx, tx, sp.ID, after[0], after[1], limit+1)
		if err != nil {
			return PageList{}, err
		}
		out := PageList{Pages: []PageSummary{}}
		if len(list) > limit {
			list = list[:limit]
			last := list[limit-1]
			out.Next = encodeListCursor(bound, []any{wiki.ListingKey(last.Title), last.ID})
		}
		for _, l := range list {
			out.Pages = append(out.Pages, PageSummary{ID: l.ID, Title: l.Title, Parent: l.Parent, Home: l.Home, Updated: l.Updated.UTC()})
		}
		return out, nil
	})
}

func (s *Svc) Page(ctx context.Context, c Caller, ref PageRef) (Page, error) {
	return view(ctx, s, func(tx *sql.Tx) (Page, error) {
		id, err := resolvePage(ctx, tx, c.Token.Person, ref)
		if err != nil {
			return Page{}, err
		}
		info, head, err := pageInfo(ctx, tx, id)
		if err != nil {
			return Page{}, err
		}
		r, err := s.reader(ctx, tx, c)
		if err != nil {
			return Page{}, err
		}
		t, err := r.docs().render(docnodes.Marshal(head.Doc))
		if err != nil {
			return Page{}, err
		}
		return Page{PageInfo: info, Body: t.Markup, BodyMarkdown: t.Markdown, BodyExact: t.Exact}, nil
	})
}

// pageInfo is a current page as the API names it, and its head document.
func pageInfo(ctx context.Context, q sqlite.Querier, id string) (PageInfo, wiki.Head, error) {
	p, err := wiki.PageByID(ctx, q, id)
	if err != nil {
		return PageInfo{}, wiki.Head{}, err
	}
	head, err := wiki.HeadOf(ctx, q, id)
	if err != nil {
		return PageInfo{}, head, err
	}
	who, err := people.Lookup(ctx, q, p.CreatedBy)
	if err != nil {
		return PageInfo{}, head, err
	}
	updated := p.EditedAt
	if at := time.UnixMilli(head.LastAt); at.After(updated) {
		updated = at
	}
	return PageInfo{ID: p.ID, Title: p.Title, Space: p.SpaceKey, Parent: p.Parent, Version: strconv.FormatInt(head.Version, 10),
		Updated: updated.UTC(), Author: personPtr(who, p.CreatedBy)}, head, nil
}

// infoOf reads a page after a write.
func (s *Svc) infoOf(ctx context.Context, id string) (PageInfo, error) {
	return view(ctx, s, func(tx *sql.Tx) (PageInfo, error) {
		info, _, err := pageInfo(ctx, tx, id)
		return info, err
	})
}

// The writes.

// CreateSpace is POST /api/v1/spaces: the page's Create space (FR-76),
// open, its creator its Admin.
func (s *Svc) CreateSpace(ctx context.Context, c Caller, in NewSpace) (Space, error) {
	if err := canWrite(c); err != nil {
		return Space{}, err
	}
	res, err := s.do(ctx, func(tx *writer.Tx) ([]byte, error) {
		cmd := wiki.CreateSpace{By: callerBy(c), Key: in.Key, Name: in.Name, Description: in.Description, Open: true}
		if err := cmd.Validate(); err != nil {
			return nil, err
		}
		return cmd.ApplyResult(tx)
	})
	if err != nil {
		return Space{}, err
	}
	var m map[string]string
	if err := json.Unmarshal(res, &m); err != nil {
		return Space{}, err
	}
	return view(ctx, s, func(tx *sql.Tx) (Space, error) {
		sp, err := wiki.SpaceByID(ctx, tx, m["id"])
		return spaceOf(sp), err
	})
}

// CreatePage is POST /api/v1/spaces/{key}/pages: the page's Create page
// (FR-81), under the space's home unless in names a parent.
func (s *Svc) CreatePage(ctx context.Context, c Caller, space string, in NewPage) (PageInfo, error) {
	if err := canWrite(c); err != nil {
		return PageInfo{}, err
	}
	doc, err := s.parse(ctx, c.Token.Person, in.Body, markup.Text, "body")
	if err != nil {
		return PageInfo{}, err
	}
	by := callerBy(c)
	res, err := s.do(ctx, func(tx *writer.Tx) ([]byte, error) {
		sp, err := readableSpace(tx.Context(), tx, by.Actor, space)
		if err != nil {
			return nil, err
		}
		return createPage(tx, by, sp, in.Title, in.Parent, doc)
	})
	if err != nil {
		return PageInfo{}, err
	}
	var m map[string]string
	if err := json.Unmarshal(res, &m); err != nil {
		return PageInfo{}, err
	}
	return s.infoOf(ctx, m["id"])
}

// createPage runs wiki.CreatePage in sp, under the page parent names
// or its home.
func createPage(tx *writer.Tx, by tabs.By, sp wiki.Space, title, parent string, doc json.RawMessage) ([]byte, error) {
	if parent = strings.TrimSpace(parent); parent == "" {
		parent = sp.Home
	} else {
		id, err := pageParent(tx.Context(), tx, sp, parent)
		if err != nil {
			return nil, err
		}
		if id == "" {
			return nil, writeRefused("parent", "The parent page is not in this space.")
		}
		parent = id
	}
	cmd := wiki.CreatePage{By: by, Space: sp.ID, Parent: parent, Title: title, Doc: doc}
	if err := cmd.Validate(); err != nil {
		return nil, err
	}
	return cmd.ApplyResult(tx)
}

// pageParent is the id of the current page of sp that parent names by
// its id or by its title without case; "" when none does.
func pageParent(ctx context.Context, q sqlite.Querier, sp wiki.Space, parent string) (string, error) {
	if wiki.ValidID(parent) {
		p, err := wiki.PageByID(ctx, q, parent)
		switch {
		case err == nil && p.State == wiki.Current && p.Space == sp.ID:
			return p.ID, nil
		case err != nil && !errors.Is(err, access.ErrNotFound):
			return "", err
		}
	}
	id, err := wiki.PageIDByTitle(ctx, q, sp.ID, parent)
	if errors.Is(err, access.ErrNotFound) {
		return "", nil
	}
	return id, err
}

// AppendToPage is POST /api/v1/pages/{id}/append and POST
// /api/v1/spaces/{key}/append: the body's blocks at the end of the page's
// document, as one commit on its head (wiki.AppendDocument), so appends
// at once never lose each other. With Create, a page ref names by title
// that does not exist is made with the body, in the same command, under
// in.Parent when it names a page of the space (400 when it names none),
// and a month page without it under its name's page (monthParent).
func (s *Svc) AppendToPage(ctx context.Context, c Caller, ref PageRef, in PageAppend) (Appended, error) {
	if err := canWrite(c); err != nil {
		return Appended{}, err
	}
	doc, err := s.parse(ctx, c.Token.Person, in.Body, markup.Text, "body")
	if err != nil {
		return Appended{}, err
	}
	if doc == nil {
		return Appended{}, writeRefused("body", "Write something first.")
	}
	by := callerBy(c)
	var created bool
	res, err := s.do(ctx, func(tx *writer.Tx) ([]byte, error) {
		created = false
		id, err := resolvePage(tx.Context(), tx, by.Actor, ref)
		var nf *Error
		if errors.As(err, &nf) && nf.Code == CodeNotFound && in.Create && ref.ID == "" {
			sp, err := readableSpace(tx.Context(), tx, by.Actor, ref.Space)
			if err != nil {
				return nil, err
			}
			parent := strings.TrimSpace(in.Parent)
			if parent != "" {
				if parent, err = pageParent(tx.Context(), tx, sp, parent); err != nil {
					return nil, err
				}
				if parent == "" {
					return nil, writeInvalid("parent", "No page of this space has that title or id.")
				}
			} else if parent, err = monthParent(tx.Context(), tx, sp, ref.Title); err != nil {
				return nil, err
			}
			created = true
			return createPage(tx, by, sp, ref.Title, parent, doc)
		}
		if err != nil {
			return nil, err
		}
		cmd := wiki.AppendDocument{By: by, Page: id, Doc: doc}
		if err := cmd.Validate(); err != nil {
			return nil, err
		}
		if err := cmd.Apply(tx); err != nil {
			return nil, err
		}
		return json.Marshal(map[string]string{"id": id})
	})
	if err != nil {
		return Appended{}, err
	}
	var m map[string]string
	if err := json.Unmarshal(res, &m); err != nil {
		return Appended{}, err
	}
	info, err := s.infoOf(ctx, m["id"])
	return Appended{PageInfo: info, Created: created}, err
}

// monthTitle is a month page's title: a name, a space, YYYY-MM.
var monthTitle = regexp.MustCompile(`^(.+) \d{4}-(?:0[1-9]|1[0-2])$`)

// monthParent is the page of sp titled "<name>" for a month page's title
// "<name> YYYY-MM", the parent a created month page takes without one;
// "" for another title or without such a page (FR-158.11).
func monthParent(ctx context.Context, q sqlite.Querier, sp wiki.Space, title string) (string, error) {
	m := monthTitle.FindStringSubmatch(strings.TrimSpace(title))
	if m == nil {
		return "", nil
	}
	id, err := wiki.PageIDByTitle(ctx, q, sp.ID, m[1])
	if errors.Is(err, access.ErrNotFound) {
		return "", nil
	}
	return id, err
}

// ReplacePage is PUT /api/v1/pages/{id}: the title as the page's Rename
// does (wiki.RenamePage), the parent as its Move does (wiki.MovePage,
// within the space, last among the new siblings), and the body in place of the page's document as
// one commit, then a version (wiki.SetDocument), both in one command.
// With If-Match, a document changed since that version answers 409; a
// body body_exact says is not exact is replaced only with Replace.
func (s *Svc) ReplacePage(ctx context.Context, c Caller, id string, in PageReplace) (PageInfo, error) {
	if err := canWrite(c); err != nil {
		return PageInfo{}, err
	}
	seen, err := parsePageIfMatch(in.IfMatch)
	if err != nil {
		return PageInfo{}, err
	}
	if in.Body == nil && in.Title == "" && in.Parent == nil {
		return PageInfo{}, writeInvalid("body", "Send a title, a body, a parent or several.")
	}
	var doc json.RawMessage
	if in.Body != nil {
		if doc, err = s.parse(ctx, c.Token.Person, *in.Body, markup.Text, "body"); err != nil {
			return PageInfo{}, err
		}
	}
	by := callerBy(c)
	_, err = s.do(ctx, func(tx *writer.Tx) ([]byte, error) {
		id, err := resolvePage(tx.Context(), tx, by.Actor, PageRef{ID: id})
		if err != nil {
			return nil, err
		}
		// The right first, as SetDocument checks it, so a reader is told 403 before any 409 or 422.
		if err := wiki.DocEditable(tx, by, id); errors.As(err, new(*access.Denial)) {
			return nil, err
		}
		v, head, err := wiki.DocNow(tx, id)
		if err != nil {
			return nil, err
		}
		if seen >= 0 && v != seen {
			var fields []string
			if in.Title != "" {
				fields = append(fields, "title")
			}
			if in.Parent != nil {
				fields = append(fields, "parent")
			}
			if in.Body != nil {
				fields = append(fields, "body")
			}
			return nil, &Error{Status: http.StatusConflict, Code: CodeConflict, Fields: fields,
				Message: "The page changed since version " + strconv.FormatInt(seen, 10) + ": read it again."}
		}
		if in.Title != "" {
			cmd := wiki.RenamePage{By: by, Page: id, Title: in.Title}
			if err := cmd.Validate(); err != nil {
				return nil, err
			}
			if err := cmd.Apply(tx); err != nil {
				return nil, err
			}
		}
		if in.Parent != nil {
			if err := movePage(tx, by, id, *in.Parent); err != nil {
				return nil, err
			}
		}
		if in.Body == nil {
			return nil, nil
		}
		if !in.Replace && !markupExact(tx.Context(), tx, by.Actor, docnodes.Marshal(head)) {
			return nil, writeRefused("body", "The page holds what tickit's markup cannot say: send \"replace\": true to replace it all the same.")
		}
		cmd := wiki.SetDocument{By: by, Page: id, Doc: doc}
		if err := cmd.Validate(); err != nil {
			return nil, err
		}
		return nil, cmd.Apply(tx)
	})
	if err != nil {
		return PageInfo{}, err
	}
	return s.infoOf(ctx, id)
}

// movePage moves page id under the page of its space parent names, or
// to the top of the space for "", as the page's Move does; a page
// already there stays in its place.
func movePage(tx *writer.Tx, by tabs.By, id, parent string) error {
	p, err := wiki.PageByID(tx.Context(), tx, id)
	if err != nil {
		return err
	}
	to := ""
	if parent = strings.TrimSpace(parent); parent != "" {
		sp, err := wiki.SpaceByID(tx.Context(), tx, p.Space)
		if err != nil {
			return err
		}
		if to, err = pageParent(tx.Context(), tx, sp, parent); err != nil {
			return err
		}
		if to == "" {
			return writeInvalid("parent", "No page of this space has that title or id.")
		}
	}
	if to == p.Parent {
		return nil
	}
	cmd := wiki.MovePage{By: by, Page: id, Parent: to}
	if err := cmd.Validate(); err != nil {
		return err
	}
	return cmd.Apply(tx)
}

// TrashPage is DELETE /api/v1/pages/{id}: the page's Move to trash
// (wiki.TrashPage, FR-94.1), its children moving up to its place; it
// answers the page as it was.
func (s *Svc) TrashPage(ctx context.Context, c Caller, id string) (PageInfo, error) {
	if err := canWrite(c); err != nil {
		return PageInfo{}, err
	}
	by := callerBy(c)
	res, err := s.do(ctx, func(tx *writer.Tx) ([]byte, error) {
		id, err := resolvePage(tx.Context(), tx, by.Actor, PageRef{ID: id})
		if err != nil {
			return nil, err
		}
		info, _, err := pageInfo(tx.Context(), tx, id)
		if err != nil {
			return nil, err
		}
		cmd := wiki.TrashPage{By: by, Page: id}
		if err := cmd.Validate(); err != nil {
			return nil, err
		}
		if err := cmd.Apply(tx); err != nil {
			return nil, err
		}
		return json.Marshal(info)
	})
	if err != nil {
		return PageInfo{}, err
	}
	var info PageInfo
	return info, json.Unmarshal(res, &info)
}

// parsePageIfMatch reads a page's If-Match, its version quoted or bare;
// -1 without one or with "*".
func parsePageIfMatch(h string) (int64, error) {
	h = strings.TrimSpace(h)
	if h == "" || h == "*" {
		return -1, nil
	}
	if len(h) >= 2 && h[0] == '"' && h[len(h)-1] == '"' {
		h = h[1 : len(h)-1]
	}
	n, err := strconv.ParseUint(h, 10, 63)
	if err != nil {
		return 0, writeInvalid("If-Match", `If-Match is the page's ETag as sent, in quotes: "7".`)
	}
	return int64(n), nil
}
