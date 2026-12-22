package views

import (
	"context"
	"encoding/json"
	"html"
	"io"
	"strings"
	"time"

	"github.com/a-h/templ"

	"github.com/zweiundeins/tickit/internal/docnodes"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/ui"
	"github.com/zweiundeins/tickit/internal/wiki"
)

// The wiki's regions, which the stream patches by id.
const (
	SpacesID    = "spaces-list"
	PageHeadID  = "page-head"
	PageBodyID  = "page-body"
	PageRefsID  = "page-refs"
	CommentsID  = "page-comments"
	InlineID    = "page-inline"
	TreeID      = "page-tree"
	EditorID    = "editor"
	HistoryID   = "page-history"
	TrashListID = "space-trash"
	PickID      = "wiki-pick"
)

// PagePresenceID is the id of a page's presence row, with editors marked.
func PagePresenceID(page string) string { return "presence-page-" + page }

// SpaceItem is a space in the list of spaces (FR-75.1).
type SpaceItem struct {
	wiki.Space
}

// SpacesProps is the page of all spaces.
type SpacesProps struct {
	Spaces    []wiki.Space
	CanCreate bool
	Now       time.Time
}

// PageProps is a page in view (FR-80).
type PageProps struct {
	Page     wiki.Page
	Space    wiki.Space
	URL      string
	Me       people.Person
	CanEdit  bool
	CanTrash bool
	CanAdmin bool // the space's Admin or a moderator: comments, trash
	// Moderates: a moderator's or a site admin's Hide (US-135).
	Moderates bool
	Watching  bool
	// Watchers counts who watches the page as it loaded.
	Watchers int
	// Labels are the space's labels, which the label field suggests.
	Labels []string
	// Head is the shared head: breadcrumbs, title, labels, byline.
	Head PageHead
	// Body is the document's HTML for the first paint.
	Body     PageBody
	Refs     PageRefs
	Comments []CommentItem
	// OlderComments is the address that shows older threads too, if any.
	OlderComments string
	// Inline are the page's inline comments (FR-91).
	Inline []InlineItem
	// Spaces and Pages are the targets of the Move dialog.
	Spaces    []wiki.Space
	Targets   []MoveTarget
	Templates []wiki.Template
	// SpaceTemplates are the space's own templates, which creating a page
	// offers after the seeded ones (FR-92).
	SpaceTemplates []wiki.SpaceTemplate
	// CanConfigure is the space's Admin's: "Save as template" (FR-92).
	CanConfigure bool
	// Activity is the space's feed, on its home page (FR-69).
	Activity templ.Component
	// Issue is "Create issue" on a selection (FR-105), for those who may
	// edit the page.
	Issue PageIssueProps
	// Mentionable are the people "@" offers in the comment box (FR-67.1).
	Mentionable []people.Person
	// Trashed is the page the viewer's tab just moved to the trash, from
	// the parent it went to (FR-94.1).
	Trashed *wiki.Page
	Now     time.Time
}

// PageHead is what the page's shared view shows above the body.
type PageHead struct {
	Crumbs   []ui.Crumb
	Title    string
	Labels   []string
	State    string
	Creator  people.Person
	Created  time.Time
	Editor   people.Person
	Edited   time.Time
	Versions int
	History  string // the history's address
	// Page and Hidden: a page in the trash says so to every open tab, and
	// that a moderator hid it when staff trashed it (DM-07.1).
	Page   string
	Hidden bool
	Now    time.Time
}

// PageRefs are the issues a page shows as chips and the pages that link
// to it (FR-80.1, FR-103.2).
type PageRefs struct {
	Issues     []ui.IssueChipProps
	LinkedFrom []wiki.PageRef
}

// PageBody is the document as readers see it, with the version and epoch
// of the document it renders: a selection in it is at that version
// (FR-91).
type PageBody struct {
	HTML  string
	V     int64
	Epoch string
	// Outline lists the page's headings beside it when it has at least
	// OutlineMin of them and no table of contents of its own.
	Outline []OutlineEntry
}

// OutlineEntry is a heading of the page's outline, its id as the reader
// view renders it (docnodes.OutlineAs).
type OutlineEntry struct {
	Level    int
	Text, ID string
}

// OutlineMin is how many headings a page needs for its outline: with
// fewer, its sections fit on a screen or two and a list adds nothing.
const OutlineMin = 4

// PageOutlineID is the outline's slot beside the page's body.
const PageOutlineID = "page-outline"

// outlineList is the outline as nested lists of links, a deeper level in
// a list inside the entry before it, as sb-toc reads it.
func outlineList(hs []OutlineEntry) string {
	var b strings.Builder
	var stack []int
	for _, h := range hs {
		switch {
		case len(stack) == 0, h.Level > stack[len(stack)-1]:
			b.WriteString("<ol>")
			stack = append(stack, h.Level)
		default:
			for len(stack) > 1 && h.Level < stack[len(stack)-1] {
				b.WriteString("</li></ol>")
				stack = stack[:len(stack)-1]
			}
			if h.Level > stack[len(stack)-1] {
				b.WriteString("<ol>")
				stack = append(stack, h.Level)
			} else {
				b.WriteString("</li>")
			}
		}
		b.WriteString(`<li><a href="#` + html.EscapeString(h.ID) + `">` + html.EscapeString(h.Text) + `</a>`)
	}
	for range stack {
		b.WriteString("</li></ol>")
	}
	return b.String()
}

// InlineItem is an inline comment's thread beside the text (FR-91).
type InlineItem struct {
	CommentItem
	Quote      string
	Detached   bool
	Resolved   bool
	ResolvedAt time.Time
	ResolvedBy people.Person
}

// CommentItem is a comment with its author and replies (FR-90).
type CommentItem struct {
	wiki.Comment
	Author  people.Person
	HTML    string
	Text    string // the body as plain text, for its author's Edit
	Replies []CommentItem
}

// MoveTarget is a place a page can move under.
type MoveTarget struct {
	Value, Label string
	Depth        int
}

// TreeProps is a space's page tree as one page shows it (PageTree).
type TreeProps struct {
	Label string
	Space string // the space's key, for the lazy branches' requests
	Rev   string // changes with anything in the tree
	Items []ui.TreeItem
}

// TreeScript is the module of pages with a space's tree: it fetches the
// lazy branches a tab opens (static/wiki/tree.js).
const TreeScript = "wiki/tree.js"

// moveFrom is the target a page is under now.
func moveFrom(p wiki.Page) string {
	if p.Parent == "" {
		return "space:" + p.Space
	}
	return "page:" + p.Parent
}

// moveTree nests the targets by their depth, with the branches above the
// selected one open.
func moveTree(targets []MoveTarget, selected string) []ui.TreeItem {
	var build func(i, depth int) ([]ui.TreeItem, int, bool)
	build = func(i, depth int) ([]ui.TreeItem, int, bool) {
		var out []ui.TreeItem
		found := false
		for i < len(targets) && targets[i].Depth >= depth {
			t := targets[i]
			it := ui.TreeItem{ID: t.Value, Label: t.Label}
			if strings.HasPrefix(t.Value, "space:") {
				it.Icon = "space"
			}
			var under bool
			it.Children, i, under = build(i+1, t.Depth+1)
			it.Expanded = under
			found = found || under || t.Value == selected
			out = append(out, it)
		}
		return out, i, found
	}
	items, _, _ := build(0, 0)
	return items
}

// EditorProps is the editor's page (FR-86, docs/editor.md).
type EditorProps struct {
	PageProps
	Host EditorHost
}

// EditorHost is the sb-rich-editor element, as the GET and every frame of
// the tab's editor view render it: every attribute every time, because
// Datastar's morph removes those a frame leaves out.
type EditorHost struct {
	Page, Epoch, Client, State string
	Base, Head                 int64
	Batches, Chips, Refusal    string
	// Comments are the inline comments' highlights at Head (FR-91).
	Comments string
	Images   string
	Readonly bool
	// Doc is the document at Base, for the GET only; frames leave the
	// script empty and the morph keeps it.
	Doc string
	// Cmd is where its commits, presence and open go: /cmd/pages/<id>
	// when empty. Label names its text area: "Page content" when empty.
	Cmd, Label string
}

// limits are a private instance's page sizes for the editor (PI-18),
// "" for schema.json's own.
func (h EditorHost) limits() string {
	if !docnodes.PrivateLimits() {
		return ""
	}
	l := docnodes.SchemaLimits()
	b, _ := json.Marshal(docnodes.Sizes{StoredBytes: l.StoredBytes, Blocks: l.Blocks})
	return string(b)
}

// signals are the chips and comments the page's GET renders the host
// with; the shared views editchips and editcomments (desc-chips) bring
// them after (docs/editor.md).
func (h EditorHost) signals() string {
	b, _ := json.Marshal(map[string]string{"_edchips": h.Chips, "_edcomments": h.Comments})
	return string(b)
}

func (h EditorHost) cmd() string {
	if h.Cmd == "" {
		return "/cmd/pages/" + h.Page
	}
	return h.Cmd
}

// lists names the element with the issue lists' rows: a page's (FR-104).
func (h EditorHost) lists() string {
	if h.Cmd == "" {
		return ListsID
	}
	return ""
}

// inserts are what the page's Insert menu adds through the page's own
// pickers: a page's (FR-67, FR-100.1, FR-103.1, FR-104), and an issue
// description's, without issue lists.
func (h EditorHost) inserts() string {
	switch {
	case h.Cmd == "":
		return "issue person page list"
	case strings.HasPrefix(h.Cmd, "/cmd/issues/"):
		return "issue person page"
	}
	return ""
}

// PickPages is where the editor's link dialog searches pages by title
// (FR-103.1): the page picker's JSON.
const PickPages = "/wiki/pick?kind=page&as=json"

// pages is the link dialog's page search, where the page inserts pages.
func (h EditorHost) pages() string {
	if strings.Contains(h.inserts(), "page") {
		return PickPages
	}
	return ""
}

func (h EditorHost) label() string {
	if h.Label == "" {
		return "Page content"
	}
	return h.Label
}

// VersionsProps is a page's history (FR-87.2).
type VersionsProps struct {
	PageProps
	Versions []VersionItem
	// Older is the address that shows older versions too, if any.
	Older string
}

// VersionItem is a version in the history.
type VersionItem struct {
	wiki.VersionInfo
	Editors []people.Person
	URL     string
}

// VersionProps is an old version in view (FR-87.3), or a comparison of
// two (FR-88).
type VersionProps struct {
	PageProps
	Version  VersionItem
	Newest   int
	HTML     string
	Compare  bool
	From, To int
	Numbers  []int
	Inserted int
	Deleted  int
}

// CreatePageID is the id of the create page dialog.
const CreatePageID = "create-page"

// CreatePage is the create page dialog and the sidebar's button for it
// (FR-81, US-79): where the page goes, and the templates it offers.
type CreatePage struct {
	Space  string // the space's id
	From   string // a page of the space, which GET /pages/{id}/templates names
	Parent string // the page it goes under, "" for the top level
	Under  string // where it goes, in words
	// Templates are the seeded ones, Own the space's (FR-92).
	Templates []wiki.Template
	Own       []wiki.SpaceTemplate
}

// TrashProps is a space's trash (FR-94.2).
type TrashProps struct {
	Space    wiki.Space
	Pages    []TrashItem
	CanAdmin bool
	Now      time.Time
}

// TrashItem is a trashed page with who trashed it.
type TrashItem struct {
	wiki.Page
	By people.Person
}

// PickItem is a result of an editor picker: a page, a person or an issue.
type PickItem struct {
	Kind, ID, Label, Meta string
}

// ownStyle shows the controls of the viewer's own comments: shared views
// know nothing of who looks at them.
func ownStyle(me people.Person, moderates, edits bool) templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		css := `.wk-own{display:none}`
		if !edits {
			css += `.wk-edit{display:none}`
		}
		if people.ValidID(me.ID) {
			css += `[data-author="` + me.ID + `"]>.wk-comment__actions .wk-own{display:inline-flex}` +
				`[data-author="` + me.ID + `"]>.wk-comment__actions .wk-other{display:none}`
		}
		if moderates {
			css += `.wk-mod{display:inline-flex}`
		} else {
			css += `.wk-mod{display:none}`
		}
		_, err := io.WriteString(w, `<style>`+css+`</style>`)
		return err
	})
}

// pageMentions is a page's comment box's "@" list (FR-67.1), as the
// issue's.
var pageMentions = Mentions{List: "page-mentions", Area: "comment-body", Query: "$_wk.comment.mq", Draft: "$_wk.comment.body"}

// pageMentionPick picks the person clicked in the list.
var pageMentionPick = `((t) => t && ` + pageMentions.Pick("t") + `)(evt.target.closest('[data-act=mention]'))`

// The wiki's Datastar expressions: constants, or built from constants;
// ids reach them through data attributes, never inside an expression
// (NFR-13).
var (
	wikiSignals = `{_wk: {create: {op: '', title: '', template: '', parent: '', under: '', msg: ''}, space: {op: '', key: '', name: '', description: '', msg: '', keyed: false},` +
		` move: {op: '', target: '', place: 'last', msg: ''}, label: {op: '', name: '', msg: ''}, watch: {op: ''}, trash: {op: '', msg: ''},` +
		` comment: {op: '', body: '', to: '', toName: '', msg: '', mq: false}, cmod: {op: '', msg: ''}, chide: {op: '', id: '', hidden: true, reason: '', msg: ''}, phide: {op: '', reason: '', msg: ''}, cedit: {op: '', id: '', body: '', msg: ''}, version: {op: '', message: '', msg: ''}, restore: {op: '', msg: ''}}}`

	createSpace = Act("_wk.space.op", "/cmd/spaces/create", "key: $_wk.space.key, name: $_wk.space.name, description: $_wk.space.description")
	// spaceKeyFromName proposes a key from the name (US-74), the initials
	// of its words or a one-word name's first four letters, until the
	// person types a key of their own.
	spaceKeyFromName = `!$_wk.space.keyed && ($_wk.space.key = ((w) => (w.length > 1 ? w.map((x) => x[0]).join('') : (w[0] || '').slice(0, 4)).slice(0, 10))` +
		`($_wk.space.name.normalize('NFD').replace(/[^A-Za-z ]+/g, '').toUpperCase().split(' ').filter(Boolean)))`
	spaceKeyTyped      = `$_wk.space.key = $_wk.space.key.toUpperCase().replace(/[^A-Z]/g, ''), $_wk.space.keyed = $_wk.space.key !== ''`
	createSpaceSettled = Settle("_wk.space.op", "$_wk.space.msg = o.ok ? '' : o.msg")
	createSpaceFailed  = Failed("_wk.space.op")

	createPage        = Act("_wk.create.op", "/cmd/pages/create", "space: el.dataset.space, parent: $_wk.create.parent, title: $_wk.create.title, template: $_wk.create.template")
	createPageSettled = Settle("_wk.create.op", "$_wk.create.msg = o.ok ? '' : o.msg")
	createPageFailed  = Failed("_wk.create.op")
	// ctrlEnterSends sends a comment box's form with Ctrl Enter.
	ctrlEnterSends = `(evt.ctrlKey || evt.metaKey) && evt.key === 'Enter' && (evt.preventDefault(), el.form.requestSubmit())`
	// childOf sets the new page's parent and the line that says where it
	// goes from the button, and asks a page of the space for the templates.
	childOf = `$_wk.create.parent = el.dataset.parent, $_wk.create.under = el.dataset.under, $_wk.create.title = '', $_wk.create.template = '', $_wk.create.msg = '', @get('/pages/' + el.dataset.from + '/templates', {requestCancellation: 'auto'})`
	// createPageSignals are the create dialog's, for a page of the space
	// without the rest of the wiki's (the trash, the settings).
	createPageSignals = `{_wk: {create: {op: '', title: '', template: '', parent: '', under: '', msg: ''}}}`

	movePage        = Act("_wk.move.op", "/cmd/pages/move", "page: el.dataset.page, target: $_wk.move.target, place: $_wk.move.place")
	movePageSettled = Settle("_wk.move.op", "o.ok ? document.getElementById('move').close() : ($_wk.move.msg = o.msg)")
	movePageFailed  = Failed("_wk.move.op")
	// moveOpened puts the focus on where the page is now: the dialog's own
	// focus takes the tree's first row.
	moveOpened = `evt.newState === 'open' && document.getElementById('move-target')?.shadowRoot?.querySelector('[aria-selected=true]')?.focus()`

	addLabel     = `$_wk.label.name.trim() && ` + Act("_wk.label.op", "/cmd/pages/labels", "page: el.dataset.page, add: [$_wk.label.name]")
	removeLabel  = Act("_wk.label.op", "/cmd/pages/labels", "page: el.closest('[data-page]').dataset.page, remove: [el.dataset.label]")
	labelSettled = Settle("_wk.label.op", "o.ok ? ($_wk.label.name = '', $_wk.label.msg = '') : ($_wk.label.msg = o.msg)")
	labelFailed  = Failed("_wk.label.op")
	watchPage    = Act("_wk.watch.op", "/cmd/pages/watch", "page: el.dataset.page, watch: el.getAttribute('aria-pressed') !== 'true'")
	// watchSettled turns the button and moves its count by the viewer's own
	// change.
	watchSettled   = Settle("_wk.watch.op", "o.ok && document.querySelectorAll('[data-watch]').forEach(b => { const on = b.getAttribute('aria-pressed') !== 'true', n = b.querySelector('.tk-count'); b.setAttribute('aria-pressed', on ? 'true' : 'false'); n && (n.textContent = Math.max(0, +n.textContent + (on ? 1 : -1))) })")
	trashPage      = Ask("Move this page to the trash? Its child pages move up to its parent.", "Move to the trash", Act("_wk.trash.op", "/cmd/pages/trash", "page: el.dataset.page"))
	restoreTrashed = Act("_wk.trash.op", "/cmd/pages/restore", "page: el.dataset.page")
	deleteTrashed  = Ask("Delete this page for good? This cannot be undone.", "Delete for good", Act("_wk.trash.op", "/cmd/pages/delete", "page: el.dataset.page"))
	trashSettled   = Settle("_wk.trash.op", "$_wk.trash.msg = o.ok ? '' : o.msg")
	trashFailed    = Failed("_wk.trash.op")
	// dropTrashed takes ?trashed= out of the address, so a reload or a
	// link copied from it does not say it again.
	dropTrashed    = `history.replaceState(history.state, '', location.pathname + location.hash)`
	addComment     = `$_wk.comment.body.trim() && ` + Act("_wk.comment.op", "/cmd/pages/comment", "page: el.dataset.page, parent: $_wk.comment.to, body: "+pageMentions.IDs()+"($_wk.comment.body)")
	commentSettled = Settle("_wk.comment.op", "o.ok ? ($_wk.comment.body = '', $_wk.comment.to = '', $_wk.comment.msg = '') : ($_wk.comment.msg = o.msg)")
	commentFailed  = Failed("_wk.comment.op")
	replyTo        = `$_wk.comment.to = el.dataset.comment, $_wk.comment.toName = el.dataset.name, document.getElementById('comment-body').focus()`
	deleteComment  = Ask("Delete this comment? It cannot be brought back.", "Delete", Act("_wk.cmod.op", "/cmd/pages/comment/delete", "comment: el.dataset.comment"))
	// hideComment asks for the reason the moderation log keeps (DM-07.4)
	// before a comment is hidden or shown again.
	hideComment  = `$_wk.chide.op === '' && ($_wk.chide.id = el.dataset.comment, $_wk.chide.hidden = el.dataset.hidden !== 'true', $_wk.chide.reason = '', $_wk.chide.msg = '', document.getElementById('comment-hide').showModal())`
	sendHide     = Act("_wk.chide.op", "/cmd/pages/comment/hide", "comment: $_wk.chide.id, hidden: $_wk.chide.hidden, reason: $_wk.chide.reason")
	chideSettled = Settle("_wk.chide.op", "o.ok ? document.getElementById('comment-hide').close() : ($_wk.chide.msg = o.msg)")
	chideFailed  = Failed("_wk.chide.op")
	// A moderator's Hide of the page asks for the reason the log keeps
	// (US-135); the tab then goes where Move to trash sends it.
	pageHideOpen    = `$_wk.phide.reason = '', $_wk.phide.msg = ''`
	sendPageHide    = Act("_wk.phide.op", "/cmd/pages/hide", "page: el.dataset.page, reason: $_wk.phide.reason")
	phideSettled    = Settle("_wk.phide.op", "o.ok || ($_wk.phide.msg = o.msg)")
	phideFailed     = Failed("_wk.phide.op")
	editComment     = `$_wk.cedit.id = el.dataset.comment, $_wk.cedit.body = el.dataset.body, $_wk.cedit.msg = ''`
	saveComment     = `$_wk.cedit.body.trim() && ` + Act("_wk.cedit.op", "/cmd/pages/comment/edit", "comment: $_wk.cedit.id, body: "+pageMentions.IDs()+"($_wk.cedit.body)")
	ceditSettled    = Settle("_wk.cedit.op", "o.ok ? document.getElementById('comment-edit').close() : ($_wk.cedit.msg = o.msg)")
	ceditFailed     = Failed("_wk.cedit.op")
	cmodSettled     = Settle("_wk.cmod.op", "$_wk.cmod.msg = o.ok ? '' : o.msg")
	cmodFailed      = Failed("_wk.cmod.op")
	saveVersion     = Act("_wk.version.op", "/cmd/pages/save-version", "page: el.dataset.page, message: $_wk.version.message")
	versionSettled  = Settle("_wk.version.op", "o.ok ? ($_wk.version.message = '', $_wk.version.msg = 'Saved as a new version.', document.getElementById('save-version').close()) : ($_wk.version.msg = o.msg)")
	versionFailed   = Failed("_wk.version.op")
	restoreVersion  = Ask("Make this version the current one? Everyone editing sees the change.", "Restore", restoreAct)
	restoreTitled   = Ask("Make this version the current one, with its title? Everyone editing sees the change.", "Restore", restoreAct)
	restoreAct      = Act("_wk.restore.op", "/cmd/pages/restore-version", "page: el.dataset.page, number: +el.dataset.number")
	restoreSettled  = Settle("_wk.restore.op", "o.ok ? location.assign(el.dataset.back) : ($_wk.restore.msg = o.msg)")
	restoreFailed   = Failed("_wk.restore.op")
	compareVersions = `location.assign(el.dataset.base + '?from=' + $_wk.cmp.from + '&to=' + $_wk.cmp.to)`
)

// restoreVersionOf asks before a version is restored, and says when its
// title comes back too (US-91).
func restoreVersionOf(p VersionProps) string {
	if p.Version.Title != p.Page.Title {
		return restoreTitled
	}
	return restoreVersion
}
