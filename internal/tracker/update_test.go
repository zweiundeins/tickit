package tracker

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/zweiundeins/lith-coedit/collab"

	"github.com/zweiundeins/tickit/internal/access"
)

// history lists an issue's history as "field by actor" entries.
func (e *env) history(id string) []string {
	e.t.Helper()
	var out []string
	e.View(e.t, func(tx *sql.Tx) error {
		list, err := History(context.Background(), tx, id)
		for _, h := range list {
			out = append(out, h.Field+" by "+h.Actor)
		}
		return err
	})
	return out
}

// FR-151.6, FR-155: several fields change in one command, as their own
// commands change them: one event each, in the history by the actor;
// an empty value clears, labels are replaced.
func TestUpdateIssue(t *testing.T) {
	e := newEnv(t)
	p := e.project("WEB", true)
	epic := e.issue(sunny, CreateIssue{Project: p, Type: Epic})
	id := e.issue(rainy, CreateIssue{Project: p, Type: Story, Labels: []string{"old", "keep"}})
	before := len(e.history(id))
	e.must(UpdateIssue{By: e.by(sunny), Issue: id, Seen: AnyVersion, Edits: []FieldEdit{
		{Field: FieldSummary, Text: "Fix the login"},
		{Field: FieldPriority, Text: string(High)},
		{Field: FieldAssignee, Text: "s-priya"},
		{Field: FieldParent, Text: epic},
		{Field: FieldDue, Text: " 2026-11-01 "},
		{Field: FieldEstimate, Num: ptr(150)},
	}, Labels: &[]string{"Keep", "new"}})
	s := e.state(id)
	if s.Summary != "Fix the login" || s.Priority != High || s.Assignee != "s-priya" || s.Parent != epic || s.Due != "2026-11-01" ||
		s.Estimate == nil || *s.Estimate != 150 || !slices.Equal(s.Labels, []string{"keep", "new"}) {
		t.Fatalf("after the update: %+v", s)
	}
	h := e.history(id)[before:]
	for _, f := range []string{FieldSummary, FieldPriority, FieldAssignee, FieldParent, FieldDue, FieldEstimate, FieldLabels} {
		if !slices.Contains(h, f+" by "+sunny.ID) {
			t.Errorf("FR-155.1: no %s by sunny in %q", f, h)
		}
	}
	if got := e.row(`SELECT parent_id FROM issue_parents WHERE issue_id = ?`, id); got != epic {
		t.Errorf("issue_parents: %q", got)
	}
	// FR-151.6: an empty value clears an optional field.
	e.must(UpdateIssue{By: e.by(sunny), Issue: id, Seen: AnyVersion, Edits: []FieldEdit{
		{Field: FieldAssignee}, {Field: FieldParent}, {Field: FieldDue}, {Field: FieldEstimate},
	}, Labels: &[]string{}})
	s = e.state(id)
	if s.Assignee != "" || s.Parent != "" || s.Due != "" || s.Estimate != nil || len(s.Labels) != 0 {
		t.Errorf("after clearing: %+v", s)
	}
	if got := e.row(`SELECT count(*) FROM issue_parents WHERE issue_id = ?`, id); got != "0" {
		t.Errorf("issue_parents kept the parent")
	}
	// FR-14.3: the values the issue has store nothing.
	v := s.Version
	e.must(UpdateIssue{By: e.by(sunny), Issue: id, Seen: AnyVersion, Edits: []FieldEdit{{Field: FieldSummary, Text: "Fix the login"}}, Labels: &[]string{}})
	if e.state(id).Version != v {
		t.Error("an update to the same values was stored")
	}
	// A story becomes a subtask of another story: type and parent are
	// decided against each other's new value.
	story := e.issue(sunny, CreateIssue{Project: p, Type: Story})
	e.must(UpdateIssue{By: e.by(sunny), Issue: id, Seen: AnyVersion, Edits: []FieldEdit{
		{Field: FieldParent, Text: story}, {Field: FieldType, Text: string(Subtask)},
	}})
	if s := e.state(id); s.Type != Subtask || s.Parent != story {
		t.Errorf("type and parent: %s %s", s.Type, s.Parent)
	}
}

// FR-151.6: if one field is refused, none is stored.
func TestUpdateIssueAtomic(t *testing.T) {
	e := newEnv(t)
	p := e.project("WEB", true)
	id := e.issue(rainy, CreateIssue{Project: p, Summary: "Before"})
	v := e.state(id).Version
	e.Touched()
	err := e.do(UpdateIssue{By: e.by(sunny), Issue: id, Seen: AnyVersion, Edits: []FieldEdit{
		{Field: FieldPriority, Text: string(Critical)},
		{Field: FieldSummary, Text: strings.Repeat("x", MaxSummary+1)},
	}, Labels: &[]string{"fine"}, Description: &DescriptionEdit{Doc: PlainDoc("New"), Seen: AnyVersion}})
	if got := refusal(t, err); got != "A summary has 1 to 255 characters." {
		t.Errorf("the refusal %q", got)
	}
	var f interface{ OnField() string }
	if !errors.As(err, &f) || f.OnField() != FieldSummary {
		t.Errorf("the refusal's field: %v", err)
	}
	s := e.state(id)
	if s.Version != v || s.Priority != Medium || len(s.Labels) != 0 || e.descState(id).Version != 1 {
		t.Errorf("a refused update stored: %+v, description at %d", s, e.descState(id).Version)
	}
	if got := e.Touched(); len(got) != 0 {
		t.Errorf("a refused update touched %v", got)
	}
	// A refused description refuses the fields too.
	err = e.do(UpdateIssue{By: e.by(sunny), Issue: id, Seen: AnyVersion, Edits: []FieldEdit{{Field: FieldPriority, Text: string(Critical)}},
		Description: &DescriptionEdit{Doc: PlainDoc(strings.Repeat("x", MaxIssueText+1)), Seen: AnyVersion}})
	if got := refusal(t, err); !strings.Contains(got, "20,000") || e.state(id).Priority != Medium {
		t.Errorf("a long description: %q, priority %s", got, e.state(id).Priority)
	}
	// A Viewer of a closed project is denied, and an unknown issue is not found.
	closed := e.project("SEC", false)
	sec := e.issue(member, CreateIssue{Project: closed})
	if err := e.do(UpdateIssue{By: e.by(viewer), Issue: sec, Seen: AnyVersion, Edits: []FieldEdit{{Field: FieldPriority, Text: string(High)}}}); !isDenied(err) {
		t.Errorf("a viewer: %v", err)
	}
	if err := e.do(UpdateIssue{By: e.by(sunny), Issue: sec, Seen: AnyVersion}); !errors.Is(err, access.ErrNotFound) {
		t.Errorf("a closed project's issue to a guest: %v", err)
	}
	e.must(DeleteIssue{By: e.by(admin), Issue: id})
	if got := refusal(t, e.do(UpdateIssue{By: e.by(sunny), Issue: id, Seen: AnyVersion, Edits: []FieldEdit{{Field: FieldPriority, Text: string(High)}}})); got != "This issue was deleted." {
		t.Errorf("a deleted issue: %q", got)
	}
}

// FR-151.7, MP-08: fields someone else changed after Seen refuse the whole
// update with a conflict naming each; others change from an old version.
func TestUpdateIssueConflicts(t *testing.T) {
	e := newEnv(t)
	p := e.project("WEB", true)
	id := e.issue(rainy, CreateIssue{Project: p, Summary: "Fix the login"})
	seen := e.state(id).Version
	e.must(SetPriority{By: e.by(rainy), Issue: id, Seen: seen, Priority: High})
	e.must(SetSummary{By: e.by(rainy), Issue: id, Seen: seen, Summary: "Fix the login on Safari"})
	now := e.state(id).Version
	err := e.do(UpdateIssue{By: e.by(sunny), Issue: id, Seen: seen, Edits: []FieldEdit{
		{Field: FieldDue, Text: "2026-12-01"},
		{Field: FieldPriority, Text: string(Critical)},
		{Field: FieldSummary, Text: "Mine"},
	}})
	var c *Conflict
	if !errors.As(err, &c) {
		t.Fatalf("want a conflict, got %v", err)
	}
	if c.Field != FieldSummary || !slices.Equal(c.Fields, []string{FieldSummary, FieldPriority}) || c.Version != now || c.By != rainy.ID ||
		c.Msg != rainy.Name+` changed the summary to "Fix the login on Safari" 1 second ago. Your "Mine" was not saved.` {
		t.Errorf("the conflict: %+v %q", c, c.Msg)
	}
	if s := e.state(id); s.Version != now || s.Due != "" {
		t.Errorf("a conflicting update stored: %+v", s)
	}
	// MP-08.2: a field nobody changed applies from the old version, and
	// one's own changes never conflict.
	e.must(UpdateIssue{By: e.by(sunny), Issue: id, Seen: seen, Edits: []FieldEdit{{Field: FieldDue, Text: "2026-12-01"}}})
	e.must(UpdateIssue{By: e.by(rainy), Issue: id, Seen: seen, Edits: []FieldEdit{{Field: FieldPriority, Text: string(Low)}}})
	// The version the conflict named, or none, applies.
	e.must(UpdateIssue{By: e.by(sunny), Issue: id, Seen: e.state(id).Version, Edits: []FieldEdit{{Field: FieldSummary, Text: "Mine"}}})
	e.must(UpdateIssue{By: e.by(sunny), Issue: id, Seen: AnyVersion, Edits: []FieldEdit{{Field: FieldPriority, Text: string(Critical)}}})
	if s := e.state(id); s.Summary != "Mine" || s.Priority != Critical || s.Due != "2026-12-01" {
		t.Errorf("after the retries: %+v", s)
	}
}

// FR-151.7, FR-15: a description written with the document's version it
// read lands as one commit that open editors receive, and is a version
// of the issue at once; an editor's commit since refuses it, and the
// fields with it.
func TestUpdateIssueDescription(t *testing.T) {
	e := newEnv(t)
	p := e.project("WEB", true)
	id := e.issue(rainy, CreateIssue{Project: p, Description: PlainDoc("Hello")})
	e.must(OpenDescription{By: e.by(rainy), Session: "sid-" + rainy.ID, Tab: "tab-" + rainy.ID, Issue: id, Base: 1, Client: collab.Client("tab-" + rainy.ID)})
	head := e.descState(id).Version
	e.Touched()
	by := e.by(sunny)
	e.must(UpdateIssue{By: by, Issue: id, Seen: AnyVersion, Description: &DescriptionEdit{Doc: PlainDoc("Hello from the API"), Seen: head},
		Edits: []FieldEdit{{Field: FieldPriority, Text: string(High)}}})
	if got := e.descHead(id); got != "Hello from the API" {
		t.Fatalf("head %q", got)
	}
	s := e.state(id)
	if DocText(s.Description) != "Hello from the API" || s.DescUpto != head+1 || s.Priority != High {
		t.Errorf("the issue: %s upto %d", s.Description, s.DescUpto)
	}
	var batches []collab.Batch
	e.View(t, func(tx *sql.Tx) (err error) {
		batches, _, err = DescriptionBatches(context.Background(), tx, id, e.descState(id).Epoch, head, head+1)
		return err
	})
	if len(batches) != 1 || batches[0].Ref != "set-"+by.Op {
		t.Errorf("the editor's batches: %+v", batches)
	}
	got := e.Touched()
	for _, want := range []string{DescTopic(id), IssueTopic(id), IssuesTopic, BoardTopic(p)} {
		if !slices.Contains(got, want) {
			t.Errorf("FR-151.10: touched %v, not %s", got, want)
		}
	}
	if h := e.history(id); !slices.Contains(h, FieldDescription+" by "+sunny.ID) {
		t.Errorf("the history %q", h)
	}
	// The editor commits; a write that read the version before refuses.
	stale := e.descState(id).Version
	if a := e.commitDesc(rainy, id, stale, "r1", steps(insert(1, ">"))); a != collab.Applied {
		t.Fatalf("the editor's commit: %c", a)
	}
	v := e.state(id).Version
	err := e.do(UpdateIssue{By: e.by(sunny), Issue: id, Seen: AnyVersion, Description: &DescriptionEdit{Doc: PlainDoc("Overwrite"), Seen: stale},
		Edits: []FieldEdit{{Field: FieldPriority, Text: string(Low)}}})
	var c *Conflict
	if !errors.As(err, &c) || c.Field != FieldDescription || !slices.Equal(c.Fields, []string{FieldDescription}) || c.By != rainy.ID ||
		c.Msg != rainy.Name+" changed the description 1 second ago. Your changes were not saved." {
		t.Fatalf("the conflict: %v %+v", err, c)
	}
	if e.descHead(id) != ">Hello from the API" || e.state(id).Version != v || e.state(id).Priority != High {
		t.Errorf("a conflicting description was stored: %q", e.descHead(id))
	}
	// With the version now, or none, it applies; an image not in the
	// library is refused by the editor's rules.
	e.must(UpdateIssue{By: e.by(sunny), Issue: id, Seen: AnyVersion, Description: &DescriptionEdit{Doc: PlainDoc("Mine"), Seen: e.descState(id).Version}})
	e.must(UpdateIssue{By: e.by(sunny), Issue: id, Seen: AnyVersion, Description: &DescriptionEdit{Seen: AnyVersion}})
	if got := e.descHead(id); got != "" {
		t.Errorf("a cleared description: %q", got)
	}
	img := json.RawMessage(`{"type":"doc","content":[{"type":"image","attrs":{"imageId":"nope","src":"/img/lib/nope","alt":"x"}}]}`)
	if err := e.do(UpdateIssue{By: e.by(sunny), Issue: id, Seen: AnyVersion, Description: &DescriptionEdit{Doc: img, Seen: AnyVersion}}); err == nil {
		t.Error("an unknown image was stored")
	} else {
		refusal(t, err)
	}
}

// FR-151.5: a transition through SetStatus with the version read, or
// AnyVersion, as the API sends it.
func TestTransitionVersions(t *testing.T) {
	e := newEnv(t)
	p := e.project("WEB", true)
	id := e.issue(rainy, CreateIssue{Project: p})
	seen := e.state(id).Version
	e.must(SetStatus{By: e.by(rainy), Issue: id, Seen: seen, Status: StatusInProgress})
	var c *Conflict
	if err := e.do(SetStatus{By: e.by(sunny), Issue: id, Seen: seen, Status: StatusDone}); !errors.As(err, &c) || c.Field != FieldStatus {
		t.Errorf("a stale transition: %v", err)
	}
	e.must(SetStatus{By: e.by(sunny), Issue: id, Seen: AnyVersion, Status: StatusDone})
	e.must(Move{By: e.by(sunny), Issue: id, Seen: AnyVersion, Status: StatusInReview})
	if s := e.state(id); s.Status != StatusInReview || s.Category != InProgress {
		t.Errorf("after the transitions: %s %s", s.Status, s.Category)
	}
}

// FR-151.10: an update touches the topics the single-field commands
// touch, so open pages render it in the next tick.
func TestUpdateIssueTopics(t *testing.T) {
	e := newEnv(t)
	p := e.project("WEB", true)
	epic := e.issue(sunny, CreateIssue{Project: p, Type: Epic})
	id := e.issue(sunny, CreateIssue{Project: p, Parent: epic})
	e.Touched()
	e.must(SetPriority{By: e.by(sunny), Issue: id, Seen: AnyVersion, Priority: High})
	e.must(SetDue{By: e.by(sunny), Issue: id, Seen: AnyVersion, Due: "2026-12-01"})
	single := e.Touched()
	e.must(UpdateIssue{By: e.by(sunny), Issue: id, Seen: AnyVersion, Edits: []FieldEdit{
		{Field: FieldPriority, Text: string(Low)}, {Field: FieldDue, Text: "2026-12-02"},
	}})
	if got := e.Touched(); !slices.Equal(got, single) {
		t.Errorf("the update touched %v, the single commands %v", got, single)
	}
}
