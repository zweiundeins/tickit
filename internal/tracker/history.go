package tracker

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/zweiundeins/lith/events"
	"github.com/zweiundeins/lith/sqlite"
	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/people"
)

// Entry is one change of an issue's history (FR-68.1): who changed which
// field when, from what to what, as a person reads the values (names,
// keys, "2h 30m"). Field is one of the Field constants, or "created" and
// "deleted". A description's change has no values, only the others who
// edited that version with the actor (New): "changed the description",
// compared at /issues/<id>/description?v=<Version>; a version of the
// co-edited description that changed nothing is left out. OldRaw and
// NewRaw are the values as stored: ids, dates.
type Entry struct {
	Version  int64
	Position int64
	Actor    string
	At       time.Time
	Type     string // the event type: "issue.priority_changed"
	Field    string
	Old      string
	New      string
	OldRaw   string
	NewRaw   string
}

// The Field of the entries that change no one field.
const (
	EntryCreated = "created"
	EntryDeleted = "deleted"
)

// pending is an entry whose values still need names.
type pending struct {
	Entry
	project string   // whose workflow names the statuses
	people  []string // for watchers and the description: the people Old or New name
	outward bool     // for links: how the issue holds it
}

// historyHead is what an entry depends on beside its event: the project
// the issue is in and a digest of its description.
type historyHead struct {
	project string
	desc    []byte
}

// historyEntry is the entry an event makes, if any.
func historyEntry(h historyHead, actor string, data IssueEvent) (p pending, ok bool) {
	p.project = h.project
	set := func(field, old, new string) {
		p.Field, p.OldRaw, p.NewRaw, ok = field, old, new, true
	}
	switch e := data.(type) {
	case IssueCreated:
		set(EntryCreated, "", e.Key)
	case SummaryChanged:
		set(FieldSummary, e.From, e.To)
	case DescriptionChanged:
		if bytes.Equal(descDigest(e.To), h.desc) {
			break // a version of the co-edited description that changed nothing
		}
		var others []string
		for _, id := range e.Editors {
			if id != actor {
				others = append(others, id)
			}
		}
		set(FieldDescription, "", strings.Join(others, " "))
	case TypeChanged:
		set(FieldType, string(e.From), string(e.To))
	case StatusChanged:
		set(FieldStatus, e.From, e.To)
	case CategoryChanged:
		set(FieldCategory, string(e.From), string(e.To))
	case Moved:
		if e.FromStatus != e.Status {
			set(FieldStatus, e.FromStatus, e.Status)
		} else {
			set(FieldRank, e.FromRank, e.Rank)
		}
	case PriorityChanged:
		set(FieldPriority, string(e.From), string(e.To))
	case AssigneeChanged:
		set(FieldAssignee, e.From, e.To)
	case ParentChanged:
		set(FieldParent, e.From, e.To)
	case DueChanged:
		set(FieldDue, e.From, e.To)
	case RefChanged:
		set(FieldRef, e.From, e.To)
	case SessionChanged:
		set(FieldSession, e.From, e.To)
	case PointsChanged:
		set(FieldPoints, intString(e.From), intString(e.To))
	case EstimateChanged:
		set(FieldEstimate, intString(e.From), intString(e.To))
	case RemainingChanged:
		set(FieldRemaining, intString(e.From), intString(e.To))
	case SprintChanged:
		set(FieldSprint, e.From, e.To)
	case LabelsChanged:
		set(FieldLabels, strings.Join(e.Removed, ", "), strings.Join(e.Added, ", "))
	case ComponentsChanged:
		set(FieldComponents, strings.Join(e.Removed, ", "), strings.Join(e.Added, ", "))
	case WatchersAdded:
		set(FieldWatchers, "", strings.Join(e.People, " "))
	case WatcherRemoved:
		set(FieldWatchers, e.Person, "")
	case LinkAdded:
		set(FieldLinks, "", string(e.Link)+" "+e.Issue)
		p.outward = e.Outward
	case LinkRemoved:
		set(FieldLinks, string(e.Link)+" "+e.Issue, "")
		p.outward = e.Outward
	case PageLinked:
		set(FieldPages, "", e.Title)
	case PageUnlinked:
		set(FieldPages, e.Title, "")
	case IssueDeleted:
		set(EntryDeleted, "", "")
	case KeyChanged:
		set(FieldKey, e.From, e.To)
	case ProjectChanged:
		set(FieldProject, e.FromKey, e.Key)
		p.project = e.Project
	}
	if ok && (p.Field == FieldWatchers || p.Field == FieldDescription) {
		p.people = strings.Fields(p.OldRaw + " " + p.NewRaw)
	}
	if p.Field != FieldStatus {
		p.project = "" // only a status needs its workflow's names
	}
	return p, ok
}

// advance is the head after an event.
func (h historyHead) advance(data IssueEvent) (historyHead, bool) {
	switch e := data.(type) {
	case IssueCreated:
		return historyHead{project: e.Project, desc: descDigest(e.Description)}, true
	case DescriptionChanged:
		h.desc = descDigest(e.To)
		return h, true
	case ProjectChanged:
		h.project = e.Project
		return h, true
	}
	return h, false
}

// descDigest is a digest of a description as the log stores it; nil for
// none.
func descDigest(raw json.RawMessage) []byte {
	c := canonical(raw)
	if c == nil {
		return nil
	}
	sum := sha256.Sum256(c)
	return sum[:]
}

// History is an issue's history (FR-68.1), oldest first, read from the
// projection issue_history. While the projection is first built, it is
// read from the issue's stream.
func History(ctx context.Context, q sqlite.Querier, issue string) ([]Entry, error) {
	return HistoryFor(ctx, q, issue, nil)
}

// RestrictedIssue is how a history names an issue of a project its
// reader may not read (NFR-01.2): no key.
const RestrictedIssue = "a restricted issue"

// HistoryFor is History as a reader sees it: a parent or linked issue of
// a project can refuses shows as RestrictedIssue. A nil can reads all.
func HistoryFor(ctx context.Context, q sqlite.Querier, issue string, can func(project string) bool) ([]Entry, error) {
	out, err := readHistory(ctx, q, historyAll, issue)
	if err != nil {
		return nil, err
	}
	if out == nil {
		return historyFromLog(ctx, q, issue, can)
	}
	return named(ctx, q, out, can)
}

// HistoryAt is the entries an issue's change to version made (FR-70),
// and the version of its newest entry.
func HistoryAt(ctx context.Context, q sqlite.Querier, issue string, version int64) ([]Entry, int64, error) {
	return HistoryAtFor(ctx, q, issue, version, nil)
}

// HistoryAtFor is HistoryAt as a reader sees it, as HistoryFor says.
func HistoryAtFor(ctx context.Context, q sqlite.Querier, issue string, version int64, can func(project string) bool) ([]Entry, int64, error) {
	var latest int64
	if err := q.QueryRowContext(ctx, `SELECT coalesce(max(version), 0) FROM issue_history WHERE issue_id = ?`, issue).Scan(&latest); err != nil {
		return nil, 0, err
	}
	if latest == 0 {
		all, err := historyFromLog(ctx, q, issue, can)
		var at []Entry
		for _, e := range all {
			latest = max(latest, e.Version)
			if e.Version == version {
				at = append(at, e)
			}
		}
		return at, latest, err
	}
	out, err := readHistory(ctx, q, historyAt, issue, version)
	if err != nil {
		return nil, 0, err
	}
	entries, err := named(ctx, q, out, can)
	return entries, latest, err
}

const (
	historyAll = `SELECT version, position, actor, at, type, field, old, new, project_id, outward
		FROM issue_history WHERE issue_id = ? ORDER BY version`
	historyAt = `SELECT version, position, actor, at, type, field, old, new, project_id, outward
		FROM issue_history WHERE issue_id = ? AND version = ?`
)

func readHistory(ctx context.Context, q sqlite.Querier, query string, args ...any) ([]pending, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []pending
	for rows.Next() {
		var p pending
		var at int64
		if err := rows.Scan(&p.Version, &p.Position, &p.Actor, &at, &p.Type, &p.Field, &p.OldRaw, &p.NewRaw, &p.project, &p.outward); err != nil {
			return nil, err
		}
		p.At = fromMillis(at)
		if p.Field == FieldWatchers || p.Field == FieldDescription {
			p.people = strings.Fields(p.OldRaw + " " + p.NewRaw)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// historyFromLog reads an issue's history from its stream, when the
// projection holds none of it.
func historyFromLog(ctx context.Context, q sqlite.Querier, issue string, can func(string) bool) ([]Entry, error) {
	var out []pending
	var h historyHead
	for r, err := range events.Load(ctx, Store(), q, IssueStream.ID(issue), 0) {
		if err != nil {
			return nil, err
		}
		if p, ok := historyEntry(h, r.Actor, r.Data); ok {
			p.Version, p.Position, p.Actor, p.At, p.Type = r.Version, r.Position, r.Actor, r.At, r.Type
			out = append(out, p)
		}
		h, _ = h.advance(r.Data)
	}
	return named(ctx, q, out, can)
}

// named gives the entries' values the names they show as.
func named(ctx context.Context, q sqlite.Querier, out []pending, can func(string) bool) ([]Entry, error) {
	if len(out) == 0 {
		return nil, nil
	}
	personIDs, issueIDs, sprintIDs := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, p := range out {
		personIDs[p.Actor] = true
		for _, id := range p.people {
			personIDs[id] = true
		}
		switch p.Field {
		case FieldAssignee:
			personIDs[p.OldRaw], personIDs[p.NewRaw] = true, true
		case FieldParent:
			issueIDs[p.OldRaw], issueIDs[p.NewRaw] = true, true
		case FieldSprint:
			sprintIDs[p.OldRaw], sprintIDs[p.NewRaw] = true, true
		case FieldLinks:
			for _, raw := range []string{p.OldRaw, p.NewRaw} {
				if _, id, ok := strings.Cut(raw, " "); ok {
					issueIDs[id] = true
				}
			}
		}
	}
	names, err := lookupNames(ctx, q, personIDs, issueIDs, sprintIDs, out, can)
	if err != nil {
		return nil, err
	}
	entries := make([]Entry, len(out))
	for i, p := range out {
		e := p.Entry
		e.Old, e.New = names.show(p, p.OldRaw, false), names.show(p, p.NewRaw, true)
		entries[i] = e
	}
	return entries, nil
}

// historyProjector keeps issue_history, an issue's entries by version,
// and issue_history_heads, what the next entry depends on.
var historyProjector = events.NewProjector(IssueStream, "tracker_history", historyVersion,
	historyHandler(IssueCreatedType), historyHandler(SummaryChangedType), historyHandler(DescriptionChangedType),
	historyHandler(TypeChangedType), historyHandler(StatusChangedType), historyHandler(MovedType),
	historyHandler(CategoryChangedType), historyHandler(PriorityChangedType), historyHandler(AssigneeChangedType),
	historyHandler(ParentChangedType), historyHandler(DueChangedType), historyHandler(RefChangedType), historyHandler(SessionChangedType), historyHandler(PointsChangedType),
	historyHandler(EstimateChangedType), historyHandler(RemainingChangedType), historyHandler(SprintChangedType),
	historyHandler(LabelsChangedType), historyHandler(ComponentsChangedType), historyHandler(WatchersAddedType),
	historyHandler(WatcherRemovedType), historyHandler(LinkAddedType), historyHandler(LinkRemovedType),
	historyHandler(IssueDeletedType), historyHandler(ProjectChangedType), historyHandler(KeyChangedType), historyHandler(PageLinkedType),
	historyHandler(PageUnlinkedType),
	events.Ignore(IssueHiddenType), events.Ignore(IssueUnhiddenType), events.Ignore(RerankedType),
).Tables("issue_history", "issue_history_heads")

const historyVersion = 1

// HistoryTopic is touched when the history's projection is built anew: a
// page that read an issue's history from its stream reads the projection.
var HistoryTopic = historyProjector.Topic()

func historyHandler[T IssueEvent](t events.Type[string, IssueEvent, T]) events.Handler[string, IssueEvent] {
	return events.Handle(t, func(tx *writer.Tx, r events.Record[string, T]) error {
		return projectHistory(tx, events.Record[string, IssueEvent]{Position: r.Position, ID: r.ID, Version: r.Version, Type: r.Type, Data: r.Data, Meta: r.Meta})
	})
}

func projectHistory(tx *writer.Tx, r events.Record[string, IssueEvent]) error {
	var h historyHead
	err := tx.QueryRow(`SELECT project_id, description FROM issue_history_heads WHERE issue_id = ?`, r.ID).Scan(&h.project, &h.desc)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if p, ok := historyEntry(h, r.Actor, r.Data); ok {
		if _, err := tx.Exec(`INSERT INTO issue_history (issue_id, version, position, actor, at, type, field, old, new, project_id, outward)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			r.ID, r.Version, r.Position, r.Actor, millis(r.At), r.Type, p.Field, p.OldRaw, p.NewRaw, p.project, p.outward); err != nil {
			return err
		}
		tx.Touch(IssueTopic(r.ID))
	}
	if h, changed := h.advance(r.Data); changed {
		_, err := tx.Exec(`INSERT INTO issue_history_heads (issue_id, project_id, description) VALUES (?, ?, ?)
			ON CONFLICT (issue_id) DO UPDATE SET project_id = excluded.project_id, description = excluded.description`, r.ID, h.project, h.desc)
		return err
	}
	return nil
}

// names are what History's values show as.
type names struct {
	people    map[string]people.Person
	keys      map[string]string
	sprints   map[string]string
	workflows map[string]Workflow
}

func lookupNames(ctx context.Context, q sqlite.Querier, personIDs, issueIDs, sprintIDs map[string]bool, out []pending, can func(string) bool) (names, error) {
	n := names{keys: map[string]string{}, sprints: map[string]string{}, workflows: map[string]Workflow{}}
	var ids []string
	for id := range personIDs {
		if id != "" {
			ids = append(ids, id)
		}
	}
	var err error
	if n.people, err = people.Lookup(ctx, q, ids...); err != nil {
		return n, err
	}
	for id := range issueIDs {
		if id == "" {
			continue
		}
		var key, project string
		if q.QueryRowContext(ctx, `SELECT key, project_id FROM issues WHERE id = ?`, id).Scan(&key, &project) == nil {
			if can != nil && !can(project) {
				key = RestrictedIssue
			}
			n.keys[id] = key
		}
	}
	for id := range sprintIDs {
		if id == "" {
			continue
		}
		var name string
		if q.QueryRowContext(ctx, `SELECT name FROM sprints WHERE id = ?`, id).Scan(&name) == nil {
			n.sprints[id] = name
		}
	}
	for _, p := range out {
		if _, ok := n.workflows[p.project]; ok || p.project == "" {
			continue
		}
		w, err := allStatuses(ctx, q, p.project)
		if err != nil {
			return n, err
		}
		n.workflows[p.project] = w
	}
	return n, nil
}

func (n names) show(p pending, raw string, isNew bool) string {
	if raw == "" {
		return ""
	}
	person := func(id string) string { return n.people[id].Name }
	switch p.Field {
	case FieldType:
		return IssueType(raw).Name()
	case FieldStatus:
		return n.workflows[p.project].Name(raw)
	case FieldCategory:
		return Category(raw).Name()
	case FieldPriority:
		return Priority(raw).Name()
	case FieldAssignee:
		return person(raw)
	case FieldParent:
		if k, ok := n.keys[raw]; ok {
			return k
		}
	case FieldDue:
		return Date(raw)
	case FieldEstimate, FieldRemaining:
		var m int
		for _, r := range raw {
			m = m*10 + int(r-'0')
		}
		return Minutes(m)
	case FieldSprint:
		if s, ok := n.sprints[raw]; ok {
			return s
		}
	case FieldWatchers, FieldDescription:
		var out []string
		for _, id := range p.people {
			out = append(out, person(id))
		}
		return strings.Join(out, ", ")
	case FieldLinks:
		t, id, _ := strings.Cut(raw, " ")
		key := n.keys[id]
		return LinkType(t).Wording(p.outward) + " " + key
	}
	return raw
}

// ActivityItem is an entry of an issue's Activity tab (FR-68.3): a change
// or a comment.
type ActivityItem struct {
	At      time.Time
	Entry   *Entry
	Comment *Comment
}

// Activity interleaves an issue's history and comments in time order;
// the history's "created" comes first.
func Activity(ctx context.Context, q sqlite.Querier, issue string) ([]ActivityItem, error) {
	hist, err := History(ctx, q, issue)
	if err != nil {
		return nil, err
	}
	comments, err := Comments(ctx, q, issue)
	if err != nil {
		return nil, err
	}
	return Interleave(hist, comments), nil
}

// Interleave is Activity of a history and comments read already.
func Interleave(hist []Entry, comments []Comment) []ActivityItem {
	var out []ActivityItem
	for i := range hist {
		out = append(out, ActivityItem{At: hist[i].At, Entry: &hist[i]})
	}
	for i := range comments {
		out = append(out, ActivityItem{At: comments[i].Created, Comment: &comments[i]})
	}
	slices.SortStableFunc(out, func(a, b ActivityItem) int { return cmp.Compare(a.At.UnixMilli(), b.At.UnixMilli()) })
	return out
}

// StateAt returns an issue as it stood at a version of its stream
// (FR-70), and the version: the newest when version is 0 or beyond it.
// An issue without events answers access.ErrNotFound.
func StateAt(ctx context.Context, q sqlite.Querier, issue string, version int64) (IssueState, int64, error) {
	var s IssueState
	for r, err := range events.Load(ctx, Store(), q, IssueStream.ID(issue), 0) {
		if err != nil {
			return s, 0, err
		}
		if version > 0 && r.Version > version {
			break
		}
		s = evolveIssue(s, r.Data)
	}
	if !s.Exists {
		return s, 0, notFound("issue", issue)
	}
	return s, s.Version, nil
}

// allStatuses is a project's statuses, those removed too: the history
// names the statuses an issue held (FR-36.2).
func allStatuses(ctx context.Context, q sqlite.Querier, project string) (Workflow, error) {
	var w Workflow
	rows, err := q.QueryContext(ctx, `SELECT id, name, category FROM statuses WHERE project_id = ? ORDER BY removed, position`, project)
	if err != nil {
		return w, err
	}
	defer rows.Close()
	for rows.Next() {
		var s Status
		if err := rows.Scan(&s.ID, &s.Name, &s.Category); err != nil {
			return w, err
		}
		w.Statuses = append(w.Statuses, s)
	}
	return w, rows.Err()
}
