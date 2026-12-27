package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/zweiundeins/lith/sqlite"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/docnodes"
	"github.com/zweiundeins/tickit/internal/images"
	"github.com/zweiundeins/tickit/internal/markup"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tracker"
)

// Documents as the API gives and takes them (FR-151.4, FR-151.5): markup
// (markup.Write and markup.Parse) for a client to edit and send back,
// and Markdown to show. Page links write as [[page:SPACE/Title]], which
// Resolver reads back; a page the person may not read stays its id.

// Resolver answers what a person's markup names while the API parses it,
// in a read transaction or a command's: issues by key, people by id, pages
// as "SPACE/Title" in a space actor may read, images of the library and
// uploads. Unknown ones stay text in markup.Text and markup.Comment.
func Resolver(ctx context.Context, q sqlite.Querier, actor people.Person) markup.Resolver {
	return &textResolver{ctx: ctx, q: q, me: actor}
}

type textResolver struct {
	ctx context.Context
	q   sqlite.Querier
	me  people.Person
	err error // the first lookup that failed, which is no "not found" (K6)
}

// failed records a lookup's error and reports whether there was one.
func (r *textResolver) failed(err error) bool {
	if err != nil && r.err == nil {
		r.err = err
	}
	return err != nil
}

func (r *textResolver) Issue(key string) bool {
	ref, err := tracker.RefByKey(r.ctx, r.q, key)
	return !r.failed(err) && ref != nil
}

func (r *textResolver) Person(id string) (string, bool) {
	if !people.ValidID(id) {
		return "", false
	}
	p, err := people.Get(r.ctx, r.q, id)
	if r.failed(err) || p.Kind == people.Deleted {
		return "", false
	}
	return p.Name, true
}

func (r *textResolver) Page(ref string) (string, bool) {
	space, title, ok := strings.Cut(ref, "/")
	if !ok || space == "" || title == "" {
		return "", false
	}
	var id, spaceID string
	err := r.q.QueryRowContext(r.ctx, `SELECT p.id, p.space_id FROM spaces s JOIN page_titles t ON t.space_id = s.id
		JOIN pages p ON p.id = t.page_id WHERE s.key = ? AND t.title_key = ? AND p.state = 'current'`,
		strings.ToUpper(space), strings.ToLower(title)).Scan(&id, &spaceID)
	if errors.Is(err, sql.ErrNoRows) || r.failed(err) {
		return "", false
	}
	if ok, err := access.Can(r.ctx, r.q, r.me, access.Read, access.SpaceScope(spaceID)); r.failed(err) || !ok {
		return "", false
	}
	return id, true
}

func (r *textResolver) Image(id string) bool {
	if images.InLibrary(id) {
		return true
	}
	ok, err := images.Exists(r.ctx, r.q, id)
	return !r.failed(err) && ok
}

// pageRef names a linked page as Resolver reads it back: "SPACE/Title",
// for a current page in a space the person may read.
func (r *textResolver) pageRef(id string) (string, bool) {
	title, key, ok := r.page(id)
	if !ok {
		return "", false
	}
	return key + "/" + title, true
}

// page is a current page's title and its space's key, when the person
// may read its space.
func (r *textResolver) page(id string) (title, spaceKey string, ok bool) {
	var spaceID string
	err := r.q.QueryRowContext(r.ctx, `SELECT p.title, s.key, s.id FROM pages p JOIN spaces s ON s.id = p.space_id
		WHERE p.id = ? AND p.state = 'current'`, id).Scan(&title, &spaceKey, &spaceID)
	if errors.Is(err, sql.ErrNoRows) || r.failed(err) {
		return "", "", false
	}
	if can, err := access.Can(r.ctx, r.q, r.me, access.Read, access.SpaceScope(spaceID)); r.failed(err) || !can {
		return "", "", false
	}
	return title, spaceKey, true
}

// docResolver is what Markdown shows of a document's references: an
// issue of a project the person may not read is its key alone.
type docResolver struct {
	*textResolver
	can    map[string]bool
	people map[string]people.Person
}

func (r *reader) docs() *docResolver {
	return &docResolver{textResolver: &textResolver{ctx: r.ctx, q: r.q, me: r.me}, can: r.can, people: map[string]people.Person{}}
}

func (r *docResolver) Issue(key string) (docnodes.Chip, bool) {
	ref, err := tracker.RefByKey(r.ctx, r.q, key)
	if err != nil || ref == nil {
		return docnodes.Chip{}, false
	}
	now := docnodes.KeyNow(key, ref.Key)
	if !r.can[ref.ProjectID] {
		return docnodes.Chip{Restricted: true}, true
	}
	return docnodes.Chip{Summary: ref.Summary, Status: ref.StatusName, Category: string(ref.Category), Type: string(ref.Type), Done: ref.Category == tracker.Done, Deleted: ref.Deleted, Key: now}, true
}

func (r *docResolver) Person(id string) (string, bool) {
	if p, ok := r.people[id]; ok {
		return p.Name, true
	}
	p, err := people.Get(r.ctx, r.q, id)
	if err != nil {
		return "", false
	}
	r.people[id] = p
	return p.Name, true
}

func (r *docResolver) Page(id string) (string, bool) {
	title, _, ok := r.page(id)
	return title, ok
}

// text is a stored document as markup, as Markdown, and whether markup
// reads back as the same document (FR-151.4, description_exact).
type text struct {
	Markup   string
	Markdown string
	Exact    bool
}

// render is a stored document as text; nil or blank is "".
func (r *docResolver) render(raw json.RawMessage) (text, error) {
	if len(raw) == 0 || string(raw) == "null" || docnodes.IsBlank(raw) {
		return text{Exact: true}, nil
	}
	d, err := docnodes.ParseDoc(raw)
	if err != nil {
		return text{}, err
	}
	stored := docnodes.Marshal(d)
	m, err := markup.Write(stored, r.pageRef)
	if err != nil {
		return text{}, err
	}
	t := text{Markup: m, Markdown: docnodes.Markdown(d, r), Exact: markupExact(r.ctx, r.q, r.me, stored)}
	return t, nil
}

// description is an issue's description as it is now (the head of its
// co-edited document, docs/editor.md), and that document's version; an
// issue from before descriptions were documents has the one its row
// holds, at version 0.
func (r *reader) description(d tracker.Detail) (json.RawMessage, int64, error) {
	h, err := tracker.DescriptionHead(r.ctx, r.q, d.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return d.Description, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	return docnodes.Marshal(h.Doc), h.Version, nil
}
