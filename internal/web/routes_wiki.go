package web

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/a-h/templ"
	"github.com/zweiundeins/lith/live"
	"github.com/zweiundeins/lith/sqlite"
	"github.com/zweiundeins/lith/sse"
	"github.com/zweiundeins/lith/writer"
	"github.com/zweiundeins/prosemirror-go"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/demo"
	"github.com/zweiundeins/tickit/internal/docnodes"
	"github.com/zweiundeins/tickit/internal/images"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/recent"
	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/ui"
	"github.com/zweiundeins/tickit/internal/views"
	"github.com/zweiundeins/tickit/internal/wiki"
)

// routesWiki registers spaces, pages, versions, page comments, templates
// and the trash (FR-75 to FR-105). Pages:
//
//	/spaces                              the spaces (FR-75)
//	/spaces/{key}                        a space: its home page beside its tree
//	/spaces/{key}/pages/{id}/{slug}      a page; the slug only reads well (titles change)
//	/spaces/{key}/pages/{id}/edit        the editor (routes_editor.go)
//	/spaces/{key}/pages/{id}/history     its versions (FR-87.2)
//	/spaces/{key}/pages/{id}/versions/n  a version (FR-87.3)
//	/spaces/{key}/pages/{id}/compare     two versions compared (FR-88)
//	/spaces/{key}/trash                  the trash (FR-94)
//	/pages/{id}                          a page link's address: redirects
//	/labels/{label}                      pages and issues with a label (FR-93)
//	/img/lib/{id}                        an image of the library (FR-84), or an uploaded one (FR-85)
func (s *Server) routesWiki() {
	const probeID = "0192d000-0000-7000-8000-000000000001"
	s.get("GET /spaces", http.HandlerFunc(s.spacesPage))
	s.get("GET /spaces/{key}", http.HandlerFunc(s.spaceHome), "/spaces/ENG", "/spaces/nope")
	s.get("GET /spaces/{key}/pages/{id}", http.HandlerFunc(s.pagePage), "/spaces/ENG/pages/"+probeID)
	s.get("GET /spaces/{key}/pages/{id}/{slug}", http.HandlerFunc(s.pagePage), "/spaces/ENG/pages/"+probeID+"/a-page", "/spaces/ENG/pages/nope/x")
	s.get("GET /spaces/{key}/pages/{id}/history", http.HandlerFunc(s.historyPage), "/spaces/ENG/pages/"+probeID+"/history")
	s.get("GET /spaces/{key}/pages/{id}/versions/{n}", http.HandlerFunc(s.versionPage), "/spaces/ENG/pages/"+probeID+"/versions/1")
	s.get("GET /spaces/{key}/pages/{id}/compare", http.HandlerFunc(s.comparePage), "/spaces/ENG/pages/"+probeID+"/compare?from=1&to=2")
	s.get("GET /spaces/{key}/trash", http.HandlerFunc(s.trashPage), "/spaces/ENG/trash")
	s.get("GET /spaces/{key}/tree", http.HandlerFunc(s.treeChildren), "/spaces/ENG/tree?parent="+probeID, "/spaces/ENG/tree?parent=nope")
	s.get("GET /pages/{id}", http.HandlerFunc(s.pageRedirect), "/pages/"+probeID)
	s.get("GET /pages/{id}/edit", http.HandlerFunc(s.pageRedirect), "/pages/"+probeID+"/edit")
	s.get("GET /labels/{label}", http.HandlerFunc(s.labelPage), "/labels/release")
	s.get("GET /img/lib/{id}", http.HandlerFunc(s.libraryImage), "/img/lib/architecture-overview", "/img/lib/nope", "/img/lib/up-aaaaaaaaaaaaaaaaaaaaaaaaaa")

	s.post("POST /cmd/spaces/create", s.createSpace)
	s.post("POST /cmd/pages/create", s.createPage)
	s.post("POST /cmd/pages/rename", s.renamePage)
	s.post("POST /cmd/pages/move", s.movePage)
	s.post("POST /cmd/pages/labels", s.setLabels)
	s.post("POST /cmd/pages/watch", s.watchPage)
	s.post("POST /cmd/pages/trash", s.trashPageAction)
	if s.demoOn { // a moderator's (DM-07, DM-12.3)
		s.post("POST /cmd/pages/hide", s.hidePage)
	}
	s.post("POST /cmd/pages/restore", s.restorePage)
	s.post("POST /cmd/pages/delete", s.onPage(func(a action, page string) writer.Command { return wiki.DeletePage{By: a.By, Page: page} }))
	s.post("POST /cmd/pages/save-version", s.saveVersion)
	s.post("POST /cmd/pages/restore-version", s.restoreVersion)
	s.post("POST /cmd/pages/comment", s.addComment)
	s.post("POST /cmd/pages/comment/edit", s.editComment)
	s.post("POST /cmd/pages/comment/delete", s.deleteComment)
	s.post("POST /cmd/pages/comment/hide", s.hideComment)

	s.views.Register("spaces", s.spacesView)
	s.views.Register("page", s.pageHeadView)
	s.views.Register("pagedoc", s.readerView)
	s.views.Register("pagepeople", s.pagePeopleView)
	s.views.RegisterWithPresenceOf("tree", s.treeView, treePresence)
	s.views.Register("history", s.historyView)
	s.views.Register("trash", s.trashView)
}

// canRead answers access.ErrNotFound for a space the actor may not read.
func canRead(ctx context.Context, q sqlite.Querier, actor people.Person, space string) error {
	ok, err := access.Can(ctx, q, actor, access.Read, access.SpaceScope(space))
	switch {
	case err != nil:
		return err
	case !ok:
		return access.ErrNotFound
	}
	return nil
}

func canIn(ctx context.Context, q sqlite.Querier, actor people.Person, r access.Right, space string) bool {
	ok, _ := access.Can(ctx, q, actor, r, access.SpaceScope(space))
	return ok
}

// readable is a page the actor may read, with its space.
func (s *Server) readable(ctx context.Context, q sqlite.Querier, actor people.Person, id string) (wiki.Page, wiki.Space, error) {
	return readablePage(ctx, q, actor, id, s.demoOn)
}

// readablePage is readable, with the demo's moderation on or off.
func readablePage(ctx context.Context, q sqlite.Querier, actor people.Person, id string, demoOn bool) (wiki.Page, wiki.Space, error) {
	p, err := wiki.PageByID(ctx, q, id)
	if err != nil {
		return p, wiki.Space{}, err
	}
	sp, err := wiki.SpaceByID(ctx, q, p.Space)
	if err != nil {
		return p, sp, err
	}
	if demoOn && p.State == wiki.Trashed && !access.SiteCan(actor, access.Moderate) {
		// A page a moderator hid shows to staff alone (DM-07.1, DM-12.5).
		staff, err := people.Staff(ctx, q, p.TrashedBy)
		if err != nil {
			return p, sp, err
		}
		if staff {
			return p, sp, access.ErrNotFound
		}
	}
	return p, sp, canRead(ctx, q, actor, sp.ID)
}

// The spaces.

func (s *Server) spacesPage(w http.ResponseWriter, r *http.Request) {
	me := people.Actor(r.Context())
	s.render(w, r, http.StatusOK, func(ctx context.Context, q sqlite.Querier) (Page, error) {
		list, err := readableSpaces(ctx, q, me)
		if err != nil {
			return Page{}, err
		}
		return Page{Title: "Spaces", Nav: "spaces", Views: []string{"spaces:"}, Body: views.Spaces(views.SpacesProps{
			Spaces: list, CanCreate: access.SiteCan(me, access.CreateScope), Now: time.Now(),
		})}, nil
	})
}

func readableSpaces(ctx context.Context, q sqlite.Querier, me people.Person) ([]wiki.Space, error) {
	all, err := wiki.Spaces(ctx, q)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(sp wiki.Space) bool { return canRead(ctx, q, me, sp.ID) != nil }), nil
}

// spacesView is the list of the open spaces, the same for everyone.
func (s *Server) spacesView(ctx context.Context, q sqlite.Querier, actor people.Person, arg string) (live.View, error) {
	return live.View{
		Key:    "spaces",
		Topics: []string{wiki.SpacesTopic, wiki.PagesTopic},
		Render: func(ctx context.Context, tx *sql.Tx) (any, error) {
			all, err := wiki.Spaces(ctx, querier(ctx, tx))
			if err != nil {
				return nil, err
			}
			all = slices.DeleteFunc(all, func(sp wiki.Space) bool { return !sp.Open })
			return patch(ctx, views.SpacesRegion(all, time.Now()))
		},
	}, nil
}

type createSpaceRequest struct {
	Payload
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// createSpace creates an open space (FR-76) and goes to it.
func (s *Server) createSpace(w http.ResponseWriter, r *http.Request) {
	var req createSpaceRequest
	a, ok := s.decode(w, r, classCreateScope, &req)
	if !ok {
		return
	}
	s.actResult(w, r, a, wiki.CreateSpace{By: a.By, Key: req.Key, Name: req.Name, Description: req.Description, Open: true}, func(res []byte) string {
		var m map[string]string
		json.Unmarshal(res, &m)
		return "/spaces/" + m["key"]
	})
}

// A space and its pages.

// errRedirect sends the browser elsewhere: a page whose address changed.
type errRedirect struct{ to string }

func (e errRedirect) Error() string { return "redirect to " + e.to }

// renderOrRedirect is render, with a redirect for a build that answers
// errRedirect.
func (s *Server) renderOrRedirect(w http.ResponseWriter, r *http.Request, build func(ctx context.Context, q sqlite.Querier) (Page, error)) {
	var to string
	s.db.View(r.Context(), func(tx *sql.Tx) error {
		var re errRedirect
		if _, err := build(r.Context(), tx); errors.As(err, &re) {
			to = re.to
		}
		return nil
	})
	if to != "" {
		http.Redirect(w, r, to, http.StatusFound)
		return
	}
	s.render(w, r, http.StatusOK, build)
}

func (s *Server) spaceHome(w http.ResponseWriter, r *http.Request) {
	me := people.Actor(r.Context())
	s.renderOrRedirect(w, r, func(ctx context.Context, q sqlite.Querier) (Page, error) {
		sp, err := wiki.SpaceByKey(ctx, q, r.PathValue("key"))
		if err != nil {
			return Page{}, err
		}
		if sp.Key != r.PathValue("key") {
			return Page{}, errRedirect{"/spaces/" + sp.Key}
		}
		if err := canRead(ctx, q, me, sp.ID); err != nil {
			return Page{}, err
		}
		p, err := wiki.PageByID(ctx, q, sp.Home)
		if err != nil {
			return Page{}, err
		}
		return s.pageView(ctx, q, me, p, sp, "home", feedFrom(r), shownOf(r, "comments"), r.URL.Query().Get("trashed"))
	})
}

func (s *Server) pagePage(w http.ResponseWriter, r *http.Request) {
	me := people.Actor(r.Context())
	s.renderOrRedirect(w, r, func(ctx context.Context, q sqlite.Querier) (Page, error) {
		p, sp, err := s.readable(ctx, q, me, r.PathValue("id"))
		if err != nil {
			return Page{}, err
		}
		if url := wiki.PageURL(sp.Key, p.ID, p.Title); r.URL.Path != url {
			return Page{}, errRedirect{url}
		}
		return s.pageView(ctx, q, me, p, sp, "", 0, shownOf(r, "comments"), r.URL.Query().Get("trashed"))
	})
}

// pageRedirect sends a page link (/pages/<id>) to the page's address.
func (s *Server) pageRedirect(w http.ResponseWriter, r *http.Request) {
	me := people.Actor(r.Context())
	var to string
	err := s.db.View(r.Context(), func(tx *sql.Tx) error {
		p, sp, err := s.readable(r.Context(), tx, me, r.PathValue("id"))
		if err != nil {
			return err
		}
		to = wiki.PageURL(sp.Key, p.ID, p.Title)
		if strings.HasSuffix(r.URL.Path, "/edit") {
			to = wiki.EditURL(sp.Key, p.ID)
		}
		return nil
	})
	if err != nil {
		s.notFound(w, r)
		return
	}
	http.Redirect(w, r, to, http.StatusFound)
}

// pageView is a page in view (FR-80), and the views its stream watches.
// trashed names a page of the space the viewer's tab just moved to the
// trash, which the page then says (FR-94.1).
func (s *Server) pageView(ctx context.Context, q sqlite.Querier, me people.Person, p wiki.Page, sp wiki.Space, section string, from, shown int, trashed string) (Page, error) {
	props, err := s.pageProps(ctx, q, me, p, sp)
	if err != nil {
		return Page{}, err
	}
	if trashed != "" {
		if t, tsp, err := s.readable(ctx, q, me, trashed); err == nil && tsp.ID == sp.ID && t.State == wiki.Trashed {
			props.Trashed = &t
		}
	}
	rt, err := readerRights(ctx, q, me)
	if err != nil {
		return Page{}, err
	}
	lf, err := readerLists(ctx, q, rt, p.CreatedBy, 0)
	if err != nil {
		return Page{}, err
	}
	if props.Body, err = s.readerHTML(ctx, q, p.ID, lf); err != nil {
		return Page{}, err
	}
	if props.Refs, err = pageRefs(ctx, q, p.ID, lf.can); err != nil {
		return Page{}, err
	}
	if props.Comments, props.OlderComments, err = comments(ctx, q, p.ID, shown, lf.can); err != nil {
		return Page{}, err
	}
	if props.Mentionable, err = s.mentionable(ctx, q, sp.ID); err != nil {
		return Page{}, err
	}
	sidebar, create, err := s.sidebar(ctx, q, sp, p.ID, section)
	if err != nil {
		return Page{}, err
	}
	if props.Inline, err = s.inlineItems(ctx, q, p.ID, lf.can); err != nil {
		return Page{}, err
	}
	pageViews := []string{shownSpec("page", p.ID, shown), "pagedoc:" + p.ID, "inline:" + p.ID, "pagepeople:" + p.ID, "tree:" + p.ID}
	scripts := []string{inlineScript, views.TreeScript}
	components := []string{"copy-button", "tree", "toc"}
	if section == "home" {
		feed, err := s.ScopeActivity(ctx, q, access.SpaceScope(sp.ID), from, time.Now())
		if err != nil {
			return Page{}, err
		}
		props.Activity = views.Activity(feed)
		pageViews = append(pageViews, views.FeedSpec(feed.Kind, feed.Scope, feed.From))
		scripts, components = append(scripts, views.FeedScript), append(components, feedComponents...)
	}
	return Page{
		Title: p.Title, Nav: "spaces", Sidebar: sidebar, SidebarLabel: "Space",
		Views:      pageViews,
		Scripts:    scripts,
		Components: components,
		Body:       withCreate(templ.Join(views.WikiPage(props), views.Viewed(recent.Page, p.ID)), create),
	}, nil
}

// pageProps is what every view of a page shows: its head, the viewer's
// rights, the dialogs' choices.
func (s *Server) pageProps(ctx context.Context, q sqlite.Querier, me people.Person, p wiki.Page, sp wiki.Space) (views.PageProps, error) {
	head, err := s.pageHead(ctx, q, p, sp)
	if err != nil {
		return views.PageProps{}, err
	}
	watching, err := wiki.Watching(ctx, q, p.ID, me.ID)
	if err != nil {
		return views.PageProps{}, err
	}
	watchers, err := wiki.Watchers(ctx, q, p.ID)
	if err != nil {
		return views.PageProps{}, err
	}
	labels, err := wiki.SpaceLabels(ctx, q, sp.ID)
	if err != nil {
		return views.PageProps{}, err
	}
	props := views.PageProps{
		Page: p, Space: sp, URL: wiki.PageURL(sp.Key, p.ID, p.Title), Me: me, Head: head, Watching: watching, Watchers: len(watchers), Labels: labels,
		CanEdit:   canIn(ctx, q, me, access.EditIssues, sp.ID),
		CanAdmin:  canIn(ctx, q, me, access.TrashPage, sp.ID),
		Moderates: s.moderates(me),
		Templates: wiki.Templates(), Now: time.Now(),
		CanConfigure: canIn(ctx, q, me, access.Configure, sp.ID),
	}
	if props.SpaceTemplates, err = wiki.SpaceTemplates(ctx, q, sp.ID); err != nil {
		return props, err
	}
	props.CanTrash = props.CanAdmin || p.CreatedBy == me.ID && canIn(ctx, q, me, access.TrashOwnPage, sp.ID)
	if props.CanEdit && p.State == wiki.Current {
		if props.Issue, err = pageIssueProps(ctx, q, me, p, sp); err != nil { // FR-105
			return props, err
		}
	}
	if props.CanEdit {
		if props.Targets, err = moveTargets(ctx, q, me, p.ID); err != nil {
			return props, err
		}
	}
	return props, nil
}

// pageHead is the shared head of a page.
func (s *Server) pageHead(ctx context.Context, q sqlite.Querier, p wiki.Page, sp wiki.Space) (views.PageHead, error) {
	anc, err := wiki.Ancestors(ctx, q, p.ID)
	if err != nil {
		return views.PageHead{}, err
	}
	crumbs := []ui.Crumb{{Label: sp.Name, Href: "/spaces/" + sp.Key, Icon: "space"}}
	for _, a := range anc {
		if !a.Home {
			crumbs = append(crumbs, ui.Crumb{Label: a.Title, Href: wiki.PageURL(sp.Key, a.ID, a.Title)})
		}
	}
	if !p.Home {
		crumbs = append(crumbs, ui.Crumb{Label: p.Title})
	}
	who, err := people.Lookup(ctx, q, p.CreatedBy, p.EditedBy)
	if err != nil {
		return views.PageHead{}, err
	}
	hidden := false
	if s.demoOn && p.State == wiki.Trashed { // DM-12.5: a moderator's hide is the demo's
		if hidden, err = people.Staff(ctx, q, p.TrashedBy); err != nil {
			return views.PageHead{}, err
		}
	}
	return views.PageHead{
		Crumbs: crumbs, Title: p.Title, Labels: p.Labels, State: p.State, Page: p.ID, Hidden: hidden,
		Creator: who[p.CreatedBy], Created: p.CreatedAt, Editor: who[p.EditedBy], Edited: p.EditedAt,
		Versions: p.Versions, History: wiki.HistoryURL(sp.Key, p.ID), Now: time.Now(),
	}, nil
}

// pageRefs are the chips of the issues a page shows, and the pages that
// link to it.
func pageRefs(ctx context.Context, q sqlite.Querier, page string, can func(string) bool) (views.PageRefs, error) {
	var refs views.PageRefs
	keys, err := wiki.LinkedIssues(ctx, q, page)
	if err != nil {
		return refs, err
	}
	written := len(keys)
	linked, err := wiki.IssuesLinkedTo(ctx, q, page) // FR-102
	if err != nil {
		return refs, err
	}
	for _, k := range linked {
		if !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	res, err := wiki.Resolve(ctx, q, docnodes.Refs{Issues: keys}, can)
	if err != nil {
		return refs, err
	}
	var shown []string // the keys now, once each (FR-07.2)
	for i, k := range keys {
		c := chipProps(k, res)
		switch {
		case i >= written && c.State == ui.ChipRestricted: // a link has no key as written: its key now names the project (NFR-01.2)
			c = ui.IssueChipProps{State: ui.ChipRestricted}
		case c.State != ui.ChipRestricted && slices.Contains(shown, c.Key):
			continue
		case c.State != ui.ChipRestricted:
			shown = append(shown, c.Key)
		}
		refs.Issues = append(refs.Issues, c)
	}
	refs.LinkedFrom, err = wiki.LinkedFrom(ctx, q, page)
	return refs, err
}

// chipProps is an issue chip as internal/ui draws it.
func chipProps(key string, res docnodes.StaticResolver) ui.IssueChipProps {
	c, ok := res.Issues[key]
	switch {
	case !ok:
		return ui.IssueChipProps{Key: key, Href: "/" + key, State: ui.ChipUnknown}
	case c.Restricted:
		return ui.IssueChipProps{Key: key, Href: "/" + key, State: ui.ChipRestricted}
	case c.Deleted:
		return ui.IssueChipProps{Key: key, Href: "/" + key, State: ui.ChipDeleted}
	}
	if c.Key != "" { // an old key: the chip shows the key now (FR-07.2)
		key = c.Key
	}
	return ui.IssueChipProps{Key: key, Summary: c.Summary, Type: ui.IssueType(c.Type), Status: c.Status, Category: ui.StatusCategory(c.Category), Done: c.Done, Href: "/" + key}
}

// comments are a page's newest n threads with their authors and bodies,
// and the address of the next n older ones when there are any.
func comments(ctx context.Context, q sqlite.Querier, page string, n int, can func(string) bool) ([]views.CommentItem, string, error) {
	list, more, err := wiki.Comments(ctx, q, page, n)
	if err != nil {
		return nil, "", err
	}
	items, err := commentItems(ctx, q, list, can)
	older := olderHref("comments", n, more)
	if older != "" {
		older += "#" + views.CommentsID
	}
	return items, older, err
}

// olderHref is the address, on the page in view, that shows n and Shown
// more of a list; none at the end or at wiki.MaxShown.
func olderHref(param string, n int, more bool) string {
	if !more || n >= wiki.MaxShown {
		return ""
	}
	return "?" + param + "=" + strconv.Itoa(n+wiki.Shown)
}

// shownOf is how many of a list the request asks the page to show.
func shownOf(r *http.Request, param string) int {
	n, _ := strconv.Atoi(r.URL.Query().Get(param))
	return wiki.ClampShown(n)
}

// shownSpec names a view of a page's id that shows n of a list:
// "<kind>:<id>", or "<kind>:<id>.<n>" past wiki.Shown.
func shownSpec(kind, id string, n int) string {
	if n <= wiki.Shown {
		return kind + ":" + id
	}
	return kind + ":" + id + "." + strconv.Itoa(n)
}

// shownArg reads a shownSpec's argument.
func shownArg(arg string) (string, int, error) {
	id, at, dotted := strings.Cut(arg, ".")
	if !dotted {
		return id, wiki.Shown, nil
	}
	n, err := strconv.Atoi(at)
	if err != nil || n != wiki.ClampShown(n) {
		return "", 0, fmt.Errorf("%w: %q", errBadView, arg)
	}
	return id, n, nil
}

// commentItems are threads of comments with their authors and bodies.
func commentItems(ctx context.Context, q sqlite.Querier, list []wiki.Comment, can func(string) bool) ([]views.CommentItem, error) {
	var ids []string
	var refs docnodes.Refs
	docs := map[string]prosemirror.Doc{}
	var walk func([]wiki.Comment)
	walk = func(cs []wiki.Comment) {
		for _, c := range cs {
			ids = append(ids, c.Author)
			if d, err := docnodes.ParseDoc(c.Body); err == nil && !c.Deleted && !c.Hidden {
				docs[c.ID] = d
				r := docnodes.References(d)
				refs.Issues, refs.People, refs.Pages = append(refs.Issues, r.Issues...), append(refs.People, r.People...), append(refs.Pages, r.Pages...)
			}
			walk(c.Replies)
		}
	}
	walk(list)
	who, err := people.Lookup(ctx, q, ids...)
	if err != nil {
		return nil, err
	}
	res, err := resolveFaces(ctx, q, refs, can)
	if err != nil {
		return nil, err
	}
	var conv func([]wiki.Comment) []views.CommentItem
	conv = func(cs []wiki.Comment) []views.CommentItem {
		out := make([]views.CommentItem, 0, len(cs))
		for _, c := range cs {
			it := views.CommentItem{Comment: c, Author: who[c.Author], Replies: conv(c.Replies)}
			if d, ok := docs[c.ID]; ok {
				it.HTML, it.Text = docnodes.RenderHTML(d, docnodes.As(docnodes.DocName("c", c.ID), res)), docnodes.Text(d)
			}
			out = append(out, it)
		}
		return out
	}
	return conv(list), nil
}

// moveTargets are the places a page may move under: the top of each
// space the actor may edit in, and every page there but the page itself
// and its own pages.
func moveTargets(ctx context.Context, q sqlite.Querier, me people.Person, page string) ([]views.MoveTarget, error) {
	spaces, err := wiki.Spaces(ctx, q)
	if err != nil {
		return nil, err
	}
	var out []views.MoveTarget
	for _, sp := range spaces {
		if sp.Archived || !canIn(ctx, q, me, access.EditIssues, sp.ID) {
			continue
		}
		out = append(out, views.MoveTarget{Value: "space:" + sp.ID, Label: "Top level of " + sp.Name})
		nodes, err := wiki.Tree(ctx, q, sp.ID)
		if err != nil {
			return nil, err
		}
		var walk func([]*wiki.Node, int)
		walk = func(ns []*wiki.Node, depth int) {
			for _, n := range ns {
				if n.ID == page {
					continue
				}
				out = append(out, views.MoveTarget{Value: "page:" + n.ID, Label: n.Title, Depth: depth})
				walk(n.Children, depth+1)
			}
		}
		walk(nodes, 1)
	}
	return out, nil
}

// treeComponents are the Starbase components of a page with a space's
// sidebar (sidebar).
var treeComponents = []string{"tree"}

// treeScripts are the scripts of a page with a space's sidebar.
var treeScripts = []string{views.TreeScript}

// sidebar is the space, its overview and trash, Create page, and the page
// tree, which the tree view patches. create is the create page dialog for
// the page's body, nil for those who may not create pages (US-79).
func (s *Server) sidebar(ctx context.Context, q sqlite.Querier, sp wiki.Space, current, section string) (nav, create templ.Component, err error) {
	tree, err := spaceTree(ctx, q, sp, current)
	if err != nil {
		return nil, nil, err
	}
	var cp *views.CreatePage
	if canIn(ctx, q, people.Actor(ctx), access.EditIssues, sp.ID) { // a member's, never in an archived space
		c := views.CreatePage{Space: sp.ID, From: sp.Home, Under: "It goes at the top level of " + sp.Name + ".", Templates: wiki.Templates()}
		if current != "" && section != "home" {
			p, err := wiki.PageByID(ctx, q, current)
			if err != nil {
				return nil, nil, err
			}
			if p.State == wiki.Current { // a page in the trash takes no new ones
				c.From, c.Parent, c.Under = p.ID, p.ID, "It goes under "+p.Title+"."
			}
		}
		if c.Own, err = wiki.SpaceTemplates(ctx, q, sp.ID); err != nil {
			return nil, nil, err
		}
		cp, create = &c, views.CreatePageDialog(c)
	}
	presenceRow := "" // a page's tree has the space's presence row (MP-02.1)
	if current != "" {
		presenceRow = views.PresenceID(spacePresenceKey(sp.ID))
	}
	items := []ui.NavItem{
		{Label: "Overview", Href: "/spaces/" + sp.Key, Icon: "home", Current: section == "home"},
		{Label: "Trash", Href: "/spaces/" + sp.Key + "/trash", Icon: "trash", Current: section == "trash"},
	}
	if spaceAdmin(ctx, q, people.Actor(ctx), sp.ID) { // FR-77
		items = append(items, ui.NavItem{Label: "Settings", Href: "/spaces/" + sp.Key + "/settings", Icon: "settings", Current: section == "settings"})
	}
	return ui.SideNav(ui.SideNavProps{
		Title: sp.Name, Key: sp.Key, Href: "/spaces/" + sp.Key,
		Sections:    []ui.NavSection{{Items: items}},
		Extra:       views.SpaceTree(tree, presenceRow, cp),
		Collapsible: true,
	}), create, nil
}

// withCreate is a page's body and, for those who may create pages, the
// create page dialog the sidebar's button opens.
func withCreate(body, create templ.Component) templ.Component {
	if create == nil {
		return body
	}
	return templ.Join(body, create)
}

// spaceTree is a space's tree with the current page highlighted and its
// ancestors and the home page open (FR-78.1). The other branches are lazy:
// a tab that opens one asks for its children (treeChildren).
func spaceTree(ctx context.Context, q sqlite.Querier, sp wiki.Space, current string) (views.TreeProps, error) {
	t, err := wiki.TreeOf(ctx, q, sp.ID, current)
	if err != nil {
		return views.TreeProps{}, err
	}
	open := map[string]bool{}
	for _, id := range t.Path {
		open[id] = true
	}
	return views.TreeProps{Label: "Pages in " + sp.Name, Space: sp.Key, Rev: strconv.FormatInt(t.Rev, 36), Items: treeNodes(sp, t, "", open, current)}, nil
}

// treeNodes are the items under parent: those open (on the path or the
// home page) with their children, the other branches lazy.
func treeNodes(sp wiki.Space, t wiki.OpenTree, parent string, open map[string]bool, current string) []ui.TreeItem {
	ns := t.Children[parent]
	out := make([]ui.TreeItem, 0, len(ns))
	for _, n := range ns {
		it := ui.TreeItem{ID: n.ID, Label: n.Title, Href: wiki.PageURL(sp.Key, n.ID, n.Title), Current: n.ID == current}
		if n.Home {
			it.Icon = "home"
		}
		if n.HasChildren {
			if (open[n.ID] && n.ID != current) || n.Home {
				it.Expanded, it.Children = true, treeNodes(sp, t, n.ID, open, current)
			} else {
				it.Lazy = true
			}
		}
		out = append(out, it)
	}
	return out
}

// treeChildren answers a page tree's sb-load: the children of ?parent= as a
// list to put in its item, for the tab that asked (no view, no frame).
func (s *Server) treeChildren(w http.ResponseWriter, r *http.Request) {
	ctx, me := r.Context(), people.Actor(r.Context())
	var items []ui.TreeItem
	err := s.db.View(ctx, func(tx *sql.Tx) error {
		p, sp, err := s.readable(ctx, tx, me, r.URL.Query().Get("parent"))
		if err != nil {
			return err
		}
		if sp.Key != r.PathValue("key") {
			return access.ErrNotFound
		}
		if p.State != wiki.Current {
			return nil
		}
		children, err := wiki.TreeChildren(ctx, tx, sp.ID, p.ID)
		if err != nil {
			return err
		}
		items = treeNodes(sp, wiki.OpenTree{Children: map[string][]wiki.TreeItem{p.ID: children}}, p.ID, nil, "")
		return nil
	})
	if err != nil {
		s.failAction(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	ui.TreeBranch(items).Render(ctx, w)
}

// spacePresenceKey names the presence row of a space's page tree: the
// people on any page of the space (MP-02.1), whose tree views join it.
func spacePresenceKey(space string) string { return "pages-in:" + space }

// treePresence is the presence row a tree view's key joins.
func treePresence(key string) string {
	parts := strings.Split(key, ":")
	return spacePresenceKey(parts[1])
}

// treeView is a space's tree as one page shows it, shared by the tabs on
// that page; a page created, renamed, moved or trashed touches its space
// (FR-78.3).
// Its key names the space too, for its presence row (treePresence).
func (s *Server) treeView(ctx context.Context, q sqlite.Querier, actor people.Person, arg string) (live.View, error) {
	p, sp, err := s.readable(ctx, q, actor, arg)
	if err != nil {
		return live.View{}, err
	}
	return live.View{
		Key:    "tree:" + sp.ID + ":" + p.ID,
		Topics: []string{wiki.SpaceTopic(sp.ID), wiki.PageTopic(p.ID)},
		Render: func(ctx context.Context, tx *sql.Tx) (any, error) {
			q := querier(ctx, tx)
			cur, err := wiki.PageByID(ctx, q, p.ID)
			if err != nil {
				return nil, nil
			}
			space, err := wiki.SpaceByID(ctx, q, cur.Space)
			if err != nil {
				return nil, err
			}
			tree, err := spaceTree(ctx, q, space, p.ID)
			if err != nil {
				return nil, err
			}
			return patch(ctx, views.PageTree(tree))
		},
	}, nil
}

// pageHeadView is a page's shared head, its references and comments
// (FR-80, FR-90), and its title as $_wkTitle for the editor (FR-86.2),
// keyed by the reader's rights: what its chips show.
func (s *Server) pageHeadView(ctx context.Context, q sqlite.Querier, actor people.Person, arg string) (live.View, error) {
	id, shown, err := shownArg(arg)
	if err != nil {
		return live.View{}, err
	}
	p, sp, err := s.readable(ctx, q, actor, id)
	if err != nil {
		return live.View{}, err
	}
	rt, err := readerRights(ctx, q, actor)
	if err != nil {
		return live.View{}, err
	}
	return live.View{
		Key:    "page:" + p.ID + ":" + rt.key() + ":" + strconv.Itoa(shown),
		Topics: []string{wiki.PageTopic(p.ID), wiki.SpaceTopic(sp.ID), wiki.ChipsTopic(p.ID), people.Topic},
		Render: func(ctx context.Context, tx *sql.Tx) (any, error) {
			q := querier(ctx, tx)
			cur, err := wiki.PageByID(ctx, q, p.ID)
			if err != nil {
				return nil, nil
			}
			space, err := wiki.SpaceByID(ctx, q, cur.Space)
			if err != nil {
				return nil, err
			}
			head, err := s.pageHead(ctx, q, cur, space)
			if err != nil {
				return nil, err
			}
			can, err := rt.can(ctx, q)
			if err != nil {
				return nil, err
			}
			refs, err := pageRefs(ctx, q, cur.ID, can)
			if err != nil {
				return nil, err
			}
			list, older, err := comments(ctx, q, cur.ID, shown, can)
			if err != nil {
				return nil, err
			}
			var out []byte
			for _, c := range []templ.Component{views.PageHeadRegion(head), views.PageRefsRegion(refs), views.CommentsRegion(list, older, time.Now())} {
				b, err := patch(ctx, c)
				if err != nil {
					return nil, err
				}
				out = append(out, b...)
			}
			return out, nil
		},
	}, nil
}

// The reader view (FR-80.3, Q18): the head document rendered once per
// tick for every reader, from the document cache, re-rendering only the
// blocks a commit changed (docnodes.BlockCache), and those whose chips,
// names, linked titles or issue lists' rows (FR-104, routes_embed.go)
// changed.
type reader struct {
	mu    sync.Mutex
	cache docnodes.BlockCache
}

var readers = struct {
	sync.Mutex
	m map[string]*reader
}{m: map[string]*reader{}}

func readerOf(page string) *reader {
	readers.Lock()
	defer readers.Unlock()
	r := readers.m[page]
	if r == nil {
		if len(readers.m) >= 2000 {
			readers.m = map[string]*reader{}
		}
		r = &reader{}
		readers.m[page] = r
	}
	return r
}

// readerHTML renders a page's head document, its issue lists as lf sees
// them, its inline comments' text highlighted (FR-91), with the version
// and epoch a selection in it is at.
func (s *Server) readerHTML(ctx context.Context, q sqlite.Querier, page string, lf listsFor) (views.PageBody, error) {
	h, err := wiki.HeadOf(ctx, q, page)
	if errors.Is(err, sql.ErrNoRows) {
		return views.PageBody{}, nil
	}
	if err != nil {
		return views.PageBody{}, err
	}
	res, err := resolveFaces(ctx, q, docnodes.References(h.Doc), lf.can)
	if err != nil {
		return views.PageBody{}, err
	}
	hs, err := wiki.Highlights(ctx, q, page)
	if err != nil {
		return views.PageBody{}, err
	}
	var r docnodes.Resolver = res
	if len(docnodes.IssueLists(h.Doc)) > 0 {
		live.Depends(ctx, listTopics...)
		// The block cache's keys and the render both ask; a list repeated
		// on the page reads once.
		seen := map[string]string{}
		r = listResolver{res, func(l docnodes.IssueList) string {
			h, ok := seen[l.Key()]
			if !ok {
				h = s.listHTML(ctx, q, lf, l)
				seen[l.Key()] = h
			}
			return h
		}}
	}
	rd := readerOf(page)
	rd.mu.Lock()
	defer rd.mu.Unlock()
	name := docnodes.DocName("p", page)
	body := views.PageBody{HTML: rd.cache.RenderHighlighted(h.Doc, docnodes.As(name, r), hs), V: h.Version, Epoch: h.Epoch}
	body.Outline = outlineOf(h.Doc, name)
	return body, nil
}

// outlineOf is a page's outline: its headings, when it has at least
// views.OutlineMin of them and no toc, which already lists them.
func outlineOf(d prosemirror.Doc, name string) []views.OutlineEntry {
	toc := false
	d.Descendants(func(n *prosemirror.Node, _ int, _ *prosemirror.Node, _ int) bool {
		toc = toc || n.Type().Name() == "toc"
		return !toc && !n.Type().InlineContent()
	})
	hs := docnodes.OutlineAs(d, name)
	if toc || len(hs) < views.OutlineMin {
		return nil
	}
	out := make([]views.OutlineEntry, len(hs))
	for i, h := range hs {
		out[i] = views.OutlineEntry{Level: h.Level, Text: h.Text, ID: h.ID}
	}
	return out
}

// readerView is pagedoc:<page>, keyed by the reader's rights: what its
// chips and issue lists show (FR-100, FR-104).
func (s *Server) readerView(ctx context.Context, q sqlite.Querier, actor people.Person, arg string) (live.View, error) {
	p, _, err := s.readable(ctx, q, actor, arg)
	if err != nil {
		return live.View{}, err
	}
	rt, err := readerRights(ctx, q, actor)
	if err != nil {
		return live.View{}, err
	}
	// A page a moderator hides leaves the open tabs of everyone but staff
	// (DM-07.1), whose renders follow its state.
	key, topics := "pagedoc:"+p.ID+":"+rt.key(), []string{wiki.DocTopic(p.ID), wiki.ChipsTopic(p.ID), wiki.InlineTopic(p.ID), people.Topic}
	seesHidden := staff(actor)
	if seesHidden {
		key += ":s"
	} else {
		topics = append(topics, wiki.PageTopic(p.ID))
	}
	return live.View{
		Key:    key,
		Topics: topics,
		Render: func(ctx context.Context, tx *sql.Tx) (any, error) {
			q := querier(ctx, tx)
			if !seesHidden && s.demoOn {
				if cur, err := wiki.PageByID(ctx, q, p.ID); err == nil && cur.State == wiki.Trashed {
					if hidden, err := people.Staff(ctx, q, cur.TrashedBy); err != nil || hidden {
						return patch(ctx, templ.Join(views.PageOutlineRegion(views.PageBody{}), views.PageBodyRegion(views.PageBody{})))
					}
				}
			}
			lf, err := readerLists(ctx, q, rt, p.CreatedBy, live.Seq(ctx))
			if err != nil {
				return nil, err
			}
			body, err := s.readerHTML(ctx, q, p.ID, lf)
			if err != nil {
				return nil, err
			}
			return patch(ctx, templ.Join(views.PageOutlineRegion(body), views.PageBodyRegion(body)))
		},
	}, nil
}

// pagePeopleView is a page's presence row (MP-02), with the people who
// have it open in the editor marked "editing" (MP-07.3, FR-86.3): those
// whose tabs watch the page's carets view.
func (s *Server) pagePeopleView(ctx context.Context, q sqlite.Querier, actor people.Person, arg string) (live.View, error) {
	p, _, err := s.readable(ctx, q, actor, arg)
	if err != nil {
		return live.View{}, err
	}
	key := "pagepeople:" + p.ID
	return live.View{
		Key:      key,
		Topics:   []string{people.Topic, wiki.CaretsTopic(p.ID)},
		Presence: true,
		Render: func(ctx context.Context, tx *sql.Tx) (any, error) {
			editing := map[string]bool{}
			for _, id := range s.hub.Watchers(caretsKey(p.ID)) {
				editing[personOf(id)] = true
			}
			present, err := s.present(ctx, querier(ctx, tx), key, time.Now())
			if err != nil {
				return nil, err
			}
			list := make([]ui.PresenceEntry, 0, len(present))
			for _, pr := range present {
				e := views.PresenceEntry(pr)
				e.Editing = editing[pr.ID]
				list = append(list, e)
			}
			return patch(ctx, ui.PresenceRow(ui.PresenceProps{ID: views.PagePresenceID(p.ID), Label: "People on this page", People: list, Max: views.Shown, Shared: true}))
		},
	}, nil
}

// Versions.

func (s *Server) historyPage(w http.ResponseWriter, r *http.Request) {
	me := people.Actor(r.Context())
	s.render(w, r, http.StatusOK, func(ctx context.Context, q sqlite.Querier) (Page, error) {
		p, sp, err := s.readable(ctx, q, me, r.PathValue("id"))
		if err != nil {
			return Page{}, err
		}
		props, err := s.pageProps(ctx, q, me, p, sp)
		if err != nil {
			return Page{}, err
		}
		shown := shownOf(r, "versions")
		vs, older, err := versionItems(ctx, q, sp, p, shown, staff(me))
		if err != nil {
			return Page{}, err
		}
		sidebar, create, err := s.sidebar(ctx, q, sp, p.ID, "")
		if err != nil {
			return Page{}, err
		}
		return Page{Title: "History of " + p.Title, Nav: "spaces", Sidebar: sidebar, SidebarLabel: "Space",
			Views: []string{shownSpec("history", p.ID, shown), "tree:" + p.ID}, Components: treeComponents, Scripts: treeScripts,
			Body: withCreate(views.History(views.VersionsProps{PageProps: props, Versions: vs, Older: older}), create)}, nil
	})
}

// staff is a moderator or a site admin, who sees what moderators hid.
func staff(p people.Person) bool { return access.SiteCan(p, access.Moderate) }

// versionItems are a page's newest n versions, newest first, and the
// address of the next n older ones when there are any; the hidden ones
// only for staff (DM-07.1).
func versionItems(ctx context.Context, q sqlite.Querier, sp wiki.Space, p wiki.Page, n int, staff bool) ([]views.VersionItem, string, error) {
	vs, more, err := wiki.Versions(ctx, q, p.ID, n, staff)
	if err != nil {
		return nil, "", err
	}
	var ids []string
	for _, v := range vs {
		ids = append(ids, v.Editors...)
	}
	who, err := people.Lookup(ctx, q, ids...)
	if err != nil {
		return nil, "", err
	}
	out := make([]views.VersionItem, 0, len(vs))
	for _, v := range vs {
		it := views.VersionItem{VersionInfo: v, URL: wiki.VersionURL(sp.Key, p.ID, v.Number)}
		for _, e := range v.Editors {
			it.Editors = append(it.Editors, who[e])
		}
		out = append(out, it)
	}
	return out, olderHref("versions", n, more), nil
}

func (s *Server) historyView(ctx context.Context, q sqlite.Querier, actor people.Person, arg string) (live.View, error) {
	id, shown, err := shownArg(arg)
	if err != nil {
		return live.View{}, err
	}
	p, _, err := s.readable(ctx, q, actor, id)
	if err != nil {
		return live.View{}, err
	}
	key, mod := "history:"+p.ID+":"+strconv.Itoa(shown), staff(actor)
	if mod {
		key += ":staff" // with the versions moderators hid
	}
	return live.View{
		Key:    key,
		Topics: []string{wiki.PageTopic(p.ID), people.Topic},
		Render: func(ctx context.Context, tx *sql.Tx) (any, error) {
			q := querier(ctx, tx)
			cur, err := wiki.PageByID(ctx, q, p.ID)
			if err != nil {
				return nil, nil
			}
			sp, err := wiki.SpaceByID(ctx, q, cur.Space)
			if err != nil {
				return nil, err
			}
			vs, older, err := versionItems(ctx, q, sp, cur, shown, mod)
			if err != nil {
				return nil, err
			}
			return patch(ctx, views.HistoryRegion(views.VersionsProps{PageProps: views.PageProps{Page: cur, Space: sp, Now: time.Now()}, Versions: vs, Older: older}))
		},
	}, nil
}

func (s *Server) versionPage(w http.ResponseWriter, r *http.Request) {
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil || n < 1 {
		s.notFound(w, r)
		return
	}
	s.oldVersion(w, r, 0, n)
}

func (s *Server) comparePage(w http.ResponseWriter, r *http.Request) {
	from, err1 := strconv.Atoi(r.URL.Query().Get("from"))
	to, err2 := strconv.Atoi(r.URL.Query().Get("to"))
	if err1 != nil || err2 != nil || from < 1 || to < 1 {
		s.notFound(w, r)
		return
	}
	if from > to {
		from, to = to, from
	}
	s.oldVersion(w, r, from, to)
}

// oldVersion shows version n read-only (FR-87.3), or from compared with
// n (FR-88).
func (s *Server) oldVersion(w http.ResponseWriter, r *http.Request, from, n int) {
	me := people.Actor(r.Context())
	s.render(w, r, http.StatusOK, func(ctx context.Context, q sqlite.Querier) (Page, error) {
		p, sp, err := s.readable(ctx, q, me, r.PathValue("id"))
		if err != nil {
			return Page{}, err
		}
		props, err := s.pageProps(ctx, q, me, p, sp)
		if err != nil {
			return Page{}, err
		}
		v, d, err := wiki.Version(ctx, q, p.ID, n)
		if err != nil {
			return Page{}, err
		}
		if v.Hidden && !staff(me) { // DM-07.1
			return Page{}, access.ErrNotFound
		}
		vp := views.VersionProps{PageProps: props, Newest: p.Versions, To: n}
		who, err := people.Lookup(ctx, q, v.Editors...)
		if err != nil {
			return Page{}, err
		}
		vp.Version = views.VersionItem{VersionInfo: v, URL: wiki.VersionURL(sp.Key, p.ID, v.Number)}
		for _, e := range v.Editors {
			vp.Version.Editors = append(vp.Version.Editors, who[e])
		}
		refs := docnodes.References(d)
		var old prosemirror.Doc
		if from > 0 {
			var ov wiki.VersionInfo
			if ov, old, err = wiki.Version(ctx, q, p.ID, from); err != nil {
				return Page{}, err
			}
			if ov.Hidden && !staff(me) {
				return Page{}, access.ErrNotFound
			}
			o := docnodes.References(old)
			refs = docnodes.Refs{Issues: append(refs.Issues, o.Issues...), People: append(refs.People, o.People...), Pages: append(refs.Pages, o.Pages...), Images: append(refs.Images, o.Images...)}
		}
		can, err := actorCan(ctx, q, me)
		if err != nil {
			return Page{}, err
		}
		res, err := resolveFaces(ctx, q, refs, can)
		if err != nil {
			return Page{}, err
		}
		lists := describeLists(ctx, q, res)
		if old != nil {
			diff := docnodes.Diff(old, d)
			vp.Compare, vp.From, vp.HTML, vp.Inserted, vp.Deleted = true, from, diff.HTML(docnodes.As(docnodes.DocName("p", p.ID), lists)), diff.Inserted, diff.Deleted
		} else {
			vp.HTML = docnodes.RenderHTML(d, docnodes.As(docnodes.DocName("p", p.ID), lists))
		}
		sidebar, create, err := s.sidebar(ctx, q, sp, p.ID, "")
		if err != nil {
			return Page{}, err
		}
		title := "Version " + strconv.Itoa(n) + " of " + p.Title
		if from > 0 {
			title = "Versions " + strconv.Itoa(from) + " and " + strconv.Itoa(n) + " of " + p.Title
		}
		return Page{Title: title, Nav: "spaces", Sidebar: sidebar, SidebarLabel: "Space",
			Views: []string{"tree:" + p.ID}, Components: treeComponents, Scripts: treeScripts, Body: withCreate(views.OldVersion(vp), create)}, nil
	})
}

// The trash.

func (s *Server) trashPage(w http.ResponseWriter, r *http.Request) {
	me := people.Actor(r.Context())
	s.render(w, r, http.StatusOK, func(ctx context.Context, q sqlite.Querier) (Page, error) {
		sp, err := wiki.SpaceByKey(ctx, q, r.PathValue("key"))
		if err != nil {
			return Page{}, err
		}
		if err := canRead(ctx, q, me, sp.ID); err != nil {
			return Page{}, err
		}
		props, err := trashProps(ctx, q, sp, s.demoOn && !staff(me))
		if err != nil {
			return Page{}, err
		}
		props.CanAdmin = canIn(ctx, q, me, access.TrashPage, sp.ID)
		sidebar, create, err := s.sidebar(ctx, q, sp, "", "trash")
		if err != nil {
			return Page{}, err
		}
		return Page{Title: "Trash of " + sp.Name, Nav: "spaces", Sidebar: sidebar, SidebarLabel: "Space",
			Views: []string{"trash:" + sp.ID}, Components: treeComponents, Scripts: treeScripts, Body: withCreate(views.Trash(props), create)}, nil
	})
}

// trashProps are a space's trash; without hidden, the pages a moderator
// hid stay out of it, as readablePage keeps them from non-staff (DM-07.1).
func trashProps(ctx context.Context, q sqlite.Querier, sp wiki.Space, withoutHidden bool) (views.TrashProps, error) {
	list, err := wiki.Trash(ctx, q, sp.ID)
	if err != nil {
		return views.TrashProps{}, err
	}
	if withoutHidden {
		var hidden error
		list = slices.DeleteFunc(list, func(p wiki.Page) bool {
			staff, err := people.Staff(ctx, q, p.TrashedBy)
			hidden = errors.Join(hidden, err)
			return staff
		})
		if hidden != nil {
			return views.TrashProps{}, hidden
		}
	}
	var ids []string
	for _, p := range list {
		ids = append(ids, p.TrashedBy)
	}
	who, err := people.Lookup(ctx, q, ids...)
	if err != nil {
		return views.TrashProps{}, err
	}
	props := views.TrashProps{Space: sp, Now: time.Now()}
	for _, p := range list {
		props.Pages = append(props.Pages, views.TrashItem{Page: p, By: who[p.TrashedBy]})
	}
	return props, nil
}

// trashView is a space's trash, keyed by whether the reader is its admin
// and whether they see what moderators hid.
func (s *Server) trashView(ctx context.Context, q sqlite.Querier, actor people.Person, arg string) (live.View, error) {
	sp, err := wiki.SpaceByID(ctx, q, arg)
	if err != nil {
		return live.View{}, err
	}
	if err := canRead(ctx, q, actor, sp.ID); err != nil {
		return live.View{}, err
	}
	admin := canIn(ctx, q, actor, access.TrashPage, sp.ID)
	key := "trash:" + sp.ID
	if admin {
		key += ".admin"
	}
	withoutHidden := s.demoOn && !staff(actor)
	if !withoutHidden {
		key += ".s"
	}
	return live.View{
		Key:    key,
		Topics: []string{wiki.SpaceTopic(sp.ID), people.Topic},
		Render: func(ctx context.Context, tx *sql.Tx) (any, error) {
			props, err := trashProps(ctx, querier(ctx, tx), sp, withoutHidden)
			if err != nil {
				return nil, err
			}
			props.CanAdmin = admin
			return patch(ctx, views.TrashRegion(props))
		},
	}, nil
}

// Labels (FR-93).

func (s *Server) labelPage(w http.ResponseWriter, r *http.Request) {
	label, ok := tracker.NormalizeLabel(r.PathValue("label"))
	if !ok {
		s.notFound(w, r)
		return
	}
	me := people.Actor(r.Context())
	s.render(w, r, http.StatusOK, func(ctx context.Context, q sqlite.Querier) (Page, error) {
		list, err := wiki.Labelled(ctx, q, label)
		if err != nil {
			return Page{}, err
		}
		list = slices.DeleteFunc(list, func(p wiki.Page) bool { return canRead(ctx, q, me, p.Space) != nil })
		can, err := actorCan(ctx, q, me)
		if err != nil {
			return Page{}, err
		}
		rows, err := q.QueryContext(ctx, `SELECT i.key, i.project_id FROM issue_labels l JOIN issues i ON i.id = l.issue_id
			WHERE l.label = ? AND i.deleted_at IS NULL ORDER BY i.key LIMIT 200`, label)
		if err != nil {
			return Page{}, err
		}
		var keys []string
		for rows.Next() {
			var k, project string
			if err := rows.Scan(&k, &project); err != nil {
				rows.Close()
				return Page{}, err
			}
			if can(project) { // an issue the reader may not read is left out
				keys = append(keys, k)
			}
		}
		rows.Close()
		res, err := wiki.Resolve(ctx, q, docnodes.Refs{Issues: keys}, can)
		if err != nil {
			return Page{}, err
		}
		var chips []ui.IssueChipProps
		for _, k := range keys {
			chips = append(chips, chipProps(k, res))
		}
		return Page{Title: "Label " + label, Nav: "spaces", Body: views.LabelPage(label, list, chips)}, nil
	})
}

// libraryImage serves an image of the library (FR-84), from the seed's
// images.json: SVG files under static/img/lib.
func (s *Server) libraryImage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if images.IsUpload(id) {
		s.uploadedImage(w, r, id) // FR-85
		return
	}
	if hidden, err := wiki.ImageHidden(r.Context(), s.db.R, id); !wiki.ImageExists(id) || hidden || err != nil { // DM-07.1
		s.notFound(w, r)
		return
	}
	b, err := staticFiles.ReadFile("static/img/lib/" + id + ".svg")
	if err != nil {
		s.notFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "image/svg+xml")
	h.Set("Cache-Control", "public, max-age=86400")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	w.Write(b)
}

// Page actions: every one names its page in the payload.

type pageRequest struct {
	Payload
	Page string `json:"page"`
}

// trashPageAction moves a page to the trash (FR-94.1) and sends the tab
// to its parent, or to the space's home page, which says where it went.
func (s *Server) trashPageAction(w http.ResponseWriter, r *http.Request) {
	var req pageRequest
	a, ok := s.decode(w, r, classField, &req)
	if !ok {
		return
	}
	s.trashAndGo(w, r, a, req.Page, wiki.TrashPage{By: a.By, Page: req.Page})
}

// hidePage is a moderator's Hide on a page (US-135, DM-07.1): demo.Moderate
// moves it to its space's trash and logs it with the reason, and the tab
// goes where Move to trash sends it.
func (s *Server) hidePage(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Payload
		Page   string `json:"page"`
		Reason string `json:"reason"`
	}
	a, ok := s.decode(w, r, classField, &req)
	if !ok {
		return
	}
	s.trashAndGo(w, r, a, req.Page, demo.Moderate{By: a.By, Action: demo.ActHide, Kind: "page", ID: req.Page, Reason: req.Reason})
}

// trashAndGo runs cmd, which moves page to the trash, and sends the tab to
// the page's parent, or to the space's home page, which says where it
// went (FR-94.1).
func (s *Server) trashAndGo(w http.ResponseWriter, r *http.Request, a action, page string, cmd writer.Command) {
	to := ""
	s.db.View(r.Context(), func(tx *sql.Tx) error {
		p, sp, err := s.readable(r.Context(), tx, a.By.Actor, page)
		if err != nil {
			return err
		}
		to = "/spaces/" + sp.Key
		if parent, err := wiki.PageByID(r.Context(), tx, p.Parent); err == nil && !parent.Home && parent.State == wiki.Current {
			to = wiki.PageURL(sp.Key, parent.ID, parent.Title)
		}
		return nil
	})
	if to == "" {
		s.act(w, r, a, cmd)
		return
	}
	s.actResult(w, r, a, noResult{cmd}, func([]byte) string {
		return to + "?trashed=" + url.QueryEscape(page)
	})
}

// restorePage takes a page out of the trash (FR-94.2). A moderator's
// restore of a page staff trashed goes into the moderation log (DM-07.4),
// as on the moderation page.
func (s *Server) restorePage(w http.ResponseWriter, r *http.Request) {
	var req pageRequest
	a, ok := s.decode(w, r, classField, &req)
	if !ok {
		return
	}
	if s.moderates(a.By.Actor) && s.hiddenPage(r.Context(), req.Page) {
		res, ok := s.run(w, r, a, demo.Moderate{By: a.By, Action: demo.ActRestore, Kind: "page", ID: req.Page})
		s.moderated(w, res.Result, ok, demo.ActRestore)
		return
	}
	s.act(w, r, a, wiki.RestorePage{By: a.By, Page: req.Page, Demo: s.demoOn})
}

// hiddenPage reports whether a page is in the trash by a moderator's or a
// site admin's hand.
func (s *Server) hiddenPage(ctx context.Context, page string) bool {
	hidden, _ := s.db.ViewValue(ctx, func(tx *sql.Tx) (bool, error) {
		p, err := wiki.PageByID(ctx, tx, page)
		if err != nil || p.State != wiki.Trashed {
			return false, err
		}
		return people.Staff(ctx, tx, p.TrashedBy)
	})
	return hidden
}

// noResult gives a command an empty answer, for actResult.
type noResult struct{ writer.Command }

func (c noResult) ApplyResult(tx *writer.Tx) ([]byte, error) { return nil, c.Apply(tx) }

// onPage is the handler of an action on a page that takes nothing else.
func (s *Server) onPage(cmd func(a action, page string) writer.Command) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req pageRequest
		a, ok := s.decode(w, r, classField, &req)
		if !ok {
			return
		}
		s.act(w, r, a, cmd(a, req.Page))
	}
}

type createPageRequest struct {
	Payload
	Space    string `json:"space"`
	Parent   string `json:"parent"`
	Title    string `json:"title"`
	Template string `json:"template"`
}

// createPage creates a page, blank or from a template (FR-81, FR-92),
// and goes to its editor, the cursor in the title.
func (s *Server) createPage(w http.ResponseWriter, r *http.Request) {
	var req createPageRequest
	a, ok := s.decode(w, r, classCreate, &req)
	if !ok {
		return
	}
	cmd := wiki.CreatePage{By: a.By, Space: req.Space, Parent: req.Parent, Title: req.Title}
	if id, own := strings.CutPrefix(req.Template, views.SpaceTemplateValue("")); own {
		// The space's own (FR-92), which must be the space's.
		err := s.db.View(r.Context(), func(tx *sql.Tx) (err error) {
			cmd.Template, cmd.Doc, err = wiki.SpaceTemplateDoc(r.Context(), tx, req.Space, id)
			return err
		})
		switch {
		case errors.Is(err, access.ErrNotFound):
			http.Error(w, "no such template", http.StatusNotFound)
			return
		case err != nil:
			s.failOp(w, r, a, err)
			return
		}
	} else if req.Template != "" {
		for _, t := range wiki.Templates() {
			if t.Name == req.Template {
				cmd.Doc, cmd.Template = t.Doc, t.Name
			}
		}
	}
	s.actResult(w, r, a, cmd, func(res []byte) string {
		var m map[string]string
		json.Unmarshal(res, &m)
		return "/pages/" + m["id"] + "/edit"
	})
}

type renameRequest struct {
	Payload
	Page  string `json:"page"`
	Title string `json:"title"`
}

// renamePage changes a page's title (FR-86.2); a taken title is refused
// next to the field, which keeps the person's text.
func (s *Server) renamePage(w http.ResponseWriter, r *http.Request) {
	var req renameRequest
	a, ok := s.decode(w, r, classField, &req)
	if !ok {
		return
	}
	s.act(w, r, a, wiki.RenamePage{By: a.By, Page: req.Page, Title: req.Title})
}

type movePageRequest struct {
	Payload
	Page   string `json:"page"`
	Target string `json:"target"` // "space:<id>" for its top, or "page:<id>"
	Place  string `json:"place"`  // "first" or "last"
}

// movePage moves a page under another, or to the top of a space (FR-79).
func (s *Server) movePage(w http.ResponseWriter, r *http.Request) {
	var req movePageRequest
	a, ok := s.decode(w, r, classField, &req)
	if !ok {
		return
	}
	cmd := wiki.MovePage{By: a.By, Page: req.Page, First: req.Place == "first"}
	kind, id, _ := strings.Cut(req.Target, ":")
	switch kind {
	case "space":
		cmd.Space = id
	case "page":
		parent, err := s.db.ViewValue(r.Context(), func(tx *sql.Tx) (wiki.Page, error) { return wiki.PageByID(r.Context(), tx, id) })
		switch {
		case errors.Is(err, access.ErrNotFound): // deleted since the dialog listed it
			s.act(w, r, a, refuse("target", "That page is gone. Pick another place."))
			return
		case err != nil:
			s.failOp(w, r, a, err)
			return
		}
		cmd.Space, cmd.Parent = parent.Space, parent.ID
	}
	if !wiki.ValidID(cmd.Space) {
		http.Error(w, "bad target", http.StatusBadRequest)
		return
	}
	s.act(w, r, a, cmd)
}

type labelsRequest struct {
	Payload
	Page   string   `json:"page"`
	Add    []string `json:"add"`
	Remove []string `json:"remove"`
}

// setLabels adds and removes a page's labels (FR-93).
func (s *Server) setLabels(w http.ResponseWriter, r *http.Request) {
	var req labelsRequest
	a, ok := s.decode(w, r, classField, &req)
	if !ok {
		return
	}
	if len(req.Add)+len(req.Remove) > wiki.MaxLabels {
		http.Error(w, "too many labels", http.StatusBadRequest)
		return
	}
	s.act(w, r, a, wiki.SetPageLabels{By: a.By, Page: req.Page, Add: req.Add, Remove: req.Remove})
}

type watchPageRequest struct {
	Payload
	Page  string `json:"page"`
	Watch bool   `json:"watch"`
}

// watchPage starts or ends the person's watch of a page (FR-95).
func (s *Server) watchPage(w http.ResponseWriter, r *http.Request) {
	var req watchPageRequest
	a, ok := s.decode(w, r, classField, &req)
	if !ok {
		return
	}
	s.act(w, r, a, wiki.WatchPage{By: a.By, Page: req.Page, Watch: req.Watch})
}

type versionRequest struct {
	Payload
	Page    string `json:"page"`
	Message string `json:"message"`
	Number  int    `json:"number"`
}

// saveVersion is "Save version" with an optional message (FR-87.1).
func (s *Server) saveVersion(w http.ResponseWriter, r *http.Request) {
	var req versionRequest
	a, ok := s.decode(w, r, classField, &req)
	if !ok {
		return
	}
	s.act(w, r, a, wiki.CutVersion{By: a.By, Page: req.Page, Message: req.Message})
}

// restoreVersion makes an old version the current one (FR-89).
func (s *Server) restoreVersion(w http.ResponseWriter, r *http.Request) {
	var req versionRequest
	a, ok := s.decode(w, r, classField, &req)
	if !ok {
		return
	}
	if req.Number < 1 {
		http.Error(w, "bad version", http.StatusBadRequest)
		return
	}
	s.act(w, r, a, wiki.RestoreVersion{By: a.By, Page: req.Page, Number: req.Number})
}

type commentRequest struct {
	Payload
	Page    string `json:"page"`
	Parent  string `json:"parent"`
	Comment string `json:"comment"`
	Body    string `json:"body"`
	Hidden  bool   `json:"hidden"`
	Reason  string `json:"reason"`
}

// addComment comments on a page or replies (FR-90): plain text, a
// paragraph per line.
func (s *Server) addComment(w http.ResponseWriter, r *http.Request) {
	var req commentRequest
	a, ok := s.decode(w, r, classComment, &req)
	if !ok {
		return
	}
	body := s.plainDoc(r.Context(), req.Body)
	if body == nil {
		body = json.RawMessage(`{"type":"doc","content":[{"type":"paragraph"}]}`)
	}
	s.act(w, r, a, wiki.AddComment{By: a.By, Page: req.Page, Parent: req.Parent, Body: body})
}

// editComment changes one's own page comment (FR-90, as FR-66 for
// issues): plain text, a paragraph per line; the comment then says
// "edited".
func (s *Server) editComment(w http.ResponseWriter, r *http.Request) {
	var req commentRequest
	a, ok := s.decode(w, r, classComment, &req)
	if !ok {
		return
	}
	body := s.plainDoc(r.Context(), req.Body)
	if body == nil {
		body = json.RawMessage(`{"type":"doc","content":[{"type":"paragraph"}]}`)
	}
	s.act(w, r, a, tracker.EditComment{By: a.By, Comment: req.Comment, Body: body})
}

func (s *Server) deleteComment(w http.ResponseWriter, r *http.Request) {
	var req commentRequest
	a, ok := s.decode(w, r, classField, &req)
	if !ok {
		return
	}
	s.act(w, r, a, tracker.DeleteComment{By: a.By, Comment: req.Comment})
}

func (s *Server) hideComment(w http.ResponseWriter, r *http.Request) {
	var req commentRequest
	a, ok := s.decode(w, r, classField, &req)
	if !ok {
		return
	}
	if s.moderates(a.By.Actor) { // logged as on the moderation page (DM-07.4)
		action := demo.ActRestore
		if req.Hidden {
			action = demo.ActHide
		}
		res, ok := s.run(w, r, a, demo.Moderate{By: a.By, Action: action, Kind: "comment", ID: req.Comment, Reason: req.Reason})
		s.moderated(w, res.Result, ok, action)
		return
	}
	s.act(w, r, a, tracker.HideComment{By: a.By, Comment: req.Comment, Hidden: req.Hidden, Reason: req.Reason, Demo: s.demoOn})
}

// newClient is the id an editing tab's caret shows to others: random,
// so tab ids stay private (docs/editor.md).
func newClient() string {
	b := make([]byte, 6)
	rand.Read(b)
	return hex.EncodeToString(b)
}

var _ = sse.PatchSignals
