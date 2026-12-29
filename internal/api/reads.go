package api

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/zweiundeins/lith/sqlite"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tracker"
)

// The reads of FR-151.4. Each reads in one read transaction, as the token's
// person: a project they may not read answers 404 and is absent from
// every list (FR-151.3).

// Page sizes of the reads.
const (
	DefaultIssues  = 50
	MaxIssues      = 100
	IssueComments  = 50 // comments and history entries an issue holds at most, and a page of them
	ActivitySize   = 100
	maxActivityRun = 20000 // events an activity call reads at most
)

func (s *Svc) Projects(ctx context.Context, c Caller, q ProjectQuery) ([]Project, error) {
	return view(ctx, s, func(tx *sql.Tx) ([]Project, error) {
		r, err := s.reader(ctx, tx, c)
		if err != nil {
			return nil, err
		}
		ids := r.readable
		if repo := tracker.NormalizeRepo(q.Repo); repo != "" { // FR-157.2
			list, err := tracker.Projects(ctx, tx, ids)
			if err != nil {
				return nil, err
			}
			ids = nil
			for _, p := range list {
				if tracker.NormalizeRepo(p.Repo) == repo {
					ids = append(ids, p.ID)
				}
			}
		}
		if ref := strings.TrimSpace(q.Category); ref != "" { // FR-159.4
			cat, err := tracker.ProjectCategoryByRef(ctx, tx, ref)
			if err != nil && !errors.Is(err, access.ErrNotFound) {
				return nil, err
			}
			list, lerr := tracker.Projects(ctx, tx, r.readable)
			if lerr != nil {
				return nil, lerr
			}
			// A category without a readable project is unknown, but to a site admin.
			seen := err == nil && access.SiteCan(c.Token.Person, access.Administer)
			keep := map[string]bool{}
			for _, p := range list {
				if err == nil && p.Category == cat.ID {
					seen, keep[p.ID] = true, true
				}
			}
			if !seen {
				return nil, invalid("category", "There is no category "+ref+".")
			}
			ids = slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return !keep[id] })
		}
		return projectsOf(ctx, tx, ids)
	})
}

// projectsOf are the projects of ids as GET /api/v1/projects lists them.
func projectsOf(ctx context.Context, q sqlite.Querier, ids []string) ([]Project, error) {
	list, err := tracker.Projects(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	var leads []string
	for _, p := range list {
		leads = append(leads, p.Lead)
	}
	names, err := people.Lookup(ctx, q, leads...)
	if err != nil {
		return nil, err
	}
	out := []Project{}
	for _, p := range list {
		sts, err := tracker.Statuses(ctx, q, p.ID)
		if err != nil {
			return nil, err
		}
		pr := Project{Key: p.Key, Name: p.Name, Lead: personPtr(names, p.Lead), Statuses: []Status{}, OpenIssues: p.OpenIssues, Repo: p.Repo, Category: p.CategoryName,
			DefaultSession: p.DefaultSession}
		for _, st := range sts {
			pr.Statuses = append(pr.Statuses, statusOf(st.Status))
		}
		out = append(out, pr)
	}
	return out, nil
}

// People are who may be assigned and mentioned in a project (DM-14.5):
// every active account that may read it, and on the demo whom the
// assignee picker offers (FR-17.1), by name.
func (s *Svc) People(ctx context.Context, c Caller, project string) ([]Person, error) {
	return view(ctx, s, func(tx *sql.Tx) ([]Person, error) {
		r, err := s.reader(ctx, tx, c)
		if err != nil {
			return nil, err
		}
		p, err := r.project(project)
		if err != nil {
			return nil, err
		}
		list, err := access.AccountReaders(ctx, tx, access.ProjectScope(p.ID))
		if err != nil {
			return nil, err
		}
		if s.demo {
			more, err := tracker.Assignable(ctx, tx, p.ID, "", s.now())
			if err != nil {
				return nil, err
			}
			for _, m := range more {
				if !slices.ContainsFunc(list, func(x people.Person) bool { return x.ID == m.ID }) {
					list = append(list, m)
				}
			}
		}
		slices.SortFunc(list, func(a, b people.Person) int {
			return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.ID, b.ID))
		})
		out := []Person{}
		for _, x := range list {
			out = append(out, person(x))
		}
		return out, nil
	})
}

// issueParams are the issue list's query parameters (tracker.Filter's
// and tracker.Sort's Values) and the API's own.
var issueParams = []string{"project", "type", "status", "category", "priority", "assignee", "reporter", "label", "component", "sprint", "parent", "ref", "session",
	"due_from", "due_to", "created_from", "created_to", "resolved_from", "resolved_to", "q", "sort", "dir"}

// listParams take a list of values; the others one.
var listParams = []string{"project", "type", "status", "category", "priority", "assignee", "reporter", "label", "component", "sprint", "parent", "ref", "session"}

func (s *Svc) Issues(ctx context.Context, c Caller, in IssueQuery) (IssuePage, error) {
	for _, name := range slices.Sorted(maps.Keys(in.Params)) {
		if !slices.Contains(issueParams, name) {
			return IssuePage{}, invalid(name, "The issue list has no parameter "+name+".")
		}
	}
	limit := in.Limit
	switch {
	case limit == 0:
		limit = DefaultIssues
	case limit < 0:
		return IssuePage{}, invalid("limit", "The limit is a number from 1 to 100.")
	case limit > MaxIssues:
		limit = MaxIssues
	}
	return view(ctx, s, func(tx *sql.Tx) (IssuePage, error) {
		r, err := s.reader(ctx, tx, c)
		if err != nil {
			return IssuePage{}, err
		}
		params, err := r.issueParams(in.Params)
		if err != nil {
			return IssuePage{}, err
		}
		f := tracker.ParseFilter(params)
		sort := tracker.ParseSort(params)
		q := tracker.Query{Readable: r.readable, Me: c.Token.Person.ID, Filter: f, Sort: sort}
		bound := listKey(q)
		var after []any
		if in.Cursor != "" {
			if after, err = decodeListCursor(in.Cursor, bound, sort.CursorLen()); err != nil {
				return IssuePage{}, err
			}
		}
		list, cursors, err := tracker.SearchAfter(ctx, tx, q, after, limit+1)
		if err != nil {
			return IssuePage{}, err
		}
		page := IssuePage{Issues: []IssueSummary{}}
		if len(list) > limit {
			list = list[:limit]
			page.Next = encodeListCursor(bound, cursors[limit-1])
		}
		var ids []string
		for _, i := range list {
			ids = append(ids, i.Assignee)
		}
		names, err := people.Lookup(ctx, tx, ids...)
		if err != nil {
			return page, err
		}
		for _, i := range list {
			page.Issues = append(page.Issues, summary(i, names))
		}
		return page, nil
	})
}

// issueParams checks the issue list's parameters: a value the list does
// not have (tracker.Filter.Normalize would drop it) is a 400 on its
// parameter, a project the person may not read a 404, and a status by
// name becomes the ids of the statuses of that name in the projects the
// person reads. Empty values are left out.
func (r *reader) issueParams(in url.Values) (url.Values, error) {
	out := url.Values{}
	// In issueParams' order, so the first bad parameter is always the same one.
	for _, name := range issueParams {
		vs, ok := in[name]
		if !ok {
			continue
		}
		var vals []string
		for _, v := range vs {
			if strings.TrimSpace(v) != "" {
				vals = append(vals, v)
			}
		}
		if len(vals) == 0 {
			continue
		}
		if len(vals) > 1 && !slices.Contains(listParams, name) {
			return nil, invalid(name, "The parameter "+name+" takes one value.")
		}
		tooMany := invalid(name, "The parameter "+name+" takes "+strconv.Itoa(tracker.MaxFilterValues)+" values at most.")
		if len(vals) > tracker.MaxFilterValues {
			return nil, tooMany
		}
		bad := func(v string) error { return invalid(name, "The issue list has no "+name+" "+strconv.Quote(v)+".") }
		switch name {
		case "q":
		case "project":
			for _, v := range vals {
				if _, err := r.project(v); err != nil {
					return nil, err
				}
			}
		case "status":
			ids, err := r.statusIDs(vals, bad)
			if err != nil {
				return nil, err
			}
			vals = ids
		case "sort":
			if !(tracker.Sort{By: vals[0]}).Valid() {
				return nil, bad(vals[0])
			}
		case "dir":
			if vals[0] != "asc" && vals[0] != "desc" {
				return nil, bad(vals[0])
			}
		case "session": // FR-157.9: names separated by commas, each one checked
			if vals = tracker.SplitSessions(vals); len(vals) > tracker.MaxFilterValues {
				return nil, tooMany
			}
			for _, v := range vals {
				if tracker.ParseFilter(url.Values{name: {v}}).IsZero() {
					return nil, bad(v)
				}
			}
		default:
			for _, v := range vals {
				if tracker.ParseFilter(url.Values{name: {v}}).IsZero() {
					return nil, bad(v)
				}
			}
		}
		out[name] = vals
	}
	return out, nil
}

// statusIDs are the statuses named by id or by name, resolved in each
// project the person reads as a transition resolves them (statusID): an
// id first, else a name in any case. Each is "<project>:<status>", so a
// status of one project never selects another's of the same id.
func (r *reader) statusIDs(vals []string, bad func(string) error) ([]string, error) {
	var out []string
	matched := make([]bool, len(vals))
	for _, p := range r.readable {
		sts, err := tracker.Statuses(r.ctx, r.q, p)
		if err != nil {
			return nil, err
		}
		for i, v := range vals {
			v = strings.TrimSpace(v)
			j := slices.IndexFunc(sts, func(st tracker.WorkflowStatus) bool { return st.ID == v })
			if j < 0 {
				j = slices.IndexFunc(sts, func(st tracker.WorkflowStatus) bool { return strings.EqualFold(st.Name, v) })
			}
			if j < 0 {
				continue
			}
			matched[i] = true
			if pair := p + ":" + sts[j].ID; !slices.Contains(out, pair) {
				out = append(out, pair)
			}
		}
	}
	for i, v := range vals {
		if !matched[i] {
			return nil, bad(strings.TrimSpace(v))
		}
	}
	return out, nil
}

func summary(i tracker.Issue, names map[string]people.Person) IssueSummary {
	labels := i.Labels
	if labels == nil {
		labels = []string{}
	}
	return IssueSummary{
		Key: i.Key, Summary: i.Summary, Type: string(i.Type),
		Status:   Status{ID: i.Status, Name: i.StatusName, Category: string(i.Category), Attention: i.Attention, Dropped: i.Dropped},
		Priority: string(i.Priority), Assignee: personPtr(names, i.Assignee), Labels: labels, Due: i.Due, Ref: i.Ref, Session: i.Session, Updated: i.Updated.UTC(),
	}
}

// Me is the token's person and permission.
func (s *Svc) Me(_ context.Context, c Caller) (Me, error) {
	m := Me{ID: c.Token.Person.ID, Name: c.Token.Person.Name, Permission: PermissionRead}
	if c.Token.Write {
		m.Permission = PermissionWrite
	}
	return m, nil
}

// Sprints are a project's sprints, the active first, then the future
// ones, then the closed, as the backlog orders them.
func (s *Svc) Sprints(ctx context.Context, c Caller, project string) ([]Sprint, error) {
	return view(ctx, s, func(tx *sql.Tx) ([]Sprint, error) {
		r, err := s.reader(ctx, tx, c)
		if err != nil {
			return nil, err
		}
		p, err := r.project(project)
		if err != nil {
			return nil, err
		}
		list, err := tracker.Sprints(ctx, tx, p.ID)
		if err != nil {
			return nil, err
		}
		out := []Sprint{}
		for _, sp := range list {
			out = append(out, Sprint{ID: sp.ID, Name: sp.Name, State: sp.State, Goal: sp.Goal, Start: sp.Start, End: sp.End})
		}
		return out, nil
	})
}

// Components are a project's components by name.
func (s *Svc) Components(ctx context.Context, c Caller, project string) ([]Component, error) {
	return view(ctx, s, func(tx *sql.Tx) ([]Component, error) {
		r, err := s.reader(ctx, tx, c)
		if err != nil {
			return nil, err
		}
		p, err := r.project(project)
		if err != nil {
			return nil, err
		}
		list, err := tracker.Components(ctx, tx, p.ID)
		if err != nil {
			return nil, err
		}
		out := []Component{}
		for _, cm := range list {
			out = append(out, Component{Name: cm.Name, Description: cm.Description})
		}
		return out, nil
	})
}

func (s *Svc) Issue(ctx context.Context, c Caller, key string, o IssueOptions) (Issue, error) {
	if o.Comments < 0 || o.Comments > IssueComments {
		return Issue{}, invalid("comments", "comments is a number from 0 to 50.")
	}
	if o.History < 0 || o.History > IssueComments {
		return Issue{}, invalid("history", "history is a number from 0 to 50.")
	}
	return view(ctx, s, func(tx *sql.Tx) (Issue, error) {
		r, err := s.reader(ctx, tx, c)
		if err != nil {
			return Issue{}, err
		}
		return r.fullIssue(key, o)
	})
}

// fullIssue is an issue with its description and newest comments and
// history (FR-151.4).
func (r *reader) fullIssue(key string, o IssueOptions) (Issue, error) {
	d, err := r.issue(key)
	if err != nil {
		return Issue{}, err
	}
	names, err := people.Lookup(r.ctx, r.q, d.Assignee, d.Reporter)
	if err != nil {
		return Issue{}, err
	}
	out := Issue{IssueSummary: summary(d.Issue, names), Project: d.ProjectKey, Reporter: personPtr(names, d.Reporter),
		Children: []string{}, Links: []IssueLink{}, Created: d.Created.UTC()}
	if d.Estimate != nil {
		v := float64(*d.Estimate) / 60 // hours, as the writes take them
		out.Estimate = &v
	}
	if d.Parent != nil && r.can[d.Parent.ProjectID] && !d.Parent.Deleted {
		out.Parent = d.Parent.Key
	}
	for _, ch := range d.Children {
		if r.can[ch.ProjectID] && !ch.Deleted {
			out.Children = append(out.Children, ch.Key)
		}
	}
	for _, l := range d.Links {
		if r.can[l.Issue.ProjectID] && !l.Issue.Deleted {
			out.Links = append(out.Links, IssueLink{Kind: l.Wording, Issue: l.Issue.Key})
		}
	}
	raw, version, err := r.description(d)
	if err != nil {
		return out, err
	}
	t, err := r.docs().render(raw)
	if err != nil {
		return out, err
	}
	out.Description, out.DescriptionMarkdown, out.DescriptionExact = t.Markup, t.Markdown, t.Exact
	out.Version = strconv.FormatInt(d.Version, 10) + "." + strconv.FormatInt(version, 10)
	cs, err := r.comments(d.ID, "", o.Comments)
	if err != nil {
		return out, err
	}
	out.Comments, out.CommentsNext = cs.Comments, cs.Next
	hs, err := r.history(d.ID, "", o.History)
	if err != nil {
		return out, err
	}
	out.History, out.HistoryNext = hs.History, hs.Next
	return out, nil
}

func (s *Svc) Comments(ctx context.Context, c Caller, key, cursor string) (CommentPage, error) {
	return view(ctx, s, func(tx *sql.Tx) (CommentPage, error) {
		r, err := s.reader(ctx, tx, c)
		if err != nil {
			return CommentPage{}, err
		}
		d, err := r.issue(key)
		if err != nil {
			return CommentPage{}, err
		}
		return r.comments(d.ID, cursor, IssueComments)
	})
}

// comments are an issue's comments, newest first, n a page, from before
// the cursor: "<created ms>.<id>" of the last one before. Deleted and
// hidden comments are left out. Next is set when older ones remain, for
// n 0 too.
func (r *reader) comments(issue, cursor string, n int) (CommentPage, error) {
	var beforeAt int64
	var beforeID string
	if cursor != "" {
		at, id, ok := strings.Cut(cursor, ".")
		n, err := strconv.ParseInt(at, 10, 64)
		if !ok || err != nil || id == "" {
			return CommentPage{}, refused("cursor", "The cursor is not one this list gave.")
		}
		beforeAt, beforeID = n, id
	}
	all, err := tracker.Comments(r.ctx, r.q, issue)
	if err != nil {
		return CommentPage{}, err
	}
	var list []tracker.Comment
	for i := len(all) - 1; i >= 0; i-- {
		cm := all[i]
		if cm.IsDeleted() || cm.IsHidden() {
			continue
		}
		if cursor != "" {
			at := cm.Created.UnixMilli()
			if at > beforeAt || at == beforeAt && cm.ID >= beforeID {
				continue
			}
		}
		list = append(list, cm)
	}
	page := CommentPage{Comments: []Comment{}}
	switch {
	case len(list) > n && n == 0:
		// Before a time after the newest: every one.
		page.Next = strconv.FormatInt(list[0].Created.UnixMilli()+1, 10) + ".0"
		list = nil
	case len(list) > n:
		list = list[:n]
		lastC := list[len(list)-1]
		page.Next = strconv.FormatInt(lastC.Created.UnixMilli(), 10) + "." + lastC.ID
	}
	var ids []string
	for _, cm := range list {
		ids = append(ids, cm.Author)
	}
	names, err := people.Lookup(r.ctx, r.q, ids...)
	if err != nil {
		return page, err
	}
	docs := r.docs()
	for _, cm := range list {
		t, err := docs.render(cm.Body)
		if err != nil {
			return page, err
		}
		page.Comments = append(page.Comments, Comment{ID: cm.ID, Author: person(names[cm.Author]), Created: cm.Created.UTC(), Body: t.Markup, Markdown: t.Markdown})
	}
	return page, nil
}

func (s *Svc) History(ctx context.Context, c Caller, key, cursor string) (HistoryPage, error) {
	return view(ctx, s, func(tx *sql.Tx) (HistoryPage, error) {
		r, err := s.reader(ctx, tx, c)
		if err != nil {
			return HistoryPage{}, err
		}
		d, err := r.issue(key)
		if err != nil {
			return HistoryPage{}, err
		}
		return r.history(d.ID, cursor, IssueComments)
	})
}

// history is an issue's history (FR-68), newest first, size a page, from
// before the cursor: "<version>.<n>" of the last entry before, the n-th
// of its version. Next is set when older ones remain, for size 0 too.
func (r *reader) history(issue, cursor string, size int) (HistoryPage, error) {
	type at struct{ v, n int64 }
	var before *at
	if cursor != "" {
		v, n, ok := strings.Cut(cursor, ".")
		vi, err1 := strconv.ParseInt(v, 10, 64)
		ni, err2 := strconv.ParseInt(n, 10, 64)
		if !ok || err1 != nil || err2 != nil {
			return HistoryPage{}, refused("cursor", "The cursor is not one this list gave.")
		}
		before = &at{vi, ni}
	}
	all, err := tracker.HistoryFor(r.ctx, r.q, issue, func(p string) bool { return r.can[p] })
	if err != nil {
		return HistoryPage{}, err
	}
	keys := make([]at, len(all))
	for i, e := range all {
		keys[i] = at{e.Version, 0}
		if i > 0 && all[i-1].Version == e.Version {
			keys[i].n = keys[i-1].n + 1
		}
	}
	var picked []int
	for i := len(all) - 1; i >= 0; i-- {
		k := keys[i]
		if before != nil && (k.v > before.v || k.v == before.v && k.n >= before.n) {
			continue
		}
		picked = append(picked, i)
	}
	page := HistoryPage{History: []HistoryEntry{}}
	switch {
	case len(picked) > size && size == 0:
		// Before the place after the newest: every one.
		k := keys[picked[0]]
		page.Next = strconv.FormatInt(k.v, 10) + "." + strconv.FormatInt(k.n+1, 10)
		picked = nil
	case len(picked) > size:
		picked = picked[:size]
		k := keys[picked[len(picked)-1]]
		page.Next = strconv.FormatInt(k.v, 10) + "." + strconv.FormatInt(k.n, 10)
	}
	var ids []string
	for _, i := range picked {
		ids = append(ids, all[i].Actor)
	}
	names, err := people.Lookup(r.ctx, r.q, ids...)
	if err != nil {
		return page, err
	}
	for _, i := range picked {
		e := all[i]
		page.History = append(page.History, HistoryEntry{At: e.At.UTC(), Person: person(names[e.Actor]), Field: e.Field,
			From: historyValue(e.Field, e.OldRaw, e.Old), To: historyValue(e.Field, e.NewRaw, e.New)})
	}
	return page, nil
}

// historyValue is a history entry's value: null for none, an id with its
// name for the fields that hold ids, else the value as the page shows it.
func historyValue(field, raw, shown string) json.RawMessage {
	if raw == "" && shown == "" || field == tracker.FieldDescription {
		return json.RawMessage("null")
	}
	var v any = shown
	switch field {
	case tracker.FieldStatus, tracker.FieldType, tracker.FieldPriority, tracker.FieldAssignee, tracker.FieldSprint, tracker.FieldCategory:
		v = map[string]string{"id": raw, "name": shown}
	}
	b, _ := json.Marshal(v)
	return b
}

// view runs fn in a read transaction and turns its error into the one a
// client gets.
func view[T any](ctx context.Context, s *Svc, fn func(tx *sql.Tx) (T, error)) (T, error) {
	v, err := s.db.ViewValue(ctx, fn)
	return v, apiError(err, "It")
}
