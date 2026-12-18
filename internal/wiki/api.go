package wiki

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/zweiundeins/lith/sqlite"
	"github.com/zweiundeins/lith/writer"
	"github.com/zweiundeins/prosemirror-go"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/docnodes"
	"github.com/zweiundeins/tickit/internal/tabs"
)

// What the JSON API and MCP (internal/api, FR-157) need of the wiki
// besides the pages' commands: pages by title, a space's pages a page at a
// time, and appending to a page's document.

// AppendDocument adds the blocks of Doc at the end of a page's document
// (FR-157.4): one commit built on the head in the writer, so it never
// conflicts; open editors receive it as any commit, and their own commits
// on an older version rebase over it. A Member does.
type AppendDocument struct {
	By   tabs.By
	Page string
	Doc  json.RawMessage
}

func (c AppendDocument) Validate() error {
	if err := checkBy(c.By); err != nil {
		return err
	}
	if !ValidID(c.Page) {
		return notFound("page", c.Page)
	}
	return nil
}

func (c AppendDocument) Apply(tx *writer.Tx) error {
	if _, err := current(tx, c.By, c.Page, access.EditIssues); err != nil {
		return err
	}
	_, head, err := DocNow(tx, c.Page)
	if err != nil {
		return err
	}
	next, err := appendBlocks(head, c.Doc)
	if err != nil {
		return err
	}
	return commitWhole(tx, c.By, c.Page, next, "append-"+c.By.Op)
}

// DocNow is a page's document version and head in a command.
func DocNow(tx *writer.Tx, page string) (int64, prosemirror.Doc, error) {
	ds, err := docState(tx, page)
	if err != nil {
		return 0, nil, err
	}
	d, err := pageDocs.StateDoc(tx.Context(), tx, page, ds)
	return ds.Version, d, err
}

// appendBlocks is head with add's blocks after its own; a blank head is
// replaced. The rules of the commit check the result.
func appendBlocks(head prosemirror.Doc, add json.RawMessage) (prosemirror.Doc, error) {
	bad := tabs.Refuse("body", "This is not a page's document.")
	var a struct {
		Content []json.RawMessage `json:"content"`
	}
	if json.Unmarshal(add, &a) != nil {
		return nil, bad
	}
	if len(a.Content) == 0 || docnodes.IsBlank(add) {
		return nil, tabs.Refuse("body", "Write something first.")
	}
	raw := marshalDoc(head)
	if docnodes.IsBlank(raw) {
		raw = add
	} else {
		var h map[string]json.RawMessage
		var hc []json.RawMessage
		if json.Unmarshal(raw, &h) != nil || json.Unmarshal(h["content"], &hc) != nil {
			return nil, bad
		}
		b, err := json.Marshal(append(hc, a.Content...))
		if err != nil {
			return nil, bad
		}
		h["content"] = b
		if raw, err = json.Marshal(h); err != nil {
			return nil, bad
		}
	}
	d, err := docnodes.ParseDoc(raw)
	if err != nil {
		return nil, bad
	}
	return d, nil
}

// PageIDByTitle is the current page of a space with a title, without
// regard to case; another answers access.ErrNotFound.
func PageIDByTitle(ctx context.Context, q sqlite.Querier, space, title string) (string, error) {
	var id string
	err := q.QueryRowContext(ctx, `SELECT p.id FROM page_titles t JOIN pages p ON p.id = t.page_id
		WHERE t.space_id = ? AND t.title_key = ? AND p.state = 'current'`, space, titleKey(strings.TrimSpace(title))).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", notFound("page", title)
	}
	return id, err
}

// Listed is a page as a space's list holds it.
type Listed struct {
	ID, Title, Parent string
	Home              bool
	Updated           time.Time // its last version, rename, move or commit
}

// Listing are a space's current pages by title without case, then id,
// after the page (afterTitle, afterID), at most limit.
func Listing(ctx context.Context, q sqlite.Querier, space, afterTitle, afterID string, limit int) ([]Listed, error) {
	rows, err := q.QueryContext(ctx, `SELECT p.id, p.title, p.parent_id, p.home, max(p.edited_at, coalesce(d.last_at, 0))
		FROM pages p LEFT JOIN page_doc d ON d.page_id = p.id
		WHERE p.space_id = ? AND p.state = 'current' AND (p.search > ? OR p.search = ? AND p.id > ?)
		ORDER BY p.search, p.id LIMIT ?`, space, afterTitle, afterTitle, afterID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Listed
	for rows.Next() {
		var l Listed
		var at int64
		if err := rows.Scan(&l.ID, &l.Title, &l.Parent, &l.Home, &at); err != nil {
			return nil, err
		}
		l.Updated = time.UnixMilli(at)
		out = append(out, l)
	}
	return out, rows.Err()
}

// ListingKey is a title as Listing orders it.
func ListingKey(title string) string { return strings.ToLower(title) }
