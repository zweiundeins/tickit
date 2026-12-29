package wiki

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/zweiundeins/lith/events"
	"github.com/zweiundeins/lith/sqlite"
	"github.com/zweiundeins/lith/writer"
	"github.com/zweiundeins/prosemirror-go"

	"github.com/zweiundeins/tickit/internal/demo/seed"
	"github.com/zweiundeins/tickit/internal/docnodes"
	"github.com/zweiundeins/tickit/internal/people"
)

// Space is a space as pages show it.
type Space struct {
	ID, Key, Name, Description string
	Home                       string
	Open, Archived             bool
	CreatedBy                  string
	CreatedAt                  time.Time
	Pages                      int // current pages
}

const spaceColumns = `s.id, s.key, s.name, s.description, s.home_id, s.open, s.archived, s.created_by, s.created_at,
	(SELECT count(*) FROM pages p WHERE p.space_id = s.id AND p.state = 'current')`

func scanSpace(r interface{ Scan(...any) error }) (Space, error) {
	var s Space
	var at int64
	err := r.Scan(&s.ID, &s.Key, &s.Name, &s.Description, &s.Home, &s.Open, &s.Archived, &s.CreatedBy, &at, &s.Pages)
	s.CreatedAt = time.UnixMilli(at)
	return s, err
}

// Spaces lists every space by name (FR-75.1).
func Spaces(ctx context.Context, q sqlite.Querier) ([]Space, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+spaceColumns+` FROM spaces s ORDER BY s.archived, s.name COLLATE NOCASE, s.key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Space
	for rows.Next() {
		s, err := scanSpace(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// SpaceByKey reads a space by its key, without regard to case.
func SpaceByKey(ctx context.Context, q sqlite.Querier, key string) (Space, error) {
	s, err := scanSpace(q.QueryRowContext(ctx, `SELECT `+spaceColumns+` FROM spaces s WHERE s.key = ?`, strings.ToUpper(key)))
	if errors.Is(err, sql.ErrNoRows) {
		return s, notFound("space", key)
	}
	return s, err
}

// SpaceByID reads a space.
func SpaceByID(ctx context.Context, q sqlite.Querier, id string) (Space, error) {
	s, err := scanSpace(q.QueryRowContext(ctx, `SELECT `+spaceColumns+` FROM spaces s WHERE s.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return s, notFound("space", id)
	}
	return s, err
}

// SpaceName is a space's name, without the counts of SpaceByID.
func SpaceName(ctx context.Context, q sqlite.Querier, id string) (string, error) {
	var name string
	err := q.QueryRowContext(ctx, `SELECT name FROM spaces WHERE id = ?`, id).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", notFound("space", id)
	}
	return name, err
}

// Page is a page as pages show it.
type Page struct {
	ID, Space, Parent, Rank, Title string
	Home                           bool
	State                          string
	Labels                         []string
	CreatedBy                      string
	CreatedAt                      time.Time
	EditedBy                       string
	EditedAt                       time.Time
	TrashedBy                      string
	TrashedAt                      time.Time
	Version                        int64
	Versions                       int // the number of the newest version
	SpaceKey, SpaceName            string
}

const pageColumns = `p.id, p.space_id, p.parent_id, p.rank, p.title, p.home, p.state, p.labels, p.created_by, p.created_at,
	p.edited_by, p.edited_at, p.trashed_by, coalesce(p.trashed_at, 0), p.version,
	coalesce((SELECT max(number) FROM page_versions v WHERE v.page_id = p.id), 0), s.key, s.name`

const pageFrom = ` FROM pages p JOIN spaces s ON s.id = p.space_id`

func scanPage(r interface{ Scan(...any) error }) (Page, error) {
	var p Page
	var labels string
	var created, edited, trashed int64
	err := r.Scan(&p.ID, &p.Space, &p.Parent, &p.Rank, &p.Title, &p.Home, &p.State, &labels, &p.CreatedBy, &created,
		&p.EditedBy, &edited, &p.TrashedBy, &trashed, &p.Version, &p.Versions, &p.SpaceKey, &p.SpaceName)
	if err != nil {
		return p, err
	}
	json.Unmarshal([]byte(labels), &p.Labels)
	p.CreatedAt, p.EditedAt = time.UnixMilli(created), time.UnixMilli(edited)
	if trashed > 0 {
		p.TrashedAt = time.UnixMilli(trashed)
	}
	return p, nil
}

func pages(ctx context.Context, q sqlite.Querier, where string, args ...any) ([]Page, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+pageColumns+pageFrom+` WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Page
	for rows.Next() {
		p, err := scanPage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// PageByID reads a page, current or trashed; a deleted one answers
// access.ErrNotFound.
func PageByID(ctx context.Context, q sqlite.Querier, id string) (Page, error) {
	if !ValidID(id) {
		return Page{}, notFound("page", id)
	}
	p, err := scanPage(q.QueryRowContext(ctx, `SELECT `+pageColumns+pageFrom+` WHERE p.id = ? AND p.state != 'deleted'`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return p, notFound("page", id)
	}
	return p, err
}

// Node is a page in its space's tree.
type Node struct {
	Page
	Children []*Node
}

// Tree is a space's current pages as a tree, in their order (FR-78).
func Tree(ctx context.Context, q sqlite.Querier, space string) ([]*Node, error) {
	list, err := pages(ctx, q, `p.space_id = ? AND p.state = 'current' ORDER BY p.home DESC, p.rank, p.id`, space)
	if err != nil {
		return nil, err
	}
	byID := map[string]*Node{}
	for _, p := range list {
		byID[p.ID] = &Node{Page: p}
	}
	var roots []*Node
	for _, p := range list {
		n := byID[p.ID]
		if parent, ok := byID[p.Parent]; ok && p.Parent != "" {
			parent.Children = append(parent.Children, n)
		} else {
			roots = append(roots, n)
		}
	}
	return roots, nil
}

// TreeItem is a current page as a space's tree shows it.
type TreeItem struct {
	ID, Parent, Rank, Title string
	Home                    bool
	HasChildren             bool // current pages under it
}

// OpenTree is what a page shows of its space's tree (FR-78.1): the top
// level, and the children of the page's ancestors and of the home page,
// in their order. The other branches are closed: their items say only
// whether they have children.
type OpenTree struct {
	Rev      int64                 // TreeRev
	Path     []string              // the page's ancestors, the top first, and the page when it is current
	Children map[string][]TreeItem // by parent, "" the top level
}

// TreeOf reads what page shows of space's tree, through pages_children:
// the items it shows and no others.
func TreeOf(ctx context.Context, q sqlite.Querier, space, page string) (OpenTree, error) {
	t := OpenTree{Children: map[string][]TreeItem{}}
	var err error
	if t.Rev, err = TreeRev(ctx, q, space); err != nil {
		return t, err
	}
	if page != "" {
		if t.Path, err = strings2(ctx, q, `WITH RECURSIVE up(id, parent, depth) AS (
				SELECT id, parent_id, 0 FROM pages WHERE id = ?1 AND space_id = ?2 AND state = 'current'
				UNION ALL SELECT p.id, p.parent_id, up.depth + 1 FROM pages p JOIN up ON p.id = up.parent
				WHERE up.parent != '' AND up.depth < 64 AND p.state = 'current')
			SELECT id FROM up ORDER BY depth DESC`, page, space); err != nil {
			return t, err
		}
	}
	parents := []string{""}
	if len(t.Path) > 1 {
		parents = append(parents, t.Path[:len(t.Path)-1]...)
	}
	top, err := treeItems(ctx, q, space, parents)
	if err != nil {
		return t, err
	}
	for _, it := range top {
		t.Children[it.Parent] = append(t.Children[it.Parent], it)
	}
	// The home page is open too, wherever the page is.
	for _, it := range t.Children[""] {
		if it.Home && it.HasChildren && !slices.Contains(parents, it.ID) {
			more, err := treeItems(ctx, q, space, []string{it.ID})
			if err != nil {
				return t, err
			}
			t.Children[it.ID] = more
		}
	}
	for parent, items := range t.Children {
		slices.SortFunc(items, func(a, b TreeItem) int {
			if parent == "" && a.Home != b.Home {
				if a.Home {
					return -1
				}
				return 1
			}
			return cmp.Or(cmp.Compare(a.Rank, b.Rank), cmp.Compare(a.ID, b.ID))
		})
	}
	return t, nil
}

// TreeChildren are the current pages under parent in space, in their
// order: a closed branch as a page's tree opens it.
func TreeChildren(ctx context.Context, q sqlite.Querier, space, parent string) ([]TreeItem, error) {
	items, err := treeItems(ctx, q, space, []string{parent})
	slices.SortFunc(items, func(a, b TreeItem) int { return cmp.Or(cmp.Compare(a.Rank, b.Rank), cmp.Compare(a.ID, b.ID)) })
	return items, err
}

// treeSQL reads the current pages under the parents ?2 of space ?1, and
// whether each has any, one probe of pages_children each.
const treeSQL = `SELECT p.id, p.parent_id, p.rank, p.title, p.home,
	EXISTS (SELECT 1 FROM pages c WHERE c.space_id = p.space_id AND c.parent_id = p.id AND c.state = 'current')
	FROM pages p WHERE p.space_id = ?1 AND p.parent_id IN (SELECT value FROM json_each(?2)) AND p.state = 'current'`

func treeItems(ctx context.Context, q sqlite.Querier, space string, parents []string) ([]TreeItem, error) {
	list, _ := json.Marshal(parents)
	rows, err := q.QueryContext(ctx, treeSQL, space, string(list))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TreeItem
	for rows.Next() {
		var it TreeItem
		if err := rows.Scan(&it.ID, &it.Parent, &it.Rank, &it.Title, &it.Home, &it.HasChildren); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// TreeRev changes with every change to a space's tree: a page created,
// renamed, moved, trashed, restored or deleted.
func TreeRev(ctx context.Context, q sqlite.Querier, space string) (int64, error) {
	var rev int64
	err := q.QueryRowContext(ctx, `SELECT rev FROM page_tree_revs WHERE space_id = ?`, space).Scan(&rev)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return rev, err
}

// Ancestors are a page's ancestors, the top first.
func Ancestors(ctx context.Context, q sqlite.Querier, page string) ([]Page, error) {
	var out []Page
	seen := map[string]bool{page: true}
	p, err := PageByID(ctx, q, page)
	if err != nil {
		return nil, err
	}
	for p.Parent != "" && !seen[p.Parent] && len(out) < 64 {
		seen[p.Parent] = true
		if p, err = PageByID(ctx, q, p.Parent); err != nil {
			break
		}
		out = append([]Page{p}, out...)
	}
	return out, nil
}

// Trash lists a space's trashed pages, the latest first (FR-94.2).
func Trash(ctx context.Context, q sqlite.Querier, space string) ([]Page, error) {
	return pages(ctx, q, `p.space_id = ? AND p.state = 'trashed' ORDER BY p.trashed_at DESC`, space)
}

// Labelled lists the current pages with a label (FR-93), by title.
func Labelled(ctx context.Context, q sqlite.Querier, label string) ([]Page, error) {
	return pages(ctx, q, `p.state = 'current' AND p.id IN (SELECT page_id FROM page_labels WHERE label = ?) ORDER BY p.title`, label)
}

// Watching reports whether a person watches a page (FR-95).
func Watching(ctx context.Context, q sqlite.Querier, page, person string) (bool, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT count(*) FROM page_watchers WHERE page_id = ? AND person_id = ?`, page, person).Scan(&n)
	return n > 0, err
}

// SpaceLabels are the labels of a space's pages, by name, for the label
// field's suggestions (FR-93).
func SpaceLabels(ctx context.Context, q sqlite.Querier, space string) ([]string, error) {
	return strings2(ctx, q, `SELECT DISTINCT label FROM page_labels WHERE space_id = ? ORDER BY label LIMIT 200`, space)
}

// Watchers are the people who watch a page, for notifications (FR-114).
func Watchers(ctx context.Context, q sqlite.Querier, page string) ([]string, error) {
	return strings2(ctx, q, `SELECT person_id FROM page_watchers WHERE page_id = ? ORDER BY since`, page)
}

func strings2(ctx context.Context, q sqlite.Querier, query string, args ...any) ([]string, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// VersionInfo is a version in a page's history (FR-87.2).
type VersionInfo struct {
	Number  int
	Upto    int64
	Title   string
	Editors []string
	Message string
	Reason  string
	By      string
	At      time.Time
	Doc     json.RawMessage // Version only
	Hidden  bool            // by a moderator (moderation.go)
}

// A page shows its newest versions and comments in steps of Shown, at
// most MaxShown (FR-87.2, FR-90.2).
const (
	Shown    = 50
	MaxShown = 1000
)

// ClampShown is n as a count of what a page shows: a step of Shown from
// Shown to MaxShown.
func ClampShown(n int) int {
	return min(max(Shown, (n+Shown-1)/Shown*Shown), MaxShown)
}

const versionsSQL = `SELECT number, upto, title, editors, message, reason, created_by, created_at, hidden_at IS NOT NULL
	FROM page_versions WHERE page_id = ?1 AND (?2 OR hidden_at IS NULL) ORDER BY number DESC LIMIT ?3`

// Versions lists a page's newest n versions, the newest first, and
// whether it has older ones; those a moderator hid only with hidden.
func Versions(ctx context.Context, q sqlite.Querier, page string, n int, hidden bool) ([]VersionInfo, bool, error) {
	rows, err := q.QueryContext(ctx, versionsSQL, page, hidden, n+1)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	var out []VersionInfo
	for rows.Next() {
		var v VersionInfo
		var editors string
		var at int64
		if err := rows.Scan(&v.Number, &v.Upto, &v.Title, &editors, &v.Message, &v.Reason, &v.By, &at, &v.Hidden); err != nil {
			return nil, false, err
		}
		json.Unmarshal([]byte(editors), &v.Editors)
		v.At = time.UnixMilli(at)
		out = append(out, v)
	}
	if len(out) > n {
		return out[:n], true, rows.Err()
	}
	return out, false, rows.Err()
}

// Version reads one version with its document.
func Version(ctx context.Context, q sqlite.Querier, page string, number int) (VersionInfo, prosemirror.Doc, error) {
	var v VersionInfo
	var editors, raw string
	var at int64
	err := q.QueryRowContext(ctx, `SELECT number, upto, title, editors, message, reason, created_by, created_at, doc, hidden_at IS NOT NULL
		FROM page_versions WHERE page_id = ? AND number = ?`, page, number).
		Scan(&v.Number, &v.Upto, &v.Title, &editors, &v.Message, &v.Reason, &v.By, &at, &raw, &v.Hidden)
	if errors.Is(err, sql.ErrNoRows) {
		return v, nil, notFound("version", page)
	}
	if err != nil {
		return v, nil, err
	}
	json.Unmarshal([]byte(editors), &v.Editors)
	v.At = time.UnixMilli(at)
	d, err := docnodes.ParseDoc([]byte(raw))
	return v, d, err
}

// Comment is a comment below a page, with its replies (FR-90).
type Comment struct {
	ID, Parent, Author string
	Body               json.RawMessage
	CreatedAt          time.Time
	EditedAt           time.Time
	Deleted, Hidden    bool
	Replies            []Comment
}

// Comments lists a page's newest n threads in the order they came, each
// with its replies, and whether it has older ones; the inline ones are
// InlineComments'.
func Comments(ctx context.Context, q sqlite.Querier, page string, n int) ([]Comment, bool, error) {
	top, err := scanComments(q.QueryContext(ctx, commentsSQL, page, n+1))
	if err != nil {
		return nil, false, err
	}
	more := len(top) > n
	if more {
		top = top[:n]
	}
	slices.Reverse(top)
	ids := make([]string, len(top))
	for i, c := range top {
		ids[i] = c.ID
	}
	list, _ := json.Marshal(ids)
	replies, err := scanComments(q.QueryContext(ctx, repliesSQL, string(list)))
	if err != nil {
		return nil, false, err
	}
	slices.SortFunc(replies, func(a, b Comment) int { return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.ID, b.ID)) })
	at := map[string]int{}
	for i, c := range top {
		at[c.ID] = i
	}
	for _, r := range replies {
		if i, ok := at[r.Parent]; ok {
			top[i].Replies = append(top[i].Replies, r)
		}
	}
	return top, more, nil
}

const commentColumns = `c.id, coalesce(t.parent_id, ''), c.author, coalesce(c.body, ''), c.created_at, coalesce(c.edited_at, 0),
	c.deleted_at IS NOT NULL, c.hidden_at IS NOT NULL`

// commentsSQL reads a page's ?1 threads that are not inline, the newest
// first, ?2 of them, through comments_subject.
const commentsSQL = `SELECT ` + commentColumns + `
	FROM comments c LEFT JOIN page_comment_threads t ON t.comment_id = c.id
	WHERE c.subject_id = ?1 AND c.subject = 'page' AND coalesce(t.parent_id, '') = ''
		AND NOT EXISTS (SELECT 1 FROM page_inline i WHERE i.comment_id = c.id)
	ORDER BY c.created_at DESC, c.id DESC LIMIT ?2`

// repliesSQL reads the replies to the threads ?1.
const repliesSQL = `SELECT ` + commentColumns + `
	FROM page_comment_threads t JOIN comments c ON c.id = t.comment_id
	WHERE t.parent_id IN (SELECT value FROM json_each(?1))`

func scanComments(rows *sql.Rows, err error) ([]Comment, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Comment
	for rows.Next() {
		var c Comment
		var body string
		var created, edited int64
		if err := rows.Scan(&c.ID, &c.Parent, &c.Author, &body, &created, &edited, &c.Deleted, &c.Hidden); err != nil {
			return nil, err
		}
		c.Body, c.CreatedAt = json.RawMessage(body), time.UnixMilli(created)
		if edited > 0 {
			c.EditedAt = time.UnixMilli(edited)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// allComments are a page's comments, inline ones too.
func allComments(ctx context.Context, q sqlite.Querier, page string) ([]Comment, error) {
	rows, err := q.QueryContext(ctx, `SELECT c.id, coalesce(t.parent_id, ''), c.author, coalesce(c.body, ''), c.created_at, coalesce(c.edited_at, 0),
		c.deleted_at IS NOT NULL, c.hidden_at IS NOT NULL
		FROM comments c LEFT JOIN page_comment_threads t ON t.comment_id = c.id
		WHERE c.subject = 'page' AND c.subject_id = ? ORDER BY c.created_at, c.id`, page)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var top []Comment
	var replies []Comment
	for rows.Next() {
		var c Comment
		var body string
		var created, edited int64
		if err := rows.Scan(&c.ID, &c.Parent, &c.Author, &body, &created, &edited, &c.Deleted, &c.Hidden); err != nil {
			return nil, err
		}
		c.Body, c.CreatedAt = json.RawMessage(body), time.UnixMilli(created)
		if edited > 0 {
			c.EditedAt = time.UnixMilli(edited)
		}
		if c.Parent == "" {
			top = append(top, c)
		} else {
			replies = append(replies, c)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, r := range replies {
		for i := range top {
			if top[i].ID == r.Parent {
				top[i].Replies = append(top[i].Replies, r)
			}
		}
	}
	return top, nil
}

// PageRef is another page as a list names it.
type PageRef struct {
	ID, Title, SpaceKey, SpaceName string
}

// URL is the page's address.
func (p PageRef) URL() string { return PageURL(p.SpaceKey, p.ID, p.Title) }

func pageRefs(ctx context.Context, q sqlite.Querier, query string, args ...any) ([]PageRef, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PageRef
	for rows.Next() {
		var p PageRef
		if err := rows.Scan(&p.ID, &p.Title, &p.SpaceKey, &p.SpaceName); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

const refSelect = `SELECT p.id, p.title, s.key, s.name FROM pages p JOIN spaces s ON s.id = p.space_id `

// PagesMentioning lists the current pages whose head document holds a
// chip of the issue key, by space and title (FR-101). The issue page
// lists them, and watches IssueTopic, which the wiki touches when a
// page's chips of the issue come or go, or the page's title or state
// changes. Old keys of a moved issue count too: pass each of them.
func PagesMentioning(ctx context.Context, q sqlite.Querier, issueKey string) ([]PageRef, error) {
	return pageRefs(ctx, q, refSelect+`WHERE p.state = 'current' AND p.id IN (SELECT page_id FROM page_chips WHERE key = ?)
		ORDER BY s.name, p.title`, strings.ToUpper(issueKey))
}

// LinkedFrom lists the current pages whose head document links to page
// (FR-103.2).
func LinkedFrom(ctx context.Context, q sqlite.Querier, page string) ([]PageRef, error) {
	return pageRefs(ctx, q, refSelect+`WHERE p.state = 'current' AND p.id IN (SELECT page_id FROM page_links WHERE target_id = ?)
		ORDER BY s.name, p.title`, page)
}

// SearchPages finds current pages whose title holds the text, without
// regard to case, the titles that start with it first (FR-103.1): for
// the link dialog. The search area indexes bodies (FR-57).
func SearchPages(ctx context.Context, q sqlite.Querier, text string, limit int) ([]PageRef, error) {
	t := strings.ToLower(strings.TrimSpace(text))
	return pageRefs(ctx, q, refSelect+`WHERE p.state = 'current' AND instr(p.search, ?) > 0
		ORDER BY instr(p.search, ?) != 1, p.title COLLATE NOCASE LIMIT ?`, t, t, limit)
}

// LinkedIssues are the issue keys the page's head document shows as
// chips (FR-80.1).
func LinkedIssues(ctx context.Context, q sqlite.Querier, page string) ([]string, error) {
	return strings2(ctx, q, `SELECT key FROM page_chips WHERE page_id = ? ORDER BY key`, page)
}

// Resolve is what a document's chips, mentions and page links show now
// (docs/editor.md): the issues by key from the tracker's tables, people's
// names, pages' titles. An issue of a project for which can is false
// resolves as restricted, its key alone.
func Resolve(ctx context.Context, q sqlite.Querier, refs docnodes.Refs, can func(project string) bool) (docnodes.StaticResolver, error) {
	r := docnodes.StaticResolver{Issues: map[string]docnodes.Chip{}, People: map[string]string{}, Pages: map[string]string{}}
	for _, k := range refs.Issues {
		var c docnodes.Chip
		var deleted bool
		var project, now string
		err := q.QueryRowContext(ctx, `SELECT i.summary, coalesce(s.name, i.status), CASE WHEN coalesce(s.attention, 0) THEN 'attention' WHEN coalesce(s.dropped, 0) AND i.status_category = 'done' THEN 'dropped' ELSE i.status_category END, i.status_category = 'done', i.type, i.deleted_at IS NOT NULL OR i.hidden_at IS NOT NULL, i.project_id, i.key
			FROM issue_keys k JOIN issues i ON i.id = k.issue_id LEFT JOIN statuses s ON s.project_id = i.project_id AND s.id = i.status
			WHERE k.key = ?`, k).Scan(&c.Summary, &c.Status, &c.Category, &c.Done, &c.Type, &deleted, &project, &now)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			continue
		case err != nil:
			return r, err
		}
		now = docnodes.KeyNow(k, now)
		if !can(project) {
			r.Issues[k] = docnodes.Chip{Restricted: true}
			continue
		}
		c.Key = now
		c.Deleted = deleted
		if c.Category == "inprogress" { // the tracker's name; documents say "progress"
			c.Category = "progress"
		}
		r.Issues[k] = c
	}
	if len(refs.People) > 0 {
		found, err := people.Lookup(ctx, q, refs.People...)
		if err != nil {
			return r, err
		}
		for id, p := range found { // an erased account: DeletedName (NFR-27.1)
			r.People[id] = p.Name
		}
	}
	if len(refs.Images) > 0 {
		hidden, err := HiddenImages(ctx, q, refs.Images...)
		if err != nil {
			return r, err
		}
		if len(hidden) > 0 {
			r.Hidden = hidden
		}
	}
	for _, id := range refs.Pages {
		var title string
		err := q.QueryRowContext(ctx, `SELECT title FROM pages WHERE id = ? AND state = 'current'`, id).Scan(&title)
		if err == nil {
			r.Pages[id] = title
		} else if !errors.Is(err, sql.ErrNoRows) {
			return r, err
		}
	}
	return r, nil
}

// Template is a page template (FR-92): one of the five seeded ones.
type Template struct {
	Name, Description string
	Doc               json.RawMessage
}

// Templates are the seeded templates, as documents.
func Templates() []Template {
	c, err := seed.Load()
	if err != nil {
		return nil
	}
	var out []Template
	for _, t := range c.Templates {
		d, err := seed.Parse(t.Body, templateResolver{})
		if err != nil {
			continue
		}
		out = append(out, Template{Name: t.Name, Description: t.Description, Doc: d})
	}
	return out
}

// templateResolver lets templates name the library's images and nothing
// else.
type templateResolver struct{}

func (templateResolver) Issue(string) bool            { return false }
func (templateResolver) Person(string) (string, bool) { return "", false }
func (templateResolver) Page(string) (string, bool)   { return "", false }
func (templateResolver) Image(id string) bool         { return ImageExists(id) }

// PageURL is a page's address: its space's key, its id, and its title as
// a slug, which only reads well (titles change: the id finds the page).
func PageURL(spaceKey, id, title string) string {
	return "/spaces/" + spaceKey + "/pages/" + id + "/" + Slug(title)
}

// EditURL is the address of a page's editor.
func EditURL(spaceKey, id string) string { return "/spaces/" + spaceKey + "/pages/" + id + "/edit" }

// HistoryURL is the address of a page's history (FR-87.2).
func HistoryURL(spaceKey, id string) string {
	return "/spaces/" + spaceKey + "/pages/" + id + "/history"
}

// VersionURL is the address of a version of a page (FR-87.3).
func VersionURL(spaceKey, id string, n int) string {
	return "/spaces/" + spaceKey + "/pages/" + id + "/versions/" + strconv.Itoa(n)
}

// CompareURL is the address of the comparison of two versions (FR-88).
func CompareURL(spaceKey, id string, from, to int) string {
	return "/spaces/" + spaceKey + "/pages/" + id + "/compare?from=" + strconv.Itoa(from) + "&to=" + strconv.Itoa(to)
}

// reserved slugs would name a page's other addresses.
var reserved = map[string]bool{"edit": true, "history": true, "versions": true, "compare": true}

// Slug is a title in lower-case ASCII letters and digits between dashes.
func Slug(title string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(title) {
		var s string
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			s = string(r)
		case r == 'ä' || r == 'æ':
			s = "ae"
		case r == 'ö' || r == 'ø' || r == 'œ':
			s = "oe"
		case r == 'ü':
			s = "ue"
		case r == 'ß':
			s = "ss"
		case strings.ContainsRune("àáâãå", r):
			s = "a"
		case strings.ContainsRune("èéêë", r):
			s = "e"
		case strings.ContainsRune("ìíîï", r):
			s = "i"
		case strings.ContainsRune("òóôõ", r):
			s = "o"
		case strings.ContainsRune("ùúû", r):
			s = "u"
		case r == 'ç':
			s = "c"
		case r == 'ñ':
			s = "n"
		default:
			dash = true
			continue
		}
		if dash && b.Len() > 0 {
			b.WriteByte('-')
		}
		dash = false
		b.WriteString(s)
		if b.Len() > 80 {
			break
		}
	}
	out := b.String()
	if out == "" {
		return "page"
	}
	if reserved[out] {
		return out + "-page"
	}
	return out
}

// PageAt is a page as its stream held it at a position, with its space's
// key and its address then: for reactions that decide as of an event. It
// skips the version_cut events, which carry whole documents, so its state
// leaves out the versions (Versions, CutUpto, CutTitle, CutAt, Version).
func PageAt(tx *writer.Tx, id string, upto int64) (s PageState, key, href string, err error) {
	rows, err := tx.Query(`SELECT type, data FROM lith_events WHERE stream = ? AND stream_id = ? AND type != ? AND position <= ? ORDER BY version`,
		PageStream.Kind(), id, VersionCutType.Name(), upto)
	if err != nil {
		return s, "", "", err
	}
	defer rows.Close()
	for rows.Next() {
		var typ string
		var data []byte
		if err := rows.Scan(&typ, &data); err != nil {
			return s, "", "", err
		}
		e, err := events.Decode(Store(), PageStream, typ, data)
		if err != nil {
			return s, "", "", err
		}
		s = evolvePage(s, e)
	}
	if err := rows.Err(); err != nil {
		return s, "", "", err
	}
	if key, err = spaceKey(tx, s.Space); err != nil {
		return s, "", "", err
	}
	return s, key, PageURL(key, id, s.Title), nil
}

// VersionBefore is the document of the version before number of a page;
// nil for the first.
func VersionBefore(tx *writer.Tx, id string, number int) (json.RawMessage, error) {
	var prev string
	err := tx.QueryRow(`SELECT doc FROM page_versions WHERE page_id = ? AND number < ? ORDER BY number DESC LIMIT 1`, id, number).Scan(&prev)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return json.RawMessage(prev), nil
}

// PagesMentioningIssue is PagesMentioning for every key an issue ever
// had (issue_keys): the old keys of a moved issue still name it.
func PagesMentioningIssue(ctx context.Context, q sqlite.Querier, issue string) ([]PageRef, error) {
	return pageRefs(ctx, q, refSelect+`WHERE p.state = 'current' AND p.id IN (SELECT c.page_id FROM page_chips c JOIN issue_keys k ON k.key = c.key WHERE k.issue_id = ?)
		ORDER BY s.name, p.title`, issue)
}

// MentionRecent is how long someone who wrote in a space stays among the
// people its comments mention by "@" (FR-67.1), in hours.
const MentionRecent = 24

// Mentionable are the people a comment in the space may mention (FR-67.1):
// its members, the seeded people, and whoever edited a page of it or
// commented on one in the last MentionRecent hours; by name.
func Mentionable(ctx context.Context, q sqlite.Querier, space string, now time.Time) ([]people.Person, error) {
	rows, err := q.QueryContext(ctx, `SELECT person_id FROM memberships WHERE scope_kind = 'space' AND scope_id = ?1 AND role IN ('member', 'admin')
		UNION SELECT id FROM people WHERE kind = 'seed'
		UNION SELECT edited_by FROM pages WHERE space_id = ?1 AND edited_at >= ?2
		UNION SELECT c.author FROM comments c JOIN pages p ON p.id = c.subject_id WHERE c.subject = 'page' AND p.space_id = ?1 AND c.created_at >= ?2`,
		space, now.Add(-MentionRecent*time.Hour).UnixMilli())
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	found, err := people.Lookup(ctx, q, ids...)
	if err != nil {
		return nil, err
	}
	var out []people.Person
	for _, p := range found {
		if p.Kind != people.Deleted && !p.Inactive {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(a, b people.Person) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out, nil
}
