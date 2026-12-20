package tracker

import (
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"

	"github.com/zweiundeins/lith/events"
	"github.com/zweiundeins/lith/writer"
	"github.com/zweiundeins/prosemirror-go"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/editing"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tabs"
)

// AnyVersion is a Seen that applies a change to the version the issue
// has now: an API call without If-Match (FR-151.7).
const AnyVersion int64 = math.MaxInt64

// UpdateIssue changes several fields of an issue in one command, for the
// API's PATCH (FR-151.6): every field changes, or, if one is refused,
// none. Each field is decided as its single-field command decides it, so
// the events, history, notifications and topics are theirs. Seen is the
// issue's version the client read: a field someone else changed after it
// refuses the whole change with a *Conflict whose Fields name each such
// field, in updateFields' order (MP-08); AnyVersion skips the check.
type UpdateIssue struct {
	By    tabs.By
	Issue string
	Seen  int64
	// Strict counts the actor's own changes since Seen as conflicts too:
	// the API's If-Match (FR-151.7). The pages leave it false (MP-08).
	Strict bool
	// Edits are the fields to change, one each: summary, type, status,
	// priority, assignee, parent, due, points, estimate, remaining,
	// sprint, ref, session. An empty Text, or a nil Num, clears an optional field.
	Edits []FieldEdit
	// Labels, when not nil, replace the issue's labels. Labels merge and
	// have no version, so they never conflict.
	Labels *[]string
	// Description, when not nil, replaces the description.
	Description *DescriptionEdit
}

// FieldEdit is a new value of one field, as the single-field commands
// take it: ids for people, issues and sprints, YYYY-MM-DD for a date,
// minutes for an estimate.
type FieldEdit struct {
	Field string
	Text  string
	Num   *int
}

// DescriptionEdit replaces a description with a whole document (empty
// for a blank one). Seen is the version of the description's document
// the client read: a commit since refuses the change as a conflict on
// the description; AnyVersion skips the check (FR-151.7).
type DescriptionEdit struct {
	Doc  json.RawMessage
	Seen int64
}

var updateFields = []string{FieldSummary, FieldType, FieldStatus, FieldPriority, FieldAssignee, FieldParent,
	FieldDue, FieldPoints, FieldEstimate, FieldRemaining, FieldSprint, FieldRef, FieldSession}

func (c UpdateIssue) Validate() error {
	if err := checkBy(c.By); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, f := range c.Edits {
		if !slices.Contains(updateFields, f.Field) || seen[f.Field] {
			return errors.New("tracker: a malformed update")
		}
		seen[f.Field] = true
		switch f.Field {
		case FieldAssignee:
			if !validPerson(f.Text) {
				return errors.New("tracker: a malformed assignee")
			}
		case FieldParent, FieldSprint:
			if f.Text != "" && !ValidID(f.Text) {
				return errors.New("tracker: a malformed " + f.Field)
			}
		}
	}
	return nil
}

// update is UpdateIssue with what its command read for the decision.
type update struct {
	edits  []edit
	labels *[]string
	desc   *conflictErr // the description's conflict, decided in Apply
}

// conflicts are the fields of one update that someone else changed.
type conflicts []*conflictErr

func (c conflicts) Error() string { return c[0].Error() }

var updateDecider = issueDecider(decideUpdate)

func decideUpdate(c update, s IssueState) ([]IssueEvent, error) {
	switch {
	case !s.Exists:
		return nil, errNoIssue
	case s.Deleted:
		return nil, errDeleted
	}
	// A type and a parent that change together are decided against each
	// other's new value: a story becomes a subtask of another story.
	view := s
	for _, e := range c.edits {
		switch e.Field {
		case FieldType:
			view.Type = IssueType(e.Text)
		case FieldParent:
			view.Parent = e.Text
		}
	}
	var evs []IssueEvent
	var cs conflicts
	for _, e := range c.edits {
		st := s
		switch e.Field {
		case FieldType:
			st.Parent = view.Parent
		case FieldParent:
			st.Type = view.Type
		}
		out, err := decideEdit(e, st)
		var ce *conflictErr
		switch {
		case errors.As(err, &ce):
			cs = append(cs, ce)
		case err != nil:
			return nil, err
		}
		evs = append(evs, out...)
	}
	if c.labels != nil {
		now, err := labelSet(nil, *c.labels, nil)
		if err != nil {
			return nil, err
		}
		if e := (LabelsChanged{Added: added(s.Labels, now), Removed: added(now, s.Labels)}); len(e.Added)+len(e.Removed) > 0 {
			evs = append(evs, e)
		}
	}
	if c.desc != nil {
		cs = append(cs, c.desc)
	}
	if len(cs) > 0 {
		return nil, cs
	}
	return evs, nil
}

func (c UpdateIssue) Apply(tx *writer.Tx) error {
	s, err := issueState(tx, c.Issue)
	if err != nil {
		return err
	}
	if err := require(tx, c.By, access.EditIssues, s.Project); err != nil {
		return err
	}
	p, err := projectState(tx, s.Project)
	if err != nil {
		return err
	}
	if err := acted(tx, s.Project, c.By.Actor.ID, at(c.By)); err != nil {
		return err
	}
	u := update{labels: c.Labels}
	var fields []string
	parent := -1
	edits := slices.Clone(c.Edits) // in a fixed order: a type before its parent
	slices.SortStableFunc(edits, func(a, b FieldEdit) int {
		return slices.Index(updateFields, a.Field) - slices.Index(updateFields, b.Field)
	})
	for _, f := range edits {
		e := edit{Field: f.Field, Seen: c.Seen, Text: f.Text, Num: f.Num}
		if f.Field == FieldDue || f.Field == FieldRef || f.Field == FieldSession {
			e.Text = strings.TrimSpace(f.Text)
		}
		if err := prepareEdit(tx, c.By, c.Issue, s, p, &e); err != nil {
			return err
		}
		if f.Field == FieldParent {
			parent = len(u.edits)
		}
		u.edits = append(u.edits, e)
		fields = append(fields, f.Field)
	}
	if parent >= 0 { // a type decided with the new parent
		for i := range u.edits {
			if u.edits[i].Field == FieldType {
				u.edits[i].parent = u.edits[parent].parent
			}
		}
	}
	if !c.Strict {
		own, err := ownChanges(tx, c.By, c.Issue, s, c.Seen, fields...)
		if err != nil {
			return err
		}
		for i := range u.edits {
			u.edits[i].own = own
		}
	}
	d, err := c.prepareDescription(tx, s, &u)
	if err != nil {
		return err
	}
	err = events.Execute(Store(), tx, updateDecider, IssueStream.ID(c.Issue), events.Any, u, meta(c.By))
	var cs conflicts
	switch {
	case errors.As(err, &cs):
		return c.conflict(tx, s, p, cs)
	case err != nil:
		return err
	}
	if parent >= 0 {
		if err := setParentRow(tx, c.Issue, u.edits[parent].Text); err != nil {
			return err
		}
	}
	if d == nil {
		return nil
	}
	if err := ensureDesc(tx, c.By, c.Issue, s); err != nil {
		return err
	}
	if _, err := editing.CommitWhole(descDocs, tx, c.By, c.Issue, d.doc, "set-"+c.By.Op, FieldDescription, checkDesc); err != nil {
		return err
	}
	if s, err = issueState(tx, c.Issue); err != nil {
		return err
	}
	_, err = cutDescription(tx, meta(c.By), c.Issue, s)
	return err
}

// newDesc is a description an update brings, checked.
type newDesc struct {
	doc  prosemirror.Doc
	head int64 // the document's version before the update, 0 without one
}

// prepareDescription checks the update's description and its version;
// nil when it brings none.
func (c UpdateIssue) prepareDescription(tx *writer.Tx, s IssueState, u *update) (*newDesc, error) {
	if c.Description == nil {
		return nil, nil
	}
	if s.Hidden {
		return nil, errDeleted
	}
	if _, err := description(c.Description.Doc); err != nil {
		return nil, err
	}
	d, err := descDoc(tx, c.Description.Doc)
	if err != nil {
		return nil, err
	}
	nd := &newDesc{doc: d}
	ds, err := descDocs.State(tx, c.Issue)
	switch {
	case errors.Is(err, access.ErrNotFound):
	case err != nil:
		return nil, err
	default:
		nd.head = ds.Version
	}
	if c.Description.Seen != AnyVersion && c.Description.Seen != nd.head {
		u.desc = &conflictErr{Field: FieldDescription, Version: nd.head}
	}
	return nd, nil
}

// conflict is MP-08.3's refusal of an update, for its first conflicting
// field, with every such field in Fields.
func (c UpdateIssue) conflict(tx *writer.Tx, s IssueState, p ProjectState, cs conflicts) error {
	var fields []string
	for _, ce := range cs {
		fields = append(fields, ce.Field)
	}
	first := cs[0]
	if first.Field != FieldDescription {
		err := fieldConflict(tx, c.By, c.Issue, s, p, first)
		var out *Conflict
		if errors.As(err, &out) {
			out.Fields = fields
		}
		return err
	}
	// The description's version counts its document's commits.
	ctx := tx.Context()
	out := &Conflict{Kind: "conflict", Field: FieldDescription, Label: FieldLabel(FieldDescription), Version: s.Version, Fields: fields}
	name, when := "Someone", at(c.By)
	if m, err := eventMeta(ctx, tx, DescDocStream.ID(c.Issue), first.Version); err == nil && m.Actor != "" {
		if who, err := people.Get(ctx, tx, m.Actor); err == nil {
			out.By, name = m.Actor, who.Name
		}
		if !m.At.IsZero() {
			when = m.At
		}
	} else if err != nil {
		return err
	}
	out.Name, out.At = name, when.UnixMilli()
	out.Msg = conflictMessage(FieldDescription, name, "", "", Ago(when, at(c.By)))
	return out
}
