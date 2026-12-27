package web

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/zweiundeins/lith-coedit/collab"
	"github.com/zweiundeins/lith/edge"
	"github.com/zweiundeins/lith/live"
	"github.com/zweiundeins/lith/sqlite"
	"github.com/zweiundeins/lith/sse"
	"github.com/zweiundeins/lith/writer"
	"github.com/zweiundeins/prosemirror-go"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/demo"
	"github.com/zweiundeins/tickit/internal/docnodes"
	"github.com/zweiundeins/tickit/internal/editing"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tabs"
	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/views"
	"github.com/zweiundeins/tickit/internal/wiki"
)

// routesEditor registers the rich-text editor of pages: its page, the
// commits and presence of sb-rich-editor, the views that bring each
// editing tab its batches and every editor the others' carets (FR-82,
// FR-86, MP-05 to MP-07, docs/editor.md).
//
// The wire format is docs/editor.md's. A commit runs outside tabs.Act: it
// is confirmed by its ref in the next frame's batches, not by an op id,
// and a refusal by a rule goes into the editing tab's row in
// page_editors, which its view renders as the host's refusal; so ten
// commits a second rewrite no tab row and send no outcome.
func (s *Server) routesEditor() {
	s.get("GET /spaces/{key}/pages/{id}/edit", http.HandlerFunc(s.editorPage), "/spaces/ENG/pages/0192d000-0000-7000-8000-000000000001/edit")
	s.get("GET /wiki/pick", http.HandlerFunc(s.pick), "/wiki/pick?kind=page&q=dep", "/wiki/pick?kind=page&q=dep&as=json", "/wiki/pick?kind=person&q=a", "/wiki/pick?kind=issue&q=web")
	s.post("POST /cmd/pages/{id}/open", s.openEditor)
	s.post("POST /cmd/pages/{id}/commit", s.commit)
	s.post("POST /cmd/pages/{id}/presence", s.presence)
	s.views.Register("editor", s.editorView)
	s.views.Register("carets", s.caretsView)
	s.views.Register("editchips", s.editorChipsView)
	s.views.Register("editcomments", s.editorCommentsView)
	s.views.Register("pagetitle", s.titleView)
}

// caretsKey is the key of a page's carets view, which every editing tab
// of the page watches: its watchers are the page's editors.
func caretsKey(page string) string { return "carets:" + page }

// Editing reports whether someone has the page open in the editor.
func (s *Server) Editing(page string) bool { return len(s.hub.Watchers(caretsKey(page))) > 0 }

func (s *Server) editorPage(w http.ResponseWriter, r *http.Request) {
	me := people.Actor(r.Context())
	s.renderOrRedirect(w, r, func(ctx context.Context, q sqlite.Querier) (Page, error) {
		p, sp, err := s.readable(ctx, q, me, r.PathValue("id"))
		if err != nil {
			return Page{}, err
		}
		if sp.Key != r.PathValue("key") || p.State != wiki.Current || !canIn(ctx, q, me, access.EditIssues, sp.ID) {
			return Page{}, errRedirect{wiki.PageURL(sp.Key, p.ID, p.Title)}
		}
		props, err := s.pageProps(ctx, q, me, p, sp)
		if err != nil {
			return Page{}, err
		}
		h, err := wiki.HeadOf(ctx, q, p.ID)
		if err != nil {
			return Page{}, err
		}
		raw, err := prosemirror.MarshalDoc(h.Doc)
		if err != nil {
			return Page{}, err
		}
		can, err := actorCan(ctx, q, me)
		if err != nil {
			return Page{}, err
		}
		chips, err := chipsJSON(ctx, q, h.Doc, can)
		if err != nil {
			return Page{}, err
		}
		marks, err := commentsJSON(ctx, q, p.ID, h.Version)
		if err != nil {
			return Page{}, err
		}
		if props.Inline, err = s.inlineItems(ctx, q, p.ID, can); err != nil {
			return Page{}, err
		}
		host := views.EditorHost{
			Page: p.ID, Epoch: h.Epoch, Client: newClient(), State: "ok", Base: h.Version, Head: h.Version,
			Batches: "[]", Chips: chips, Images: imagesJSON(), Comments: marks,
			// The script must not hold "</script": < goes out as \u003c.
			Doc: strings.ReplaceAll(string(raw), "<", `\u003c`),
		}
		sidebar, create, err := s.sidebar(ctx, q, sp, p.ID, "")
		if err != nil {
			return Page{}, err
		}
		return Page{
			Title: "Editing " + p.Title, Nav: "spaces", Sidebar: sidebar, SidebarLabel: "Space",
			Views:      []string{"pagepeople:" + p.ID, "carets:" + p.ID, "editchips:" + p.ID, "editcomments:" + p.ID, "pagetitle:" + p.ID, "inline:" + p.ID, "tree:" + p.ID, "pagelists:" + p.ID, "pagefilters:" + p.ID},
			Scripts:    []string{"editor/sb-rich-editor.min.js", inlineScript, views.TreeScript},
			Components: []string{"tree", "date-picker"},
			Body:       withCreate(views.EditorPage(views.EditorProps{PageProps: props, Host: host}), create),
		}, nil
	})
}

// validate runs a command's Validate outside the writer, as Do does, for
// a command that DoValue then applies: its error wraps writer.ErrInvalid.
func validate(cmd any) error {
	if v, ok := cmd.(writer.Validator); ok {
		if err := v.Validate(); err != nil {
			return fmt.Errorf("%w: %w", writer.ErrInvalid, err)
		}
	}
	return nil
}

// imagesJSON is the image library as the editor's Image button offers it.
// The library is fixed in the binary; it is read once, not at every
// render of an editor frame (seed.Load parses the whole seed).
var imagesJSON = sync.OnceValue(func() string {
	type image struct {
		ID    string `json:"id"`
		Alt   string `json:"alt"`
		Title string `json:"title,omitempty"`
	}
	var list []image
	for _, im := range wiki.Images() {
		list = append(list, image{im.ID, im.Alt, im.Title})
	}
	b, _ := json.Marshal(list)
	return string(b)
})

// chipsJSON is the editor's chips attribute: what the document's issue
// chips, mentions and page links show now (editor/README.md). A chip of
// a readable issue under an old key carries the key now, as rendered
// HTML shows it (FR-07.2); a restricted one never does (NFR-01.2).
func chipsJSON(ctx context.Context, q sqlite.Querier, d prosemirror.Doc, can func(string) bool) (string, error) {
	refs := docnodes.References(d)
	res, err := wiki.Resolve(ctx, q, refs, can)
	if err != nil {
		return "", err
	}
	out := map[string]any{}
	for _, k := range refs.Issues {
		c, ok := res.Issues[k]
		switch {
		case !ok:
			out[k] = map[string]string{"state": "unknown"}
		case c.Restricted:
			out[k] = map[string]string{"state": "restricted"}
		case c.Deleted:
			out[k] = withKey(map[string]string{"state": "deleted"}, c.Key)
		default:
			m := map[string]string{"summary": c.Summary, "status": c.Status, "category": c.Category, "type": c.Type}
			if c.Done {
				m["done"] = "1"
			}
			out[k] = withKey(m, c.Key)
		}
	}
	ppl := map[string]any{}
	for id, name := range res.People {
		ppl[id] = map[string]string{"name": name}
	}
	pages := map[string]any{}
	for _, id := range refs.Pages {
		if t, ok := res.Pages[id]; ok {
			pages[id] = map[string]string{"title": t}
		} else {
			pages[id] = map[string]string{"state": "gone"}
		}
	}
	out["people"], out["pages"] = ppl, pages
	b, err := json.Marshal(out)
	return string(b), err
}

// withKey adds a chip's key now, when it has one other than the key it
// was written with.
func withKey(m map[string]string, now string) map[string]string {
	if now != "" {
		m["key"] = now
	}
	return m
}

type openRequest struct {
	Payload
	Base   int64  `json:"base"`
	Client string `json:"client"`
}

// openEditor starts the tab's editing of the page: its row, and its
// editor view on its stream (hub.Watch), which its row's watched views
// restore after a reconnect.
func (s *Server) openEditor(w http.ResponseWriter, r *http.Request) {
	var req openRequest
	a, ok := s.decode(w, r, classView, &req)
	if !ok {
		return
	}
	page := r.PathValue("id")
	if !wiki.ValidID(page) || !wiki.ValidClient(req.Client) {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	spec := wiki.EditorView(page, a.Tab)
	res, ok := s.runWatching(w, r, a, wiki.OpenEditor{By: a.By, Session: a.Session, Tab: a.Tab, Page: page, Base: req.Base, Client: req.Client}, []tabs.Watched{{View: spec, Key: spec}})
	switch {
	case !ok:
		return
	case res.Denied:
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	case !res.OK:
		w.WriteHeader(http.StatusNoContent) // the refusal is in the tab's row
		return
	}
	ctx := r.Context()
	vs, err := s.db.ViewValue(ctx, func(tx *sql.Tx) ([]live.View, error) {
		return s.resolve(ctx, tx, a.By.Actor, wiki.EditorView(page, a.Tab))
	})
	if err != nil {
		s.failOp(w, r, a, err)
		return
	}
	for _, v := range vs {
		s.hub.Watch(streamID(a.By.Actor, a.Tab), v)
	}
	w.WriteHeader(http.StatusNoContent)
}

// editorRequest is a commit's or a presence post's payload.
type editorRequest struct {
	Tab    string          `json:"-"` // from the Tab-Id header
	Epoch  string          `json:"epoch"`
	Base   int64           `json:"base"`
	Ref    string          `json:"ref"`
	Client string          `json:"client"`
	Steps  json.RawMessage `json:"steps"`
	Ack    int64           `json:"ack"`
	V      int64           `json:"v"`
	Anchor int             `json:"anchor"`
	Head   int             `json:"head"`
	Seq    int64           `json:"seq"`
}

// decodeEditor reads a commit or a presence post: the payload of
// sb-commit or sb-presence, with the tab and no op id.
func (s *Server) decodeEditor(w http.ResponseWriter, r *http.Request, c class) (editorRequest, people.Person, bool) {
	var req editorRequest
	if !s.within(r, c) {
		// A commit's Tab-Id and Op-Id (its ref) hear why; the editor
		// backs off on the status and resends.
		s.notice(r, r.Header.Get("Tab-Id"), r.Header.Get("Op-Id"), editorTooMany)
		w.WriteHeader(http.StatusTooManyRequests)
		return req, people.Person{}, false
	}
	actor := people.Actor(r.Context())
	req.Tab, _ = ids(r)
	if err := sse.ReadSignalsLimit(w, r, &req, c.body); err != nil || !validID(req.Tab) || actor.IsZero() || !editing.ValidID(r.PathValue("id")) {
		http.Error(w, "bad request", http.StatusBadRequest)
		return req, actor, false
	}
	if mustChange(w, actor) {
		return req, actor, false
	}
	return req, actor, true
}

// commit applies a commit (docs/editor.md, "Wire format"): 204 applied or
// applied before, 409 reset, removed or folded away (the next frame says
// which), 422 refused by a rule (the tab's editor row says why), 403 for
// a reader, 429 over the limit.
func (s *Server) commit(w http.ResponseWriter, r *http.Request) {
	s.commitWith(w, r, wiki.PauseEditor, func(by tabs.By, sid, id string, req editorRequest) (writer.ResultCommand, func() time.Duration) {
		c := &wiki.Commit{By: by, Session: sid, Tab: req.Tab, Page: id, Epoch: req.Epoch, Base: req.Base, Ref: req.Ref, Client: req.Client, Steps: req.Steps}
		return c, func() time.Duration { return c.Took }
	})
}

// commitWith runs the commit that build makes of a commit's payload, for
// any co-edited document (lith-coedit's collab): a page's, an issue's
// description. took is how long the writer spent on it; pause stops the
// tab's editor when the demo's guard refuses the commit (MP-14.1).
func (s *Server) commitWith(w http.ResponseWriter, r *http.Request, pause func(tx *writer.Tx, session, tab, id, msg string) error, build func(by tabs.By, sid, id string, req editorRequest) (cmd writer.ResultCommand, took func() time.Duration)) {
	req, actor, ok := s.decodeEditor(w, r, classEditBatch)
	if !ok {
		return
	}
	if req.Ref == "" || !validID(req.Ref) || !collab.ValidClient(req.Client) {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	c, took := build(tabs.By{Actor: actor, Op: req.Ref, At: time.Now()}, edge.SessionID(ctx), r.PathValue("id"), req)
	// The demo's guard: no edits during a reset (503), none from a blocked
	// guest (403, MP-14.2: the text stays in the browser). A resent commit
	// applies once by its ref (collab.Commit), so no op id is kept per
	// commit: at 100 commits a second they would hold 1.4 GB a day
	// (NFR-43.2).
	cmd := s.demo.Guard(actor, edge.ClientKey(r), c.(writer.Command)).(writer.ResultCommand)
	var res []byte
	err := validate(cmd)
	if err == nil {
		res, err = s.w.DoValue(ctx, cmd.ApplyResult)
	}
	if err != nil {
		var denial interface{ Denied() bool }
		if errors.As(err, &denial) && denial.Denied() {
			// MP-14.1: the tab's editor stops and says why (collab.Kind.Pause).
			sid, id, msg := edge.SessionID(ctx), r.PathValue("id"), "This change was not saved."
			if d := (*access.Denial)(nil); errors.As(err, &d) {
				msg = d.Msg
			}
			if err := s.w.Do(ctx, writer.Func(func(tx *writer.Tx) error { return pause(tx, sid, req.Tab, id, msg) })); err != nil {
				s.log.Debug("pause an editor", "err", err)
			}
			w.WriteHeader(http.StatusForbidden)
			return
		}
		// A failed write or the demo's reset: the tab hears why, the commit
		// (its ref the op) goes out again.
		s.failOp(w, r, action{Tab: req.Tab, By: tabs.By{Actor: actor, Op: req.Ref}}, err)
		return
	}
	CommitTimes.Observe(took())
	st := http.StatusNoContent
	if len(res) > 0 {
		st = collab.Answer(res[0]).Status()
	}
	w.WriteHeader(st)
}

// presence is an editing tab's selection, sent without waiting: the next
// one replaces it (MP-06.2).
func (s *Server) presence(w http.ResponseWriter, r *http.Request) {
	req, actor, ok := s.decodeEditor(w, r, classCaret)
	if !ok || s.paused(w, r, actor) {
		return
	}
	err := s.w.Send(wiki.Presence{
		Session: edge.SessionID(r.Context()), Tab: req.Tab, Page: r.PathValue("id"), Epoch: req.Epoch,
		Ack: req.Ack, V: req.V, Anchor: req.Anchor, Head: req.Head, Seq: req.Seq, At: time.Now(),
	})
	if err != nil {
		s.failAction(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// editorView is one editing tab's view (docs/editor.md): it patches the
// host with every commit after the tab's acknowledged version and the
// tab's state (the chips and comments are the page's shared views), so a skipped frame loses nothing (MP-05.9). Its
// arg is "<page>.<tab>"; only the tab's person may watch it.
func (s *Server) editorView(ctx context.Context, q sqlite.Querier, actor people.Person, arg string) (live.View, error) {
	page, tab, _ := strings.Cut(arg, ".")
	if !wiki.ValidID(page) || !validID(tab) {
		return live.View{}, access.ErrNotFound
	}
	if _, _, err := s.readable(ctx, q, actor, page); err != nil {
		return live.View{}, err
	}
	return live.View{
		// The person too: another who names the tab id gets a view of
		// their own, never the tab's (NFR-02.3).
		Key:    wiki.EditorView(page, tab) + "." + actor.ID,
		Topics: []string{wiki.DocTopic(page), wiki.PageTopic(page), wiki.EditorTopic(tab)},
		Render: timed(EditorRenders, func(ctx context.Context, tx *sql.Tx) (any, error) {
			host, err := editorHost(ctx, querier(ctx, tx), actor, page, tab)
			if err != nil {
				return nil, err
			}
			return patch(ctx, views.EditorHostEl(host))
		}),
	}, nil
}

// editorHost is the host element of a tab's frame.
func editorHost(ctx context.Context, q sqlite.Querier, actor people.Person, page, tab string) (views.EditorHost, error) {
	host := views.EditorHost{Page: page, Batches: "[]", State: "ok"}
	row, err := wiki.Editor(ctx, q, tab, actor.ID)
	if err != nil || row.ID != page {
		host.State = "reset" // the tab's row is gone: a reset, or a sweep
		return host, nil
	}
	host.Client, host.Epoch, host.Base, host.Refusal = row.Client, row.Epoch, row.Ack, row.Refusal
	paused, isPaused := collab.Paused(row.Refusal)
	if isPaused {
		// A pause the moderators lifted ends here: the editor resumes
		// (MP-14.1) without a reload.
		live.Depends(ctx, demo.ModerationTopic)
		if isPaused, err = demo.IsBlocked(ctx, q, actor.ID, time.Now()); err != nil {
			return host, err
		}
		host.Refusal = ""
		if isPaused {
			host.Refusal = paused
		}
	}
	p, err := wiki.PageByID(ctx, q, page)
	if err != nil || p.State != wiki.Current {
		host.State = "gone"
		return host, nil
	}
	h, err := wiki.HeadOf(ctx, q, page)
	if err != nil {
		return host, err
	}
	host.Head = h.Version
	if h.Epoch != row.Epoch {
		host.State = "reset"
		return host, nil
	}
	list, ok, err := wiki.Batches(ctx, q, page, h.Epoch, row.Ack, h.Version)
	if err != nil {
		return host, err
	}
	if !ok {
		host.State = "gap"
		return host, nil
	}
	b, err := json.Marshal(list)
	if err != nil {
		return host, err
	}
	host.Batches = string(b)
	if isPaused || !canIn(ctx, q, actor, access.EditIssues, p.Space) {
		host.State, host.Readonly = "readonly", true
	}
	return host, nil
}

// editorChipsView is what the chips, mentions and page links of a page's
// head show, shared by its editors of the same rights as the signal
// $_edchips, which each host's chips attribute follows: one render a
// commit for every tab.
func (s *Server) editorChipsView(ctx context.Context, q sqlite.Querier, actor people.Person, arg string) (live.View, error) {
	p, _, err := s.readable(ctx, q, actor, arg)
	if err != nil {
		return live.View{}, err
	}
	rt, err := readerRights(ctx, q, actor)
	if err != nil {
		return live.View{}, err
	}
	return live.View{
		Key:    "editchips:" + p.ID + ":" + rt.key(),
		Topics: []string{wiki.DocTopic(p.ID), wiki.ChipsTopic(p.ID), people.Topic},
		Render: timed(EditorRenders, func(ctx context.Context, tx *sql.Tx) (any, error) {
			q := querier(ctx, tx)
			h, err := wiki.HeadOf(ctx, q, p.ID)
			if err != nil {
				return nil, nil
			}
			can, err := rt.can(ctx, q)
			if err != nil {
				return nil, err
			}
			return chipsSignal(ctx, q, h.Doc, can)
		}),
	}, nil
}

// chipsSignal is the signal $_edchips of a head document's chips.
func chipsSignal(ctx context.Context, q sqlite.Querier, d prosemirror.Doc, can func(string) bool) ([]byte, error) {
	chips, err := chipsJSON(ctx, q, d, can)
	if err != nil {
		return nil, err
	}
	sig, _ := json.Marshal(map[string]string{"_edchips": chips})
	return sse.PatchSignals(sig, false), nil
}

// editorCommentsView is the inline comments' ranges at a page's head
// (FR-91), shared by its editors as $_edcomments, which each host's
// comments attribute follows; their version places them whichever frame
// comes first.
func (s *Server) editorCommentsView(ctx context.Context, q sqlite.Querier, actor people.Person, arg string) (live.View, error) {
	p, _, err := s.readable(ctx, q, actor, arg)
	if err != nil {
		return live.View{}, err
	}
	return live.View{
		Key:    "editcomments:" + p.ID,
		Topics: []string{wiki.DocTopic(p.ID), wiki.InlineTopic(p.ID)},
		Render: timed(EditorRenders, func(ctx context.Context, tx *sql.Tx) (any, error) {
			q := querier(ctx, tx)
			h, err := wiki.HeadOf(ctx, q, p.ID)
			if err != nil {
				return nil, nil
			}
			marks, err := commentsJSON(ctx, q, p.ID, h.Version)
			if err != nil {
				return nil, err
			}
			sig, _ := json.Marshal(map[string]string{"_edcomments": marks})
			return sse.PatchSignals(sig, false), nil
		}),
	}, nil
}

// caretsView is the carets of a page's editors (MP-06), shared by them
// all as the signal $_carets, which each host's carets attribute follows
// (each editor leaves out its own). Its watchers are the page's editing
// tabs: a tab that goes takes its caret with it (Presence).
func (s *Server) caretsView(ctx context.Context, q sqlite.Querier, actor people.Person, arg string) (live.View, error) {
	p, _, err := s.readable(ctx, q, actor, arg)
	if err != nil {
		return live.View{}, err
	}
	key := caretsKey(p.ID)
	return live.View{
		Key:      key,
		Topics:   []string{wiki.CaretsTopic(p.ID), people.Topic},
		Presence: true,
		Every:    10 * time.Second, // idle carets hide their names
		Render: timed(EditorRenders, func(ctx context.Context, tx *sql.Tx) (any, error) {
			q := querier(ctx, tx)
			rows, err := wiki.Editors(ctx, q, p.ID)
			if err != nil {
				return nil, err
			}
			return s.caretsSignal(ctx, q, key, rows)
		}),
	}, nil
}

// caretsSignal is the frame of a carets view (key): the signal $_carets
// with the carets of the editing tabs among rows that watch the view.
func (s *Server) caretsSignal(ctx context.Context, q sqlite.Querier, key string, rows []collab.EditorRow) ([]byte, error) {
	here := map[string]bool{}
	for _, id := range s.hub.Watchers(key) {
		_, tab, _ := strings.Cut(id, ".")
		here[tab] = true
	}
	var ids []string
	for _, r := range rows {
		ids = append(ids, r.Person)
	}
	who, err := people.Lookup(ctx, q, ids...)
	if err != nil {
		return nil, err
	}
	type caret struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Hue    int    `json:"hue"`
		V      int64  `json:"v"`
		Anchor int    `json:"anchor"`
		Head   int    `json:"head"`
		Idle   bool   `json:"idle"`
	}
	list := []caret{}
	now := time.Now()
	for _, r := range rows {
		if !here[r.Tab] {
			continue
		}
		pe := who[r.Person]
		list = append(list, caret{ID: r.Client, Name: pe.Name, Hue: pe.Hue, V: r.V, Anchor: r.Anchor, Head: r.Head, Idle: now.Sub(r.MovedAt) > 30*time.Second})
	}
	b, err := json.Marshal(list)
	if err != nil {
		return nil, err
	}
	sig, _ := json.Marshal(map[string]string{"_carets": string(b)})
	return sse.PatchSignals(sig, false), nil
}

// titleView brings the editors the page's title as $_wkTitle, which the
// title field takes while the person is not typing in it (FR-86.2).
func (s *Server) titleView(ctx context.Context, q sqlite.Querier, actor people.Person, arg string) (live.View, error) {
	p, _, err := s.readable(ctx, q, actor, arg)
	if err != nil {
		return live.View{}, err
	}
	return live.View{
		Key:    "pagetitle:" + p.ID,
		Topics: []string{wiki.PageTopic(p.ID)},
		Render: func(ctx context.Context, tx *sql.Tx) (any, error) {
			cur, err := wiki.PageByID(ctx, querier(ctx, tx), p.ID)
			if err != nil {
				return nil, nil
			}
			b, _ := json.Marshal(map[string]string{"_wkTitle": cur.Title})
			return sse.PatchSignals(b, false), nil
		},
	}, nil
}

// pick answers an editor's picker (FR-100.1, FR-67, FR-103.1): pages by
// title, people by name, issues by key or summary. It reads, never
// writes: simple matches for now; search brings ranked ones.
func (s *Server) pick(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, classRead) { // a read that runs as one types
		return
	}
	kind, text := r.URL.Query().Get("kind"), strings.TrimSpace(r.URL.Query().Get("q"))
	if r := []rune(text); len(r) > 100 {
		text = string(r[:100])
	}
	me := people.Actor(r.Context())
	ctx := r.Context()
	var items []views.PickItem
	err := s.db.View(ctx, func(tx *sql.Tx) error {
		if text == "" {
			return nil
		}
		low := strings.ToLower(text)
		switch kind {
		case "page":
			list, err := wiki.SearchPages(ctx, tx, text, 20)
			if err != nil {
				return err
			}
			for _, p := range list {
				if len(items) < 8 && canRead(ctx, tx, me, spaceOf(ctx, tx, p.ID)) == nil {
					items = append(items, views.PickItem{Kind: "page", ID: p.ID, Label: p.Title, Meta: p.SpaceName})
				}
			}
		case "person":
			list := `SELECT id FROM people WHERE instr(lower(display_name), ?) > 0 ORDER BY instr(lower(display_name), ?) != 1, display_name LIMIT 8`
			var in access.Scope
			if !s.demoOn { // DM-14.5: the accounts that may read the page or issue, no guests or seeded people
				list = `SELECT p.id FROM people p JOIN accounts a ON a.person_id = p.id WHERE a.status = 'active' AND instr(lower(p.display_name), ?) > 0
					ORDER BY instr(lower(p.display_name), ?) != 1, p.display_name LIMIT 200`
				var ok bool
				if in, ok = pickScope(ctx, tx, me, r.URL.Query().Get("in")); !ok {
					return nil
				}
			}
			rows, err := tx.QueryContext(ctx, list, low, low)
			if err != nil {
				return err
			}
			var ids []string
			for rows.Next() {
				var id string
				if err := rows.Scan(&id); err != nil {
					rows.Close()
					return err
				}
				ids = append(ids, id)
			}
			rows.Close()
			who, err := people.Lookup(ctx, tx, ids...)
			if err != nil {
				return err
			}
			for _, id := range ids {
				if len(items) == 8 {
					break
				}
				if !s.demoOn {
					if ok, err := access.Can(ctx, tx, who[id], access.Read, in); err != nil || !ok {
						continue
					}
				}
				items = append(items, views.PickItem{Kind: "person", ID: id, Label: who[id].Name})
			}
		case "issue":
			readable, err := tracker.Readable(ctx, tx, me)
			if err != nil {
				return err
			}
			ids, _ := json.Marshal(readable)
			rows, err := tx.QueryContext(ctx, `SELECT key, summary FROM issues WHERE deleted_at IS NULL AND project_id IN (SELECT value FROM json_each(?))
				AND (instr(lower(key), ?) > 0 OR instr(search, ?) > 0)
				ORDER BY instr(lower(key), ?) != 1, updated_at DESC LIMIT 8`, string(ids), low, low, low)
			if err != nil {
				return err
			}
			for rows.Next() {
				var it views.PickItem
				if err := rows.Scan(&it.ID, &it.Meta); err != nil {
					rows.Close()
					return err
				}
				it.Kind, it.Label = "issue", it.ID
				items = append(items, it)
			}
			rows.Close()
		}
		return nil
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if r.URL.Query().Get("as") == "json" { // the editor's link popover (FR-103.1)
		type found struct {
			ID    string `json:"id"`
			Label string `json:"label"`
			Meta  string `json:"meta,omitempty"`
		}
		list := make([]found, 0, len(items))
		for _, it := range items {
			list = append(list, found{it.ID, it.Label, it.Meta})
		}
		h := w.Header()
		h.Set("Content-Type", "application/json")
		h.Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(list)
		return
	}
	var buf bytes.Buffer
	if err := views.PickResults(items).Render(ctx, &buf); err != nil {
		s.fail(w, r, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	w.Write(sse.PatchElements(buf.Bytes()))
}

// pickScope is the space of the page or the project of the issue id names,
// when me may read it: whose readers a picker offers (DM-14.5).
func pickScope(ctx context.Context, q sqlite.Querier, me people.Person, id string) (access.Scope, bool) {
	if !tracker.ValidID(id) {
		return access.Scope{}, false
	}
	in := access.SpaceScope(spaceOf(ctx, q, id))
	if in.ID == "" {
		var project string
		if q.QueryRowContext(ctx, `SELECT project_id FROM issues WHERE id = ?`, id).Scan(&project) != nil {
			return access.Scope{}, false
		}
		in = access.ProjectScope(project)
	}
	ok, err := access.Can(ctx, q, me, access.Read, in)
	return in, err == nil && ok
}

func spaceOf(ctx context.Context, q sqlite.Querier, page string) string {
	p, err := wiki.PageByID(ctx, q, page)
	if err != nil {
		return ""
	}
	return p.Space
}

// WikiJobs runs the co-edited documents' background work until ctx ends,
// for pages and issue descriptions alike: every few seconds the versions
// that are due (CutDue, CutDescriptions: idle, the last editor gone,
// every 10 minutes), every 10 seconds the fold (NFR-43), every hour the
// sweep of editing tabs gone for a day. cmd/tickit runs it beside the
// sweep.
func (s *Server) WikiJobs(ctx context.Context) {
	cut := time.NewTicker(3 * time.Second)
	defer cut.Stop()
	// 20 editors at 5 characters a second commit about 7,000 times a
	// minute (benchmarks/RESULTS.md); 20 folds of FoldBatch every 10 s
	// take 24,000, each holding the writer a few milliseconds (NFR-43.3).
	fold := time.NewTicker(10 * time.Second)
	defer fold.Stop()
	sweep := time.NewTicker(time.Hour)
	defer sweep.Stop()
	do := func(cmd writer.Command) {
		if err := s.w.Do(ctx, cmd); err != nil && ctx.Err() == nil {
			s.log.Warn("wiki job", "err", err)
		}
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-cut.C:
			do(wiki.CutDue{At: time.Now(), Editing: s.Editing})
			do(tracker.CutDescriptions{At: time.Now(), Editing: s.EditingDescription})
		case <-fold.C:
			for range 20 { // at most FoldBatch events a command
				f := &wiki.Fold{At: time.Now()}
				do(f)
				if f.Deleted == 0 {
					break
				}
				s.metrics.folded.Add(float64(f.Deleted))
				s.metrics.foldSeconds.Observe(f.Took.Seconds())
			}
			for range 20 {
				f := &tracker.FoldDescriptions{At: time.Now()}
				do(f)
				if f.Deleted == 0 {
					break
				}
				s.metrics.folded.Add(float64(f.Deleted))
				s.metrics.foldSeconds.Observe(f.Took.Seconds())
			}
		case <-sweep.C:
			do(wiki.SweepEditors{At: time.Now()})
			do(tracker.SweepDescriptionEditors{At: time.Now()})
		}
	}
}

// Times keeps the newest durations of something, for its percentiles:
// the writer's time per commit (benchmarks/RESULTS.md).
type Times struct {
	mu   sync.Mutex
	list []time.Duration
	next int
	n    int64
	sum  time.Duration
}

// CommitTimes are the writer's times of the newest commits.
var CommitTimes = &Times{}

// EditorRenders are the render times of the editor's views: the editing
// tabs' own and the shared ones (carets, chips, comments), for the render
// time per commit of the load (benchmarks/RESULTS.md).
var EditorRenders = &Times{}

// timed records how long render takes in t.
func timed(t *Times, render func(ctx context.Context, tx *sql.Tx) (any, error)) func(ctx context.Context, tx *sql.Tx) (any, error) {
	return func(ctx context.Context, tx *sql.Tx) (any, error) {
		start := time.Now()
		defer func() { t.Observe(time.Since(start)) }()
		return render(ctx, tx)
	}
}

// Sum is the total of every duration observed.
func (t *Times) Sum() time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.sum
}

// Observe records a duration.
func (t *Times) Observe(d time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.list) < 100000 {
		t.list = append(t.list, d)
	} else {
		t.list[t.next] = d
		t.next = (t.next + 1) % len(t.list)
	}
	t.n++
	t.sum += d
}

// Percentiles returns how many were observed and the p50, p95 and max of
// the newest.
func (t *Times) Percentiles() (n int64, p50, p95, max time.Duration) {
	t.mu.Lock()
	list := slices.Clone(t.list)
	n = t.n
	t.mu.Unlock()
	if len(list) == 0 {
		return n, 0, 0, 0
	}
	slices.Sort(list)
	return n, list[len(list)/2], list[len(list)*95/100], list[len(list)-1]
}

// Reset forgets every duration.
func (t *Times) Reset() {
	t.mu.Lock()
	t.list, t.next, t.n, t.sum = nil, 0, 0, 0
	t.mu.Unlock()
}
