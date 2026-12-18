package api

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tracker"
)

// Activity is the changes of issues the person may read (FR-151.4,
// FR-69), oldest first, ActivitySize a page, after a cursor (a position
// in the event log) or from a time; 24 hours back without either. Next is
// always set: the position read up to, so a client polls with it.
func (s *Svc) Activity(ctx context.Context, c Caller, in ActivityQuery) (ActivityPage, error) {
	var from int64
	if in.Cursor != "" {
		n, err := strconv.ParseInt(in.Cursor, 10, 64)
		if err != nil || n < 0 {
			return ActivityPage{}, refused("cursor", "The cursor is not one this list gave.")
		}
		from = n
	}
	since := in.Since
	if in.Cursor == "" && since.IsZero() {
		since = s.now().Add(-24 * time.Hour)
	}
	return view(ctx, s, func(tx *sql.Tx) (ActivityPage, error) {
		r, err := s.reader(ctx, tx, c)
		if err != nil {
			return ActivityPage{}, err
		}
		only := ""
		if in.Project != "" {
			p, err := r.project(in.Project)
			if err != nil {
				return ActivityPage{}, err
			}
			only = p.ID
		}
		if in.Cursor == "" {
			if from, err = before(ctx, tx, since); err != nil {
				return ActivityPage{}, err
			}
		}
		return r.activity(from, only)
	})
}

// before is the position of the last event before t: positions follow
// the times of their commands, so a binary search over them finds it.
func before(ctx context.Context, tx *sql.Tx, t time.Time) (int64, error) {
	var head int64
	if err := tx.QueryRowContext(ctx, `SELECT coalesce(max(position), 0) FROM lith_events`).Scan(&head); err != nil {
		return 0, err
	}
	at := t.UnixMilli()
	lo, hi := int64(0), head // the answer is in [lo, hi]
	for lo < hi {
		mid := lo + (hi-lo+1)/2
		var pos, evAt int64
		err := tx.QueryRowContext(ctx, `SELECT position, at FROM lith_events WHERE position >= ? ORDER BY position LIMIT 1`, mid).Scan(&pos, &evAt)
		if err != nil {
			return 0, err
		}
		if pos <= hi && evAt < at {
			lo = pos
		} else {
			hi = mid - 1
		}
	}
	return lo, nil
}

// logEvent is an event of the log as the activity reads it.
type logEvent struct {
	pos   int64
	kind  string // the stream
	id    string // the stream's id
	typ   string
	data  string
	at    int64
	actor string
}

const activityBatch = 256

func (r *reader) activity(from int64, only string) (ActivityPage, error) {
	page := ActivityPage{Changes: []Change{}}
	pos, read := from, 0
	type pending struct {
		Change
		issueID string
		pos     int64
	}
	var found []pending
	for len(found) < ActivitySize && read < maxActivityRun {
		evs, upto, done, err := r.events(pos)
		if err != nil {
			return page, err
		}
		read += len(evs)
		ids := map[string]bool{}
		var batch []pending
		for _, ev := range evs {
			ch, issue, ok := change(ev)
			if ok {
				batch = append(batch, pending{ch, issue, ev.pos})
				ids[issue] = true
			}
		}
		where, err := r.issuesAt(ids)
		if err != nil {
			return page, err
		}
		stopped := false
		for _, p := range batch {
			w, ok := where[p.issueID]
			if !ok || !r.can[w.project] || only != "" && w.project != only {
				continue
			}
			p.Issue = w.key
			found = append(found, p)
			if len(found) == ActivitySize {
				pos, stopped = p.pos, true
				break
			}
		}
		if !stopped {
			pos = upto
		}
		if done || stopped {
			break
		}
	}
	page.Next = strconv.FormatInt(pos, 10)
	var actors []string
	for _, p := range found {
		actors = append(actors, p.Person.ID)
	}
	names, err := people.Lookup(r.ctx, r.q, actors...)
	if err != nil {
		return page, err
	}
	for _, p := range found {
		p.Person = person(names[p.Person.ID])
		page.Changes = append(page.Changes, p.Change)
	}
	return page, nil
}

// events are the issues' and issue comments' events after pos in log
// order, the position they reach (no event of either kind up to it is
// left out), and whether that is the log's end.
func (r *reader) events(pos int64) ([]logEvent, int64, bool, error) {
	var all []logEvent
	upto, done := int64(-1), true
	for _, kind := range []string{tracker.IssueStream.Kind(), tracker.CommentStream.Kind()} {
		typ := ""
		if kind == tracker.CommentStream.Kind() {
			typ = tracker.CommentAddedType.Name()
		}
		rows, err := r.q.QueryContext(r.ctx, `SELECT position, stream_id, type, data, at, coalesce(actor, '') FROM lith_events
			WHERE stream = ? AND position > ? AND (? = '' OR type = ?) ORDER BY position LIMIT ?`, kind, pos, typ, typ, activityBatch)
		if err != nil {
			return nil, 0, false, err
		}
		var evs []logEvent
		for rows.Next() {
			ev := logEvent{kind: kind}
			var id any
			if err := rows.Scan(&ev.pos, &id, &ev.typ, &ev.data, &ev.at, &ev.actor); err != nil {
				rows.Close()
				return nil, 0, false, err
			}
			ev.id, _ = id.(string)
			evs = append(evs, ev)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, 0, false, err
		}
		if len(evs) == activityBatch {
			done = false
			if last := evs[len(evs)-1].pos; upto < 0 || last < upto {
				upto = last
			}
		}
		all = append(all, evs...)
	}
	if done {
		var head int64
		if err := r.q.QueryRowContext(r.ctx, `SELECT coalesce(max(position), 0) FROM lith_events`).Scan(&head); err != nil {
			return nil, 0, false, err
		}
		upto = max(head, pos)
	}
	all = slices.DeleteFunc(all, func(e logEvent) bool { return e.pos > upto })
	slices.SortFunc(all, func(a, b logEvent) int { return cmp.Compare(a.pos, b.pos) })
	return all, upto, done, nil
}

// issueAt is where an issue is now: its project and key.
type issueAt struct{ project, key string }

func (r *reader) issuesAt(ids map[string]bool) (map[string]issueAt, error) {
	out := map[string]issueAt{}
	if len(ids) == 0 {
		return out, nil
	}
	list, _ := json.Marshal(slices.Collect(func(yield func(string) bool) {
		for id := range ids {
			if !yield(id) {
				return
			}
		}
	}))
	rows, err := r.q.QueryContext(r.ctx, `SELECT id, project_id, key FROM issues WHERE id IN (SELECT value FROM json_each(?))`, string(list))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var w issueAt
		if err := rows.Scan(&id, &w.project, &w.key); err != nil {
			return nil, err
		}
		out[id] = w
	}
	return out, rows.Err()
}

// Kinds of a change (FR-151.4).
const (
	KindCreated   = "created"
	KindChanged   = "changed"
	KindCommented = "commented"
	KindDeleted   = "deleted"
	KindRestored  = "restored"
)

// change is the change an event makes, and its issue's id; a move that
// changes only the rank is none.
func change(ev logEvent) (Change, string, bool) {
	ch := Change{At: time.UnixMilli(ev.at).UTC(), Person: Person{ID: ev.actor}}
	if ev.kind == tracker.CommentStream.Kind() {
		var c struct {
			Subject   string `json:"subject"`
			SubjectID string `json:"subject_id"`
		}
		if json.Unmarshal([]byte(ev.data), &c) != nil || c.Subject != tracker.SubjectIssue {
			return ch, "", false
		}
		ch.Kind = KindCommented
		return ch, c.SubjectID, true
	}
	name, _ := strings.CutPrefix(ev.typ, "issue.")
	switch name {
	case "created":
		ch.Kind = KindCreated
	case "deleted", "hidden":
		ch.Kind = KindDeleted
	case "unhidden":
		ch.Kind = KindRestored
	case "moved":
		var m struct {
			From string `json:"from_status"`
			To   string `json:"status"`
		}
		if json.Unmarshal([]byte(ev.data), &m) != nil || m.From == m.To {
			return ch, "", false
		}
		ch.Kind, ch.Fields = KindChanged, []string{tracker.FieldStatus}
	case "watchers_added", "watcher_removed":
		ch.Kind, ch.Fields = KindChanged, []string{tracker.FieldWatchers}
	case "link_added", "link_removed":
		ch.Kind, ch.Fields = KindChanged, []string{tracker.FieldLinks}
	case "page_linked", "page_unlinked":
		ch.Kind, ch.Fields = KindChanged, []string{"pages"}
	default:
		field, ok := strings.CutSuffix(name, "_changed")
		if !ok {
			return ch, "", false
		}
		ch.Kind, ch.Fields = KindChanged, []string{field}
	}
	return ch, ev.id, true
}
