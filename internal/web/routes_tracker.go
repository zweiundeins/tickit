package web

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/a-h/templ"
	"github.com/zweiundeins/lith/live"
	"github.com/zweiundeins/lith/sqlite"
	"github.com/zweiundeins/lith/sse"
	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/demo"
	"github.com/zweiundeins/tickit/internal/demo/words"
	"github.com/zweiundeins/tickit/internal/docnodes"
	"github.com/zweiundeins/tickit/internal/markup"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/recent"
	"github.com/zweiundeins/tickit/internal/tabs"
	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/ui"
	"github.com/zweiundeins/tickit/internal/views"
	"github.com/zweiundeins/tickit/internal/wiki"
)

// routesTracker registers projects, workflows, issues, their comments, links and history (FR-01 to FR-38, FR-65 to FR-70).
// Register pages with s.get (with a probe URL for a pattern with wildcards:
// the test that GET never writes requests it), actions with s.post and
// s.decode, s.act or s.actResult, and views with s.views.Register.
func (s *Server) routesTracker() {
	// The probes name what TestGetNeverWrites's data holds (seedProbes):
	// WEB-1, WEB-2 deleted, WEB-3 moved to APP-1, and keys that name
	// nothing.
	s.get("GET /{key}", http.HandlerFunc(s.issuePage), "/WEB-1", "/web-1", "/WEB-2", "/WEB-3", "/APP-1", "/WEB-999", "/not-a-key")
	s.get("GET /ticket/{id}", http.HandlerFunc(s.oldIssueURL), "/ticket/"+ProbeIssue, "/ticket/nope")
	s.get("GET /dashboard/{id}", http.HandlerFunc(s.oldIssueURL), "/dashboard/"+ProbeIssue)
	s.views.RegisterWithPresenceOf("issue", s.issueView, issuePresence)
	s.views.Register("issue-at", s.issueAtView)
	s.views.Register("issue-typing", s.issueTypingView)
	s.post("POST /cmd/issues/create", s.createIssue)
	s.post("POST /cmd/issues/{id}/{field}", s.issueAction)
	s.get("GET /issues/link-page", http.HandlerFunc(s.pagePick), "/issues/link-page?q=plan", "/issues/link-page?q=")
	s.get("GET /issues/parents", http.HandlerFunc(s.parentPick), "/issues/parents?project=WEB&type=story&q=", "/issues/parents?project=WEB&type=subtask&q=web", "/issues/parents?project=NOPE&type=task&q=")
	s.get("GET /issues/labels", http.HandlerFunc(s.labelPick), "/issues/labels?project=WEB&q=&for=new", "/issues/labels?project=WEB&q=fr&for=is", "/issues/labels?project=NOPE&q=x&for=new")
}

// pickLimit is how many results a picker's search answers.
const pickLimit = 20

// pickOption is a result of a picker's search, as sb-select takes it.
type pickOption struct {
	Value       string `json:"value"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	Disabled    bool   `json:"disabled,omitempty"`
}

// parentPick answers the create dialog's parent picker: the issues of
// the project (by key) that may be the parent of an issue of the type,
// as tracker.ParentCandidates finds them for the text, in the signal
// $_new.pres. A project the person may not read has none.
func (s *Server) parentPick(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := people.Actor(ctx)
	qv := r.URL.Query()
	text := clip(qv.Get("q"), 100)
	list, err := s.db.ViewValue(ctx, func(tx *sql.Tx) ([]pickOption, error) {
		p, err := pickProject(ctx, tx, me, qv.Get("project"))
		if err != nil {
			return nil, nil
		}
		found, err := tracker.ParentCandidates(ctx, tx, p.ID, tracker.IssueType(qv.Get("type")), text, pickLimit)
		out := []pickOption{}
		for _, ref := range found {
			out = append(out, pickOption{Value: ref.Key, Label: ref.Summary, Description: ref.Key + " · " + ref.Type.Name()})
		}
		return out, err
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if list == nil {
		list = []pickOption{}
	}
	s.signals(w, map[string]any{"_new": map[string]any{"pres": list}})
}

// labelPick answers a label picker (the create dialog's, for=new, and
// the issue's, for=is): the project's labels that start with the text,
// then the text itself as a new label when it is one (FR-23) that no
// label has yet, or why it cannot be (the word list, DM-06.4), in the
// signal $_new.lres or $_is.lres.
func (s *Server) labelPick(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := people.Actor(ctx)
	qv := r.URL.Query()
	signal := map[string]string{"new": "_new", "is": "_is"}[qv.Get("for")]
	if signal == "" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	text := clip(qv.Get("q"), 100)
	list, err := s.db.ViewValue(ctx, func(tx *sql.Tx) ([]pickOption, error) {
		out := []pickOption{}
		p, err := pickProject(ctx, tx, me, qv.Get("project"))
		if err != nil {
			return out, nil
		}
		names, err := tracker.Labels(ctx, tx, p.ID, text)
		if err != nil {
			return nil, err
		}
		for _, n := range names {
			out = append(out, pickOption{Value: n, Label: n})
		}
		if l, ok := tracker.NormalizeLabel(text); ok && !slices.Contains(names, l) {
			if words.Blocked(l) {
				out = append(out, pickOption{Value: "", Label: l, Description: words.Refusal, Disabled: true})
			} else {
				out = append(out, pickOption{Value: l, Label: l, Description: "New label"})
			}
		}
		return out, nil
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.signals(w, map[string]any{signal: map[string]any{"lres": list}})
}

// pickProject is the project a picker's search names, by its key or its
// id, if the person may read it.
func pickProject(ctx context.Context, q sqlite.Querier, me people.Person, ref string) (tracker.Project, error) {
	if !tracker.ValidID(ref) {
		return readableProject(ctx, q, me, ref)
	}
	p, err := tracker.ProjectByID(ctx, q, ref)
	if err != nil {
		return p, err
	}
	if !can(ctx, q, me, access.Read, p.ID) {
		return p, access.ErrNotFound
	}
	return p, nil
}

// clip is a search's text, trimmed, at most n bytes of whole runes.
func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	for len(s) > n {
		_, size := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-size]
	}
	return s
}

// pagePick answers "Link page"'s search (FR-102): the first current pages
// whose title matches, of the spaces the person may read, as a patch of
// the list the issue's page shows them in.
func (s *Server) pagePick(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := people.Actor(ctx)
	text := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(text) > 100 {
		text = text[:100]
	}
	var list []wiki.PageRef
	err := s.db.View(ctx, func(tx *sql.Tx) error {
		if text == "" {
			return nil
		}
		found, err := wiki.SearchPages(ctx, tx, text, 20)
		if err != nil {
			return err
		}
		for _, p := range found {
			if len(list) < 8 && canRead(ctx, tx, me, spaceOf(ctx, tx, p.ID)) == nil {
				list = append(list, p)
			}
		}
		return nil
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var buf bytes.Buffer
	if err := views.PagePicks(list, text != "").Render(ctx, &buf); err != nil {
		s.fail(w, r, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	w.Write(sse.PatchElements(buf.Bytes(), sse.Patch{Mode: sse.Replace})) // the list is in data-ignore-morph
}

// ProbeIssue is the id of WEB-1 in the probes' data (seedProbes).
const ProbeIssue = "01920000-0000-7000-8000-0000000000a1"

// issueAgain is how often an issue's view renders without a change, so
// that its relative times move on ("5 minutes ago", NFR-51).
const issueAgain = 30 * time.Second

// issuePage is /WEB-12 (FR-12): the issue's page, matched without regard
// to case; another spelling or an old key redirects to the key now; an
// unknown key answers 404 with a search box, a deleted issue's key 410.
func (s *Server) issuePage(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if _, _, ok := tracker.ParseIssueKey(key); !ok {
		s.notFound(w, r)
		return
	}
	ctx := r.Context()
	actor := people.Actor(ctx)
	type found struct {
		k       tracker.KeyLookup
		by      string
		visible bool
	}
	f, err := s.db.ViewValue(ctx, func(tx *sql.Tx) (found, error) {
		k, err := tracker.IssueByKey(ctx, tx, key)
		if err != nil {
			return found{}, err
		}
		ok, err := access.Can(ctx, tx, actor, access.Read, access.ProjectScope(k.Project))
		if err != nil || !ok {
			return found{}, err
		}
		f := found{k: k, visible: true}
		if k.Deleted {
			p, err := people.Get(ctx, tx, k.DeletedBy)
			if err != nil {
				return f, err
			}
			f.by = p.Name
		}
		return f, nil
	})
	switch {
	case errors.Is(err, access.ErrNotFound) || err == nil && !f.visible:
		s.issueMissing(w, r, strings.ToUpper(key))
		return
	case err != nil:
		s.fail(w, r, err)
		return
	case f.k.Deleted && !(f.k.Hidden && access.SiteCan(actor, access.Moderate)):
		s.render(w, r, http.StatusGone, func(context.Context, sqlite.Querier) (Page, error) {
			return Page{Title: f.k.Key + " was deleted", Nav: "projects", Project: f.k.Project,
				Body: views.IssueGone(f.k.Key, f.by, f.k.DeletedAt.In(views.Zone).Format(ui.DateLayout))}, nil
		})
		return
	case f.k.Key != key:
		to := "/" + f.k.Key
		if r.URL.RawQuery != "" {
			to += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, to, http.StatusFound)
		return
	}
	s.render(w, r, http.StatusOK, func(ctx context.Context, q sqlite.Querier) (Page, error) {
		can, err := actorCan(ctx, q, actor)
		if err != nil {
			return Page{}, err
		}
		shown := commentsShown(r.URL.Query().Get("comments"))
		m, err := s.loadIssue(ctx, q, f.k.Issue, time.Now(), can, shown)
		if err != nil {
			return Page{}, err
		}
		view := "issue:" + m.ID
		if shown > tracker.CommentStep {
			view += "." + strconv.Itoa(shown)
		}
		edit, err := access.Can(ctx, q, actor, access.EditIssues, access.ProjectScope(m.ProjectID))
		if err != nil {
			return Page{}, err
		}
		hide, err := access.Can(ctx, q, actor, access.HideComment, access.ProjectScope(m.ProjectID))
		if err != nil {
			return Page{}, err
		}
		del := deletes(ctx, q, actor, []string{m.ProjectID})
		var moveTo []views.MoveProject
		if edit && !m.Project.Archived && m.Deleted.IsZero() && (del.All || len(del.Projects) > 0) {
			if moveTo, err = projectMoves(ctx, q, actor, m.ProjectID); err != nil {
				return Page{}, err
			}
		}
		return Page{
			Title:      m.Key + " " + m.Summary,
			Nav:        "projects",
			Project:    m.ProjectID,
			Views:      []string{view, "issue-desc:" + m.ID, "issue-typing:" + m.ID},
			Scripts:    []string{"editor/sb-rich-editor.min.js"},
			Components: issueComponents,
			Body: templ.Join(views.IssuePage(views.IssueFrameProps{
				Issue: &m, ID: m.ID, Key: m.Key, Me: actor.ID,
				ReadOnly: !edit || m.Project.Archived || !m.Deleted.IsZero(), Moderates: hide,
				Deletes: del, MoveTo: moveTo,
			}), views.Viewed(recent.Issue, m.ID)),
		}, nil
	})
}

// issueMissing is the 404 of an issue key that names nothing the person
// may see, with a search box (FR-12.2).
func (s *Server) issueMissing(w http.ResponseWriter, r *http.Request, key string) {
	s.render(w, r, http.StatusNotFound, func(context.Context, sqlite.Querier) (Page, error) {
		return Page{Title: "No issue " + key, Body: views.IssueNotFound(key)}, nil
	})
}

// oldIssueURL redirects tickit's old /ticket/<id> and /dashboard/<id> to
// the issue's one URL (FR-12.3).
func (s *Server) oldIssueURL(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !tracker.ValidID(id) {
		s.notFound(w, r)
		return
	}
	d, err := s.db.ViewValue(r.Context(), func(tx *sql.Tx) (tracker.Detail, error) {
		if _, err := readableIssue(r.Context(), tx, people.Actor(r.Context()), id); err != nil {
			return tracker.Detail{}, err // a key the person may not read stays unknown (NFR-01.2)
		}
		return tracker.IssueDetail(r.Context(), tx, id)
	})
	switch {
	case errors.Is(err, access.ErrNotFound):
		s.notFound(w, r)
	case err != nil:
		s.fail(w, r, err)
	default:
		http.Redirect(w, r, "/"+d.Key, http.StatusFound)
	}
}

// deletes is where actor may delete issues among projects, nil for those
// they may read (views.Deletes): the document shows "Delete issue" there
// only (FR-28.1).
func deletes(ctx context.Context, q sqlite.Querier, actor people.Person, projects []string) views.Deletes {
	if access.SiteCan(actor, access.Moderate) {
		return views.Deletes{All: true}
	}
	if projects == nil {
		var err error
		if projects, err = tracker.Readable(ctx, q, actor); err != nil {
			return views.Deletes{}
		}
	}
	var d views.Deletes
	for _, id := range projects {
		if can(ctx, q, actor, access.DeleteIssue, id) {
			d.Projects = append(d.Projects, id)
		}
	}
	return d
}

// readableIssue checks that actor may read the issue id, which exists
// and which no moderator hid unless actor moderates (as issuePage), and
// returns its project.
func readableIssue(ctx context.Context, q sqlite.Querier, actor people.Person, id string) (string, error) {
	if !tracker.ValidID(id) {
		return "", access.ErrNotFound
	}
	d, err := tracker.IssueDetail(ctx, q, id)
	if err != nil {
		return "", err
	}
	ok, err := access.Can(ctx, q, actor, access.Read, access.ProjectScope(d.ProjectID))
	if err != nil {
		return "", err
	}
	if !ok || d.Hidden && !seesHiddenIssues(actor) {
		return "", access.ErrNotFound
	}
	return d.ProjectID, nil
}

// seesHiddenIssues reports whether actor sees the issues moderators hid.
func seesHiddenIssues(actor people.Person) bool { return access.SiteCan(actor, access.Moderate) }

// hiddenKey keeps the renders of a hidden issue for moderators out of
// the views of everyone else.
func hiddenKey(actor people.Person) string {
	if seesHiddenIssues(actor) {
		return ":m"
	}
	return ""
}

func issueProject(ctx context.Context, q sqlite.Querier, id string) (string, error) {
	d, err := tracker.IssueDetail(ctx, q, id)
	if err != nil {
		return "", err
	}
	return d.ProjectID, nil
}

// issueView is the live view issue:<id>: every region of the issue's page
// and panel, for everyone who has it open (FR-13, MP-03), keyed by the
// reader's rights: what the chips of its comments show. Its presence row
// is the issue's (issuePresence). issue:<id>.<n> shows its n newest
// comments rather than tracker.CommentStep.
func (s *Server) issueView(ctx context.Context, q sqlite.Querier, actor people.Person, arg string) (live.View, error) {
	arg, n, more := strings.Cut(arg, ".")
	shown := tracker.CommentStep
	if more {
		if shown = commentsShown(n); n != strconv.Itoa(shown) || shown == tracker.CommentStep {
			return live.View{}, fmt.Errorf("%w: issue:%s.%s", errBadView, arg, n)
		}
		n = "." + n
	}
	project, err := readableIssue(ctx, q, actor, arg)
	if err != nil {
		return live.View{}, err
	}
	rt, err := readerRights(ctx, q, actor)
	if err != nil {
		return live.View{}, err
	}
	mod := seesHiddenIssues(actor)
	return live.View{
		Key:    "issue:" + arg + n + ":" + rt.key() + hiddenKey(actor),
		Topics: []string{tracker.IssueTopic(arg), people.Topic, tracker.ProjectTopic(project), tracker.HistoryTopic},
		Every:  issueAgain,
		Render: func(ctx context.Context, tx *sql.Tx) (any, error) {
			q := querier(ctx, tx)
			can, err := rt.can(ctx, q)
			if err != nil {
				return nil, err
			}
			m, err := s.loadIssue(ctx, q, arg, time.Now(), can, shown)
			if err != nil {
				return nil, err
			}
			if m.Hidden && !mod { // hidden while open: it leaves the page (DM-07.1)
				return patch(ctx, views.IssueHiddenRegions())
			}
			frame, err := patch(ctx, views.IssueRegions(m))
			if err != nil {
				return nil, err
			}
			return append(frame, sse.PatchSignals([]byte(`{"_is":{"max":`+strconv.FormatInt(m.Version, 10)+`}}`), false)...), nil
		},
	}, nil
}

// issuePresence is the presence row of an issue's views, whatever rights
// their keys name: issue:<id>, which the issue page's row shows.
func issuePresence(key string) string {
	id, _, _ := strings.Cut(strings.Split(key, ":")[1], ".")
	return "issue:" + id
}

// commentsShown is how many comments an issue's URL asks for
// (?comments=), in steps of tracker.CommentStep up to tracker.CommentMax.
func commentsShown(v string) int {
	n, _ := strconv.Atoi(v)
	return min(max(n/tracker.CommentStep*tracker.CommentStep, tracker.CommentStep), tracker.CommentMax)
}

// issueAtView is issue-at:<id>.<version>, the issue as it stood then
// (FR-70), keyed issue:<id>:at:<version>: tabs at one version share it.
func (s *Server) issueAtView(ctx context.Context, q sqlite.Querier, actor people.Person, arg string) (live.View, error) {
	id, v, ok := strings.Cut(arg, ".")
	version, err := strconv.ParseInt(v, 10, 64)
	if !ok || err != nil || version < 1 {
		return live.View{}, fmt.Errorf("%w: issue-at:%s", errBadView, arg)
	}
	if _, err := readableIssue(ctx, q, actor, id); err != nil {
		return live.View{}, err
	}
	rt, err := readerRights(ctx, q, actor)
	if err != nil {
		return live.View{}, err
	}
	mod, topics := seesHiddenIssues(actor), []string{people.Topic}
	if !mod {
		topics = append(topics, tracker.IssueTopic(id)) // a hide while it is open
	}
	return live.View{
		Key:    "issue:" + id + ":at:" + v + ":" + rt.key() + hiddenKey(actor),
		Topics: topics,
		Render: func(ctx context.Context, tx *sql.Tx) (any, error) {
			q := querier(ctx, tx)
			if !mod {
				if d, err := tracker.IssueDetail(ctx, q, id); err != nil || d.Hidden {
					return patch(ctx, views.IssueAsOfHidden())
				}
			}
			can, err := rt.can(ctx, q)
			if err != nil {
				return nil, err
			}
			a, err := loadIssueAt(ctx, q, id, version, time.Now(), can)
			if err != nil {
				return nil, err
			}
			return patch(ctx, views.IssueAsOfRegion(a))
		},
	}, nil
}

// issueTypingView is issue-typing:<id>: who types in the issue's fields
// now (MP-07). It renders every second, so an indicator goes 5 s after
// the last keystroke; equal frames are not sent.
func (s *Server) issueTypingView(ctx context.Context, q sqlite.Querier, actor people.Person, arg string) (live.View, error) {
	if _, err := readableIssue(ctx, q, actor, arg); err != nil {
		return live.View{}, err
	}
	return live.View{
		Key:    "issue-typing:" + arg,
		Topics: []string{tracker.TypingTopic(arg), people.Topic},
		Every:  time.Second,
		Render: func(ctx context.Context, tx *sql.Tx) (any, error) {
			q := querier(ctx, tx)
			list, err := tracker.Typing(ctx, q, arg, time.Now())
			if err != nil {
				return nil, err
			}
			ids := make([]string, len(list))
			for i, t := range list {
				ids[i] = t.Person
			}
			found, err := people.Lookup(ctx, q, ids...)
			if err != nil {
				return nil, err
			}
			return patch(ctx, views.IssueTypingRegions(views.Typing{Typists: list, People: found}))
		},
	}, nil
}

// loadIssue is the package's loadIssue with the server's assignee picker
// (DM-14.5).
func (s *Server) loadIssue(ctx context.Context, q sqlite.Querier, id string, now time.Time, can func(string) bool, shown int) (views.Issue, error) {
	m, err := loadIssue(ctx, q, id, now, can, shown)
	if err != nil || s.demoOn {
		return m, err
	}
	m.Assignable, err = s.assignable(ctx, q, m.ProjectID)
	return m, err
}

// loadIssue reads everything the issue's view shows, with its shown
// newest comments.
func loadIssue(ctx context.Context, q sqlite.Querier, id string, now time.Time, can func(string) bool, shown int) (views.Issue, error) {
	d, err := tracker.IssueDetail(ctx, q, id)
	if err != nil {
		return views.Issue{}, err
	}
	for i, l := range d.Links { // a linked issue of a project the reader may not read: neither key nor summary (NFR-01.2)
		if !can(l.Issue.ProjectID) {
			d.Links[i].Issue = l.Issue.Restrict()
		}
	}
	m := views.Issue{Detail: d, Now: now}
	if m.Pages, err = wiki.PagesMentioningIssue(ctx, q, id); err != nil { // FR-101
		return m, err
	}
	if m.LinkedPages, err = wiki.PagesLinkedToIssue(ctx, q, id); err != nil { // FR-102
		return m, err
	}
	m.Pages = slices.DeleteFunc(m.Pages, func(p wiki.PageRef) bool {
		return slices.ContainsFunc(m.LinkedPages, func(l wiki.PageRef) bool { return l.ID == p.ID })
	})
	for _, p := range m.LinkedPages {
		live.Depends(ctx, wiki.PageTopic(p.ID)) // a linked page's title
	}
	project := d.ProjectID
	live.Depends(ctx, tracker.ProjectTopic(project)) // the project it is in now, after a move
	if m.Statuses, err = tracker.Statuses(ctx, q, project); err != nil {
		return m, err
	}
	m.Workflow = tracker.WorkflowOf(m.Statuses) // the menu offers what the rules allow (FR-16.1, FR-37.1)
	if m.Sprints, err = tracker.Sprints(ctx, q, project); err != nil {
		return m, err
	}
	if m.Components, err = tracker.Components(ctx, q, project); err != nil {
		return m, err
	}
	if m.Assignable, err = tracker.Assignable(ctx, q, project, "", now); err != nil {
		return m, err
	}
	if m.Labels, err = tracker.Labels(ctx, q, project, ""); err != nil {
		return m, err
	}
	if m.Epics, err = tracker.Epics(ctx, q, project); err != nil {
		return m, err
	}
	if m.Others, err = tracker.Recent(ctx, q, project, tracker.PageSize); err != nil {
		return m, err
	}
	comments, count, err := tracker.NewestComments(ctx, q, id, shown)
	if err != nil {
		return m, err
	}
	m.CommentCount, m.ShownComments = count, shown
	if m.History, err = tracker.HistoryFor(ctx, q, id, can); err != nil {
		return m, err
	}
	m.Activity = tracker.Interleave(m.History, comments)
	ids := append([]string{d.Reporter, d.Assignee, d.DeletedBy}, d.Watchers...)
	for _, c := range comments {
		ids = append(ids, c.Author)
	}
	for _, e := range m.History {
		ids = append(ids, e.Actor)
	}
	if m.People, err = people.Lookup(ctx, q, ids...); err != nil {
		return m, err
	}
	res := &docResolver{ctx: ctx, q: q, people: m.People, can: can}
	if m.DescHTML, err = descHTML(ctx, q, id, d.Description, res); err != nil {
		return m, err
	}
	for _, c := range comments {
		vc := views.Comment{Comment: c}
		if vc.HTML, vc.Markup, err = renderDoc(c.Body, docnodes.As(docnodes.DocName("c", c.ID), res)); err != nil {
			return m, err
		}
		if strings.Contains(vc.HTML, ` id="h-`) {
			vc.FeedHTML, _, _ = renderDoc(c.Body, docnodes.As(docnodes.DocName("a", c.ID), res))
		}
		m.Comments = append(m.Comments, vc)
	}
	// The comments to edit show the names of the people they mention,
	// which the page turns back into ids when it sends them (FR-67.2).
	var named []string
	add := func(ids []string) {
		for _, id := range ids {
			if !slices.Contains(named, id) {
				named = append(named, id)
				m.Mentioned = append(m.Mentioned, m.People[id])
			}
		}
	}
	for i := range m.Comments {
		var ids []string
		m.Comments[i].Markup, ids = views.NamedMentions(m.Comments[i].Markup, m.People)
		add(ids)
	}
	return m, nil
}

// loadIssueAt reads an issue as it stood at a version (FR-70).
func loadIssueAt(ctx context.Context, q sqlite.Querier, id string, version int64, now time.Time, can func(string) bool) (views.IssueAsOf, error) {
	st, v, err := tracker.StateAt(ctx, q, id, version)
	if err != nil {
		return views.IssueAsOf{}, err
	}
	a := views.IssueAsOf{ID: id, Key: st.Key, State: st, Version: v, Now: now, Keys: map[string]string{}}
	if a.Changes, a.Latest, err = tracker.HistoryAtFor(ctx, q, id, v, can); err != nil {
		return a, err
	}
	ids := []string{st.Reporter, st.Assignee}
	for _, e := range a.Changes {
		ids = append(ids, e.Actor)
	}
	if a.Workflow, err = tracker.ProjectWorkflow(ctx, q, st.Project); err != nil {
		return a, err
	}
	if st.Parent != "" {
		if d, err := tracker.IssueDetail(ctx, q, st.Parent); err == nil {
			a.Keys[st.Parent] = d.Key
			if !can(d.ProjectID) {
				a.Keys[st.Parent] = tracker.RestrictedIssue
			}
		}
	}
	if a.People, err = people.Lookup(ctx, q, ids...); err != nil {
		return a, err
	}
	a.DescHTML, _, err = renderDoc(st.Description, docnodes.As(docnodes.DocName("d", id), &docResolver{ctx: ctx, q: q, people: a.People, can: can}))
	return a, err
}

// renderDoc renders a stored document as HTML and as markup; nil gives "".
func renderDoc(raw json.RawMessage, r docnodes.Resolver) (string, string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", "", nil
	}
	d, err := docnodes.ParseDoc(raw)
	if err != nil {
		return "", "", nil // a document the schema refuses shows as nothing, not as an error page
	}
	text, err := markup.Write(raw, nil)
	if err != nil {
		text = ""
	}
	html := docnodes.RenderHTML(d, r)
	if strings.TrimSpace(docnodes.Text(d)) == "" && !strings.Contains(html, "<img") {
		return "", text, nil
	}
	return html, text, nil
}

// docResolver answers what documents name, in the read they render in: an
// issue chip's issue as it is now, a mention's person by name, a page by
// its title.
type docResolver struct {
	ctx    context.Context
	q      sqlite.Querier
	people map[string]people.Person
	can    func(project string) bool // a chip of another project shows its key alone
}

func (r *docResolver) Issue(key string) (docnodes.Chip, bool) {
	ref, err := tracker.RefByKey(r.ctx, r.q, key)
	if err != nil || ref == nil {
		return docnodes.Chip{}, false
	}
	live.Depends(r.ctx, tracker.IssueTopic(ref.ID)) // in a render: the chip follows its issue
	now := docnodes.KeyNow(key, ref.Key)
	if !r.can(ref.ProjectID) {
		return docnodes.Chip{Restricted: true}, true
	}
	cat := string(ref.Category)
	switch {
	case ref.Attention:
		cat = "attention"
	case ref.Dropped:
		cat = "dropped"
	case ref.Category == tracker.InProgress:
		cat = "progress"
	}
	return docnodes.Chip{Summary: ref.Summary, Status: ref.StatusName, Category: cat, Type: string(ref.Type), Done: ref.Category == tracker.Done, Deleted: ref.Deleted, Key: now}, true
}

func (r *docResolver) Person(id string) (string, bool) {
	// An erased account's mentions say DeletedName, not the name the
	// document kept (NFR-27.1).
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

// Face is a mentioned person's face (FR-67.2), for one Person found.
func (r *docResolver) Face(id string) string {
	p, ok := r.people[id]
	if !ok || p.Kind == people.Deleted {
		return ""
	}
	return ui.FaceHTML(views.UIPerson(p))
}

// Page is a linked page's title while it is current; one in the trash or
// deleted shows as removed.
func (r *docResolver) Page(id string) (string, bool) {
	live.Depends(r.ctx, wiki.PageTopic(id))
	var title string
	if err := r.q.QueryRowContext(r.ctx, `SELECT title FROM pages WHERE id = ? AND state = 'current'`, id).Scan(&title); err != nil {
		return "", false
	}
	return title, true
}

// textResolver answers what a person's markup names while it is parsed:
// issues by key and people by id, unknown ones staying text.
type textResolver struct {
	ctx context.Context
	q   sqlite.Querier
}

func (r textResolver) Issue(key string) bool {
	ref, err := tracker.RefByKey(r.ctx, r.q, key)
	return err == nil && ref != nil
}

func (r textResolver) Person(id string) (string, bool) {
	if !people.ValidID(id) {
		return "", false
	}
	p, err := people.Get(r.ctx, r.q, id)
	if err != nil || p.Kind == people.Deleted {
		return "", false
	}
	return p.Name, true
}

func (textResolver) Page(string) (string, bool) { return "", false }
func (textResolver) Image(string) bool          { return false }

// parseText turns what a person typed into a document; empty text is the
// empty document, nil. A text over the limits is refused next to field.
func (s *Server) parseText(ctx context.Context, text string, mode markup.Mode) (json.RawMessage, error) {
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}
	return s.db.ViewValue(ctx, func(tx *sql.Tx) (json.RawMessage, error) {
		return markup.ParseMode(text, textResolver{ctx, tx}, mode)
	})
}

// issueRequest is the payload of every action on an issue's field: the
// version the page showed (MP-08.1), the value, and what it refers to (a
// comment's id, a link's type, add or remove).
type issueRequest struct {
	Payload
	Seen  int64  `json:"seen"`
	Value string `json:"value"`
	Ref   string `json:"ref"`
	// Reason is a moderator's reason for hiding a comment (DM-07.4).
	Reason string `json:"reason"`
}

// typingRequest is the payload of POST /cmd/issues/{id}/typing.
type typingRequest struct {
	Payload
	Field string `json:"field"`
	Stop  bool   `json:"stop"`
}

// issueAction is POST /cmd/issues/{id}/{field}: one change to an issue
// from its page or panel, through tabs.Act; the outcome travels on the
// tab's stream (MP-09). Unknown fields and malformed ids answer 400.
func (s *Server) issueAction(w http.ResponseWriter, r *http.Request) {
	id, field := r.PathValue("id"), r.PathValue("field")
	if field == "typing" {
		s.issueTyping(w, r, id)
		return
	}
	c := classField
	switch field {
	case "comment", "cedit":
		c = classComment
	case "subtask":
		c = classCreate
	}
	var req issueRequest
	a, ok := s.decode(w, r, c, &req)
	if !ok {
		return
	}
	if !tracker.ValidID(id) {
		http.Error(w, "bad issue id", http.StatusBadRequest)
		return
	}
	if field == "project" {
		s.moveIssue(w, r, a, id, req)
		return
	}
	cmd, err := s.issueCommand(r.Context(), a, id, field, req)
	if errors.Is(err, errField) {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err != nil {
		s.failOp(w, r, a, err)
		return
	}
	s.act(w, r, a, cmd)
}

// moveIssue moves an issue to the project whose key is the value (FR-29),
// with the status of the target's workflow in ref when it lacks the
// issue's, and sends the page to the issue's new key.
func (s *Server) moveIssue(w http.ResponseWriter, r *http.Request, a action, id string, req issueRequest) {
	if req.Ref != "" && !statusPattern.MatchString(req.Ref) {
		http.Error(w, "bad status", http.StatusBadRequest)
		return
	}
	project, ok := s.projectID(w, r, req.Value)
	if !ok {
		return
	}
	s.actResult(w, r, a, tracker.MoveToProject{By: a.By, Issue: id, Project: project, Status: req.Ref}, func(res []byte) string {
		var m map[string]string
		json.Unmarshal(res, &m)
		return "/" + m["key"]
	})
}

// projectMoves are the projects actor may move an issue of project to
// (FR-29): open ones they may edit issues in, but its own. Only who may
// delete the issue in project moves it out (tracker.MoveToProject).
func projectMoves(ctx context.Context, q sqlite.Querier, actor people.Person, project string) ([]views.MoveProject, error) {
	ids, err := tracker.Readable(ctx, q, actor)
	if err != nil {
		return nil, err
	}
	ps, err := tracker.Projects(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	var out []views.MoveProject
	for _, p := range ps {
		if p.ID == project || p.Archived || !can(ctx, q, actor, access.EditIssues, p.ID) {
			continue
		}
		st, err := tracker.Statuses(ctx, q, p.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, views.MoveProject{Key: p.Key, Name: p.Name, Statuses: st})
	}
	return out, nil
}

// errField is an action on a field the page has not.
var errField = errors.New("no such field")

// issueCommand is the command of an action on an issue's field.
func (s *Server) issueCommand(ctx context.Context, a action, id, field string, req issueRequest) (writer.Command, error) {
	by, v := a.By, req.Value
	stop := func(f string) tracker.SetTyping {
		return tracker.SetTyping{By: by, Issue: id, Field: f, Stop: true}
	}
	switch field {
	case "summary":
		return also{tracker.SetSummary{By: by, Issue: id, Seen: req.Seen, Summary: v}, stop(tracker.TypingSummary)}, nil
	case "type":
		return tracker.SetType{By: by, Issue: id, Seen: req.Seen, Type: tracker.IssueType(v)}, nil
	case "status":
		return tracker.SetStatus{By: by, Issue: id, Seen: req.Seen, Status: v}, nil
	case "priority":
		return tracker.SetPriority{By: by, Issue: id, Seen: req.Seen, Priority: tracker.Priority(v)}, nil
	case "assignee":
		if v == "me" {
			v = by.Actor.ID
		}
		if v != "" && !people.ValidID(v) {
			return nil, fmt.Errorf("%w: assignee", errField)
		}
		return tracker.Assign{By: by, Issue: id, Seen: req.Seen, Assignee: v}, nil
	case "parent":
		if v != "" && !tracker.ValidID(v) {
			return nil, fmt.Errorf("%w: parent", errField)
		}
		return tracker.SetParent{By: by, Issue: id, Seen: req.Seen, Parent: v}, nil
	case "due":
		return tracker.SetDue{By: by, Issue: id, Seen: req.Seen, Due: strings.TrimSpace(v)}, nil
	case "session": // FR-157.7
		return tracker.SetSession{By: by, Issue: id, Seen: req.Seen, Session: v}, nil
	case "points":
		n, ok := optInt(v)
		if !ok {
			return refuse(tracker.FieldPoints, "Story points are a number from 0 to 100."), nil
		}
		return tracker.SetPoints{By: by, Issue: id, Seen: req.Seen, Points: n}, nil
	case "estimate", "remaining":
		m, ok := ParseMinutes(v)
		if !ok {
			return refuse(field, "Write an estimate as 2h 30m, 45m or 3h."), nil
		}
		if field == "estimate" {
			return tracker.SetEstimate{By: by, Issue: id, Seen: req.Seen, Estimate: m}, nil
		}
		return tracker.SetRemaining{By: by, Issue: id, Seen: req.Seen, Remaining: m}, nil
	case "sprint":
		if v != "" && !tracker.ValidID(v) {
			return nil, fmt.Errorf("%w: sprint", errField)
		}
		return tracker.SetSprint{By: by, Issue: id, Seen: req.Seen, Sprint: v}, nil
	case "labels", "components":
		var add, remove []string
		switch req.Ref {
		case "add":
			add = []string{v}
		case "remove":
			remove = []string{v}
		default:
			return nil, fmt.Errorf("%w: add or remove", errField)
		}
		if field == "labels" {
			return tracker.SetLabels{By: by, Issue: id, Add: add, Remove: remove}, nil
		}
		return tracker.SetComponents{By: by, Issue: id, Add: add, Remove: remove}, nil
	case "watch":
		return toggleWatch{By: by, Issue: id}, nil
	case "link":
		t := tracker.LinkType(req.Ref)
		if !t.Valid() {
			return nil, fmt.Errorf("%w: link type", errField)
		}
		return linkByKey{By: by, Issue: id, Type: t, Key: v}, nil
	case "unlink":
		t := tracker.LinkType(req.Ref)
		if !t.Valid() || !tracker.ValidID(v) {
			return nil, fmt.Errorf("%w: link", errField)
		}
		return tracker.UnlinkIssues{By: by, Issue: id, Type: t, Other: v}, nil
	case "subtask":
		return subtask{By: by, Parent: id, Summary: v}, nil
	case "comment":
		body, err := s.parseText(ctx, v, markup.Comment)
		if err != nil {
			return refuse("comment", textProblem(err)), nil
		}
		if body == nil {
			return refuse("comment", "Write a comment first."), nil
		}
		return also{tracker.AddComment{By: by, Issue: id, Body: body}, stop(tracker.TypingComment)}, nil
	case "cedit", "cdelete", "chide":
		if !tracker.ValidID(req.Ref) {
			return nil, fmt.Errorf("%w: comment id", errField)
		}
		switch field {
		case "cdelete":
			return tracker.DeleteComment{By: by, Comment: req.Ref}, nil
		case "chide":
			if s.moderates(by.Actor) { // logged as on the moderation page (DM-07.4)
				action := demo.ActHide
				if v == "show" {
					action = demo.ActRestore
				}
				return demo.Moderate{By: by, Action: action, Kind: "comment", ID: req.Ref, Reason: req.Reason}, nil
			}
			return tracker.HideComment{By: by, Comment: req.Ref, Hidden: v != "show", Reason: req.Reason, Demo: s.demoOn}, nil
		}
		body, err := s.parseText(ctx, v, markup.Comment)
		if err != nil {
			return refuse("comment", textProblem(err)), nil
		}
		if body == nil {
			return refuse("comment", "A comment cannot be empty. Delete it instead."), nil
		}
		return tracker.EditComment{By: by, Comment: req.Ref, Body: body}, nil
	case "delete":
		return tracker.DeleteIssue{By: by, Issue: id}, nil
	case "pagelink", "pageunlink":
		if !tracker.ValidID(v) {
			return nil, fmt.Errorf("%w: page id", errField)
		}
		return linkPage{By: by, Issue: id, Page: v, Unlink: field == "pageunlink", Demo: s.demoOn}, nil
	}
	return nil, fmt.Errorf("%w %q", errField, field)
}

// textProblem says why a text was refused, for a person.
func textProblem(err error) string {
	msg := err.Error()
	if i := strings.Index(msg, ": "); strings.HasPrefix(msg, "line ") && i > 0 {
		msg = msg[i+2:]
	}
	if msg == "" {
		return "This text cannot be saved."
	}
	return "This text cannot be saved: " + msg + "."
}

// issueTyping is POST /cmd/issues/{id}/typing (MP-07): the actor types
// in a field now, or closed it. Rate-limited as a caret; sent without
// waiting, since the next keystroke replaces it, and with no outcome.
func (s *Server) issueTyping(w http.ResponseWriter, r *http.Request, id string) {
	var req typingRequest
	a, ok := s.decode(w, r, classCaret, &req)
	if !ok {
		return
	}
	cmd := tracker.SetTyping{By: a.By, Issue: id, Field: req.Field, Stop: req.Stop, Tab: a.Tab}
	if err := cmd.Validate(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if s.paused(w, r, a.By.Actor) {
		return
	}
	// The read right before it is sent: the command checks it again.
	if _, err := s.db.ViewValue(r.Context(), func(tx *sql.Tx) (string, error) { return readableIssue(r.Context(), tx, a.By.Actor, id) }); err != nil {
		s.failAction(w, r, err)
		return
	}
	if err := s.w.Send(cmd); err != nil {
		s.failAction(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// createRequest is the create dialog's payload (FR-10).
type createRequest struct {
	Payload
	Project     string `json:"project"`
	Type        string `json:"type"`
	Summary     string `json:"summary"`
	Description string `json:"description"`
	Priority    string `json:"priority"`
	Assignee    string `json:"assignee"`
	Labels      string `json:"labels"`
	Parent      string `json:"parent"`
	Status      string `json:"status"`
	Stay        bool   `json:"stay"`
}

var labelSep = regexp.MustCompile(`[\s,]+`)

// createIssue is POST /cmd/issues/create: a refusal stays next to its
// field with what the person typed (FR-10.4); a new issue sends the page
// to it ($_goto), or, on a page with the issue panel, opens it there.
func (s *Server) createIssue(w http.ResponseWriter, r *http.Request) {
	var req createRequest
	a, ok := s.decode(w, r, classCreate, &req)
	if !ok {
		return
	}
	cmd, err := s.createCommand(r.Context(), a, req)
	if err != nil {
		s.failOp(w, r, a, err)
		return
	}
	res, ok := s.run(w, r, a, cmd)
	switch {
	case !ok:
	case res.Denied:
		http.Error(w, "forbidden", http.StatusForbidden)
	case !res.OK:
		w.WriteHeader(http.StatusNoContent)
	default:
		var created struct{ ID, Key string }
		json.Unmarshal(res.Value, &created)
		if req.Stay {
			s.signals(w, map[string]any{"_new": map[string]any{"created": created.ID + " " + created.Key}})
			return
		}
		s.signals(w, map[string]any{"_goto": "/" + created.Key})
	}
}

// createCommand reads what the dialog names (a parent by key, the
// description's references) and returns the command, or the refusal of
// a field.
func (s *Server) createCommand(ctx context.Context, a action, req createRequest) (resultCommand, error) {
	if !tracker.ValidID(req.Project) {
		return refuse("project", "Pick a project."), nil
	}
	t := tracker.IssueType(req.Type)
	if !t.Valid() {
		return refuse(tracker.FieldType, "Pick one of Epic, Story, Task, Bug and Subtask."), nil
	}
	if req.Priority == "" {
		req.Priority = string(tracker.Medium)
	}
	assignee := req.Assignee
	if assignee == "me" {
		assignee = a.By.Actor.ID
	}
	if assignee != "" && !people.ValidID(assignee) {
		return refuse(tracker.FieldAssignee, "Pick a person from the list."), nil
	}
	if req.Status != "" && !validStatusID(req.Status) {
		return refuse(tracker.FieldStatus, "This project's workflow has no such status."), nil
	}
	cmd := tracker.CreateIssue{By: a.By, Project: req.Project, Type: t, Summary: req.Summary,
		Priority: tracker.Priority(req.Priority), Assignee: assignee, Status: req.Status}
	if parent := strings.TrimSpace(req.Parent); parent != "" {
		ref, err := s.db.ViewValue(ctx, func(tx *sql.Tx) (*tracker.IssueRef, error) { return readableRef(ctx, tx, a.By.Actor, parent) })
		if err != nil {
			return nil, err
		}
		if ref == nil {
			return refuse(tracker.FieldParent, "No issue has the key "+strings.ToUpper(parent)+"."), nil
		}
		cmd.Parent = ref.ID
	}
	for _, l := range labelSep.Split(req.Labels, -1) {
		if l != "" {
			cmd.Labels = append(cmd.Labels, l)
		}
	}
	body, err := s.parseText(ctx, req.Description, markup.Text)
	if err != nil {
		return refuse(tracker.FieldDescription, textProblem(err)), nil
	}
	cmd.Description = body
	return cmd, nil
}

var statusID = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

func validStatusID(s string) bool { return statusID.MatchString(s) }

// createDialog is the header's create dialog for a person (FR-10.1), on
// every page, with project preselected: the page's (Page.Project), else
// their first.
func (s *Server) createDialog(ctx context.Context, q sqlite.Querier, actor people.Person, project string) (templ.Component, error) {
	readable, err := tracker.Readable(ctx, q, actor)
	if err != nil {
		return nil, err
	}
	all, err := tracker.Projects(ctx, q, readable)
	if err != nil {
		return nil, err
	}
	p := views.CreateIssueProps{}
	for _, pr := range all {
		if pr.Archived {
			continue
		}
		ok, err := access.Can(ctx, q, actor, access.EditIssues, access.ProjectScope(pr.ID))
		if err != nil {
			return nil, err
		}
		if ok {
			p.Projects = append(p.Projects, pr)
		}
	}
	for _, pr := range p.Projects {
		if pr.ID == project || p.Project == "" {
			p.Project = pr.ID
		}
	}
	if p.Project != "" {
		if p.People, err = s.assignable(ctx, q, p.Project); err != nil {
			return nil, err
		}
	}
	return views.CreateIssueDialog(p), nil
}

// optInt reads an optional whole number: "" is none.
func optInt(s string) (*int, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, true
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return nil, false
	}
	return &n, true
}

var estimateRe = regexp.MustCompile(`^(?:(\d+(?:[.,]\d+)?)\s*h)?\s*(?:(\d+)\s*m)?$`)

// ParseMinutes reads an estimate as a person writes it: "2h 30m", "45m",
// "3h", "1.5h", or a bare number of hours; "" is none (FR-26).
func ParseMinutes(s string) (*int, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return nil, true
	}
	if h, err := strconv.ParseFloat(strings.ReplaceAll(s, ",", "."), 64); err == nil {
		if h < 0 || h > 1e6 {
			return nil, false
		}
		m := int(h*60 + 0.5)
		return &m, true
	}
	g := estimateRe.FindStringSubmatch(s)
	if g == nil || g[1] == "" && g[2] == "" {
		return nil, false
	}
	m := 0
	if g[1] != "" {
		h, _ := strconv.ParseFloat(strings.ReplaceAll(g[1], ",", "."), 64)
		if h > 1e6 {
			return nil, false
		}
		m += int(h*60 + 0.5)
	}
	if g[2] != "" {
		n, err := strconv.Atoi(g[2])
		if err != nil || n > 1e6 {
			return nil, false
		}
		m += n
	}
	return &m, true
}

// refusal refuses an action next to a field before any command runs, as
// a command's refusal would: tabs.Act records it as the outcome.
type refusal struct{ field, msg string }

func refuse(field, msg string) refusal { return refusal{field, msg} }

func (r refusal) Apply(*writer.Tx) error                 { return tabs.Refuse(r.field, r.msg) }
func (r refusal) ApplyResult(*writer.Tx) ([]byte, error) { return nil, tabs.Refuse(r.field, r.msg) }

// also runs a command, then, if it went through, a second one: an edit
// ends its typing indicator at once (MP-07.4).
type also struct {
	cmd  writer.Command
	then writer.Command
}

func (c also) Validate() error {
	for _, x := range []writer.Command{c.cmd, c.then} {
		if v, ok := x.(interface{ Validate() error }); ok {
			if err := v.Validate(); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c also) Apply(tx *writer.Tx) error {
	if err := c.cmd.Apply(tx); err != nil {
		return err
	}
	return c.then.Apply(tx)
}

// toggleWatch starts the actor watching an issue, or stops it (FR-27.1),
// from what the issue's watchers are when it runs.
type toggleWatch struct {
	By    tabs.By
	Issue string
}

func (c toggleWatch) Apply(tx *writer.Tx) error {
	list, err := tracker.Watchers(context.Background(), tx, c.Issue)
	if err != nil {
		return err
	}
	watching := false
	for _, p := range list {
		watching = watching || p == c.By.Actor.ID
	}
	return tracker.Watch{By: c.By, Issue: c.Issue, Watch: !watching}.Apply(tx)
}

// linkByKey links an issue to the one a key names (FR-22.1).
type linkByKey struct {
	By    tabs.By
	Issue string
	Type  tracker.LinkType
	Key   string
}

func (c linkByKey) Apply(tx *writer.Tx) error {
	if _, err := readableIssue(tx.Context(), tx, c.By.Actor, c.Issue); err != nil {
		return err // the issue first: a refusal of the key tells nothing of it
	}
	key, _, _ := strings.Cut(strings.TrimSpace(c.Key), " ")
	ref, err := readableRef(tx.Context(), tx, c.By.Actor, key)
	if err != nil {
		return err
	}
	if ref == nil {
		return tabs.Refuse(tracker.FieldLinks, "No issue has the key "+strings.ToUpper(key)+".")
	}
	return tracker.LinkIssues{By: c.By, Issue: c.Issue, Type: c.Type, Other: ref.ID}.Apply(tx)
}

// linkPage links a page the actor may read to an issue, or unlinks it
// (FR-102): the tracker checks the issue's right, this the page's.
type linkPage struct {
	By     tabs.By
	Issue  string
	Page   string
	Unlink bool
	Demo   bool // the server runs the demo (DM-12.5)
}

func (c linkPage) Apply(tx *writer.Tx) error {
	if _, err := readableIssue(tx.Context(), tx, c.By.Actor, c.Issue); err != nil {
		return err
	}
	title := ""
	switch p, _, err := readablePage(tx.Context(), tx, c.By.Actor, c.Page, c.Demo); {
	case err == nil && p.State == wiki.Current:
		title = p.Title
	case c.Unlink && (err == nil || errors.Is(err, access.ErrNotFound)):
	case err == nil || errors.Is(err, access.ErrNotFound):
		return tabs.Refuse(tracker.FieldPages, "No such page.")
	default:
		return err
	}
	return tracker.LinkPage{By: c.By, Issue: c.Issue, Page: c.Page, Title: title, Unlink: c.Unlink}.Apply(tx)
}

// A subtask is a new issue for the demo's cap (DM-04.3).
func init() {
	demo.CountCreations(func(cmd writer.Command) string {
		if _, ok := cmd.(subtask); ok {
			return demo.CapIssue
		}
		return ""
	})
}

// readableRef is the issue a key names, nil for none or for one the
// actor may not read: a refusal tells no more than for an unknown key.
func readableRef(ctx context.Context, q sqlite.Querier, actor people.Person, key string) (*tracker.IssueRef, error) {
	ref, err := tracker.RefByKey(ctx, q, key)
	if err != nil || ref == nil {
		return ref, err
	}
	if _, err := readableIssue(ctx, q, actor, ref.ID); errors.Is(err, access.ErrNotFound) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	return ref, nil
}

// subtask adds a subtask to an issue, with the next number of its
// project (FR-21.1).
type subtask struct {
	By      tabs.By
	Parent  string
	Summary string
}

func (c subtask) Apply(tx *writer.Tx) error {
	project, err := issueProject(context.Background(), tx, c.Parent)
	if err != nil {
		return err
	}
	return tracker.CreateIssue{By: c.By, Project: project, Type: tracker.Subtask, Summary: c.Summary, Parent: c.Parent}.Apply(tx)
}
