package views

import (
	"context"
	"github.com/zweiundeins/tickit/internal/wiki"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"

	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/ui"
)

// Issue is everything the issue's live view renders (issue:<id>), read in
// one transaction: the same bytes go to everyone who has it open, so it
// holds nothing about its viewer. Names and faces come from People, never
// ids (FR-13.1).
type Issue struct {
	tracker.Detail
	People     map[string]people.Person
	Workflow   tracker.Workflow
	Statuses   []tracker.WorkflowStatus
	Sprints    []tracker.Sprint
	Components []tracker.Component // the project's
	Assignable []people.Person
	Labels     []string           // the project's, for the autocomplete
	Epics      []tracker.IssueRef // the epic picker's
	Others     []tracker.Issue    // issues of the project, for linking by key or summary
	Comments   []Comment          // the newest ShownComments, oldest first
	// CommentCount is how many comments the issue has, ShownComments how
	// many the view asks for (tracker.NewestComments).
	CommentCount, ShownComments int
	DescHTML                    string // the description as it is now, rendered (docnodes.RenderHTML)
	// Pages are the pages whose head document shows the issue as a chip
	// (FR-101), live: the wiki touches the issue's topic.
	Pages []wiki.PageRef
	// LinkedPages are the pages linked to the issue by hand (FR-102).
	LinkedPages []wiki.PageRef
	History     []tracker.Entry
	Activity    []tracker.ActivityItem
	// Mentioned are the people the comments mention, whose names their
	// markup shows in place of ids (NamedMentions).
	Mentioned []people.Person
	Now       time.Time
}

// mentionID is a mention in markup: "@" and a person's id.
var mentionID = regexp.MustCompile(`@(s-[a-z]+|g-[a-z2-7]{20}|a-[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})`)

// NamedMentions is markup with "@Ada Lovelace" for "@s-ada", for editing
// it: the page turns the names of the people it knows back into ids when
// it sends the text (FR-67.2). It returns the ids it named.
func NamedMentions(text string, who map[string]people.Person) (string, []string) {
	var ids []string
	out := mentionID.ReplaceAllStringFunc(text, func(m string) string {
		p, ok := who[m[1:]]
		if !ok || p.Kind == people.Deleted || p.Name == "" {
			return m
		}
		if !slices.Contains(ids, p.ID) {
			ids = append(ids, p.ID)
		}
		return "@" + p.Name
	})
	return out, ids
}

// Comment is a comment with its body rendered and as markup.
type Comment struct {
	tracker.Comment
	HTML, Markup string
	// FeedHTML is HTML with heading ids of its own for the activity feed,
	// when the comment has headings; "" uses HTML.
	FeedHTML string
}

// IssueAsOf is an issue as it stood at a version (FR-70): the view
// issue:<id>:at:<v>, which every tab at that version shares.
type IssueAsOf struct {
	ID, Key  string
	State    tracker.IssueState
	Version  int64
	Latest   int64
	Workflow tracker.Workflow
	Sprints  []tracker.Sprint
	People   map[string]people.Person
	Keys     map[string]string // issue ids to keys, for the parent and links
	DescHTML string
	Changes  []tracker.Entry // what changed at that version
	Now      time.Time
}

// Typing is who types where on an issue (MP-07): the view issue-typing:<id>.
type Typing struct {
	Typists []tracker.Typist
	People  map[string]people.Person
}

// Zone is the time zone of absolute times (NFR-51): the demo's, Zurich.
var Zone = func() *time.Location {
	if l, err := time.LoadLocation("Europe/Zurich"); err == nil {
		return l
	}
	return time.UTC
}()

func (m Issue) person(id string) people.Person { return lookup(m.People, id) }

// olderCommentsHref is the issue's page with tracker.CommentStep older
// comments more (NFR-39).
func olderCommentsHref(m Issue) string {
	return "/" + m.Key + "?comments=" + strconv.Itoa(m.ShownComments+tracker.CommentStep) + "#issue-comments"
}

func lookup(found map[string]people.Person, id string) people.Person {
	if p, ok := found[id]; ok {
		return p
	}
	return people.Person{ID: id, Kind: people.Deleted, Name: people.DeletedName}
}

func uiType(t tracker.IssueType) ui.IssueType { return ui.IssueType(t) }
func uiPrio(p tracker.Priority) ui.Priority   { return ui.Priority(p) }
func uiCat(c tracker.Category) ui.StatusCategory {
	switch c {
	case tracker.InProgress:
		return ui.InProgress
	case tracker.Done:
		return ui.Done
	}
	return ui.ToDo
}

// statusCat is the lozenge of a status: the warning one for a status that
// needs attention, the neutral one with a cross for a dropped Done status
// (FR-157.10), else its category's.
func statusCat(c tracker.Category, attention, dropped bool) ui.StatusCategory {
	switch {
	case attention:
		return ui.Attention
	case dropped && c == tracker.Done:
		return ui.Dropped
	}
	return uiCat(c)
}

// wfCat is statusCat for a status of a workflow, by its id.
func wfCat(w tracker.Workflow, id string, c tracker.Category) ui.StatusCategory {
	st, _ := w.Status(id)
	return statusCat(c, st.Attention, st.Dropped)
}

func issueHref(key string) string { return "/" + key }

// linkName names a linked issue in its Remove button.
func linkName(r tracker.IssueRef) string {
	if r.Key == "" {
		return tracker.RestrictedIssue
	}
	return r.Key
}

func chip(r tracker.IssueRef) ui.IssueChipProps {
	p := ui.IssueChipProps{Key: r.Key, Summary: r.Summary, Type: uiType(r.Type), Status: r.StatusName, Category: statusCat(r.Category, r.Attention, r.Dropped), Done: r.Category == tracker.Done, Href: issueHref(r.Key)}
	switch {
	case r.Restricted && r.Key == "": // a link's issue: no key as written to show (NFR-01.2)
		p = ui.IssueChipProps{State: ui.ChipRestricted}
	case r.Restricted:
		p = ui.IssueChipProps{Key: r.Key, Href: issueHref(r.Key), State: ui.ChipRestricted}
	case r.Deleted:
		p.State = ui.ChipDeleted
	}
	return p
}

// at is t in the zone absolute times show.
func at(t time.Time) time.Time { return t.In(Zone) }

func itoa(n int) string  { return strconv.Itoa(n) }
func i64(n int64) string { return strconv.FormatInt(n, 10) }
func intp(p *int) string {
	if p == nil {
		return ""
	}
	return strconv.Itoa(*p)
}
func minutes(p *int) string {
	if p == nil {
		return ""
	}
	return tracker.Minutes(*p)
}

// dueTime is a due date as a time, zero for none.
func dueTime(d string) time.Time {
	t, err := time.ParseInLocation(time.DateOnly, d, Zone)
	if err != nil {
		return time.Time{}
	}
	return t
}

// transitions are the statuses the workflow lets the issue go to, in
// workflow order, its own first (FR-16.1).
func (m Issue) transitions() []tracker.WorkflowStatus {
	var out []tracker.WorkflowStatus
	for _, c := range m.Statuses {
		if c.ID == m.Status || m.Workflow.Allows(m.Status, c.ID) {
			out = append(out, c)
		}
	}
	return out
}

func (m Issue) sprintName(id string) string {
	for _, s := range m.Sprints {
		if s.ID == id {
			return s.Name
		}
	}
	return ""
}

// openSprints are the sprints an issue may go to: not closed.
func (m Issue) openSprints() []tracker.Sprint {
	var out []tracker.Sprint
	for _, s := range m.Sprints {
		if s.State != tracker.SprintClosed {
			out = append(out, s)
		}
	}
	return out
}

func (m Issue) watching() []people.Person {
	out := make([]people.Person, 0, len(m.Watchers))
	for _, id := range m.Watchers {
		out = append(out, m.person(id))
	}
	return out
}

func (m Issue) hasComponent(name string) bool {
	for _, c := range m.Detail.Components {
		if c == name {
			return true
		}
	}
	return false
}

// commentHTML is the body of a comment of the Activity tab.
func (m Issue) comment(id string) (Comment, bool) {
	for _, c := range m.Comments {
		if c.ID == id {
			return c, true
		}
	}
	return Comment{}, false
}

func (m Issue) canHaveParent() bool { return m.Type != tracker.Epic && m.Type != tracker.Subtask }
func (m Issue) canHaveSubtasks() bool {
	return m.Type != tracker.Epic && m.Type != tracker.Subtask
}

// counted is "1 comment", "3 comments".
func counted(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// entryText says what a history entry changed, after the person's name:
// "changed the priority from Medium to High".
func entryText(e tracker.Entry) string {
	label := tracker.FieldLabel(e.Field)
	switch e.Field {
	case tracker.EntryCreated:
		return "created the issue"
	case tracker.EntryDeleted:
		return "deleted the issue"
	case tracker.FieldDescription:
		if e.New != "" {
			return "changed the description with " + e.New
		}
		return "changed the description"
	case tracker.FieldRank:
		return "changed the rank"
	case tracker.FieldLabels, tracker.FieldComponents, tracker.FieldWatchers, tracker.FieldLinks, tracker.FieldPages:
		switch {
		case e.New != "" && e.Old != "":
			return "changed the " + label + ": added " + e.New + ", removed " + e.Old
		case e.New != "":
			return "added " + e.New + " to the " + label
		case e.Old != "":
			return "removed " + e.Old + " from the " + label
		}
		return "changed the " + label
	}
	switch {
	case e.Old == "" && e.New == "":
		return "changed the " + label
	case e.Old == "":
		return "set the " + label + " to " + e.New
	case e.New == "":
		return "cleared the " + label + " (was " + e.Old + ")"
	}
	return "changed the " + label + " from " + e.Old + " to " + e.New
}

// Deletes is where a viewer may delete issues (FR-28.1): in every
// project, or in those listed. The document decides it, so that the
// issue's shared regions stay the same for everyone.
type Deletes struct {
	All      bool
	Projects []string
}

// MoveProject is a project an issue may move to (FR-29), with its
// workflow for the status the move asks for.
type MoveProject struct {
	Key, Name string
	Statuses  []tracker.WorkflowStatus
}

func moveProjectOptions(to []MoveProject) []ui.Option {
	out := []ui.Option{{Value: "", Label: "Choose a project", Selected: true, Disabled: true}}
	for _, p := range to {
		out = append(out, ui.Option{Value: p.Key, Label: p.Key + " · " + p.Name})
	}
	return out
}

func moveStatusOptions(p MoveProject) []ui.Option {
	out := []ui.Option{{Value: "", Label: "Pick a status", Selected: true}}
	for _, s := range p.Statuses {
		out = append(out, ui.Option{Value: s.ID, Label: s.Name})
	}
	return out
}

// descVersionURL compares the description an issue's version made with
// the one before (FR-68).
func descVersionURL(issue string, version int64) string {
	return "/issues/" + issue + "/description?v=" + strconv.FormatInt(version, 10)
}

// viewerStyle shows the viewer's own parts of the shared regions: the
// edit and delete buttons of their comments, the watch button's state,
// and hides their own typing indicator and the actions they may not use
// ("Delete issue" outside the projects of del). The views know nothing of who
// looks at them; the document does (MP-02.1).
func viewerStyle(me string, del Deletes) templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		if !people.ValidID(me) {
			return nil
		}
		var b strings.Builder
		b.WriteString(`<style>`)
		if !del.All {
			var not []string
			for _, id := range del.Projects {
				if tracker.ValidID(id) {
					not = append(not, `[data-pid="`+id+`"]`)
				}
			}
			sel := `.tk-issue__main`
			if len(not) > 0 {
				sel += `:not(` + strings.Join(not, ",") + `)`
			}
			b.WriteString(`.tk-issue ` + sel + ` [data-del]{display:none}`)
		}
		b.WriteString(`.tk-issue .tk-comment[data-author="` + me + `"] .tk-comment__own{display:inline-flex}`)
		b.WriteString(`.tk-issue .tk-typing [data-who="` + me + `"]{display:none}`)
		b.WriteString(`.tk-issue:has([data-watcher="` + me + `"]) .tk-watch__off{display:none}`)
		b.WriteString(`.tk-issue:has([data-watcher="` + me + `"]) .tk-watch__on{display:inline}`)
		b.WriteString(`.tk-issue [data-assignee="` + me + `"] + .tk-issue__me{display:none}`)
		b.WriteString(`</style>`)
		_, err := io.WriteString(w, b.String())
		return err
	})
}

// IssueLink is the attribute a row or a card puts on its link to an issue
// so that the issue opens in the side panel (IssuePanel) beside the list:
// <a href="/WEB-12" data-issue-panel="<issue id>">. A click with a
// modifier key, or without the panel on the page, follows the link.
const IssueLink = "data-issue-panel"

// IssueLinkAttrs are the attributes of such a link, for templ.
func IssueLinkAttrs(id string) templ.Attributes { return templ.Attributes{IssueLink: id} }

// showIf shows an element while expr holds. In a region the stream
// morphs, the morph keeps the hidden state the expression set
// (data-preserve-attr), and the element starts hidden, so nothing flashes
// before Datastar runs.
func showIf(expr string) templ.Attributes {
	return templ.Attributes{"hidden": true, "data-attr:hidden": "!(" + expr + ")", "data-preserve-attr": "hidden"}
}

// merge joins attribute sets; data-preserve-attr lists join too.
func merge(sets ...templ.Attributes) templ.Attributes {
	out := templ.Attributes{}
	for _, s := range sets {
		for k, v := range s {
			if k == "data-preserve-attr" {
				if old, ok := out[k].(string); ok {
					v = old + " " + v.(string)
				}
			}
			out[k] = v
		}
	}
	return out
}

// pending marks a control of field f busy and read-only while its op is
// pending (MP-09.1).
func pending(f string) templ.Attributes {
	return templ.Attributes{
		"data-attr:aria-busy": fieldExpr(noteBusy, f),
		"data-preserve-attr":  "aria-busy",
	}
}

// choice is a control that sends field f with a value and a ref.
func choice(f, value, ref string) templ.Attributes {
	a := templ.Attributes{"data-act": "choose", "data-field": f, "data-value": value}
	if ref != "" {
		a["data-to"] = ref
	}
	return a
}

// picker is the attributes of a Starbase picker for field f: disabled
// while read-only, busy while f is pending. The frame's sb-change and
// focusin handlers send its value (issuePick).
func picker(f string) templ.Attributes {
	return merge(locked, pending(f), templ.Attributes{"data-act": "pick", "data-field": f})
}

// menu is the attributes of a menu's button for field f: disabled while
// read-only, busy while f is pending, and the version it showed kept.
func menu(f string) templ.Attributes {
	return merge(locked, pending(f), templ.Attributes{"data-on:click": menuOpened})
}

// choiceMenu is the attributes of a ui.ChoiceMenu for field f: a picker
// whose sb-open keeps the version it showed, as a menu's button does.
func choiceMenu(f string) templ.Attributes {
	return merge(picker(f), templ.Attributes{"data-on:sb-open": menuOpened})
}

// priorityChoices and typeChoices are the rows of the issue's priority
// and type menus.
func priorityChoices() []ui.Choice {
	out := make([]ui.Choice, 0, len(tracker.Priorities))
	for _, p := range tracker.Priorities {
		out = append(out, ui.PriorityChoice(uiPrio(p)))
	}
	return out
}

// statusChoices are the rows of the issue's status menu: under "Move to",
// the current status and those the workflow lets follow it.
func statusChoices(m Issue) []ui.Choice {
	out := []ui.Choice{ui.ChoiceHeading("Move to")}
	for _, c := range m.transitions() {
		out = append(out, ui.StatusChoice(c.ID, c.Name, statusCat(c.Category, c.Attention, c.Dropped)))
	}
	return out
}

func typeChoices() []ui.Choice {
	out := make([]ui.Choice, 0, len(tracker.Types))
	for _, t := range tracker.Types {
		out = append(out, ui.TypeChoice(uiType(t)))
	}
	return out
}

// locked disables a control of a read-only page or an old version.
var locked = templ.Attributes{"data-attr:disabled": disabledWhile, "data-preserve-attr": "disabled"}

func joinComma(list []string) string { return strings.Join(list, ", ") }

// The hints under the text fields, in words rather than markup.
const (
	markupHint  = "Markdown works, and an issue's key in double brackets links it."
	commentHint = "@ mentions someone. Ctrl Enter sends."
)

// hiddenText says who hid an issue, when and why, to the moderators who
// still see it.
func hiddenText(m Issue) string {
	s := m.person(m.DeletedBy).Name + " hid it " + ui.Ago(m.Deleted, m.Now)
	if m.HiddenReason != "" {
		s += ": " + m.HiddenReason
	}
	return s + ". Only moderators see it; the moderation page restores it."
}

// The names of the side column's menus say the field and its value, so
// that what a menu button shows is part of its name (WCAG 2.5.3).
func orNone(s string) string {
	if s == "" {
		return "None"
	}
	return s
}

// assigneeOptions are the people the assignee picker offers: those who
// may be assigned, and the assignee now if they no longer may.
func assigneeOptions(m Issue) []ui.Option {
	out := make([]ui.Option, 0, len(m.Assignable)+1)
	has := m.Assignee == ""
	for _, p := range m.Assignable {
		out = append(out, ui.Option{Value: p.ID, Label: p.Name})
		has = has || p.ID == m.Assignee
	}
	if !has {
		out = append(out, ui.Option{Value: m.Assignee, Label: m.person(m.Assignee).Name})
	}
	return out
}

// epicOptions are the project's epics: the summary, and the key under it,
// which the search finds too.
func epicOptions(m Issue) []ui.Option {
	out := make([]ui.Option, 0, len(m.Epics)+1)
	has := m.Parent == nil
	for _, e := range m.Epics {
		out = append(out, ui.Option{Value: e.ID, Label: e.Summary, Description: e.Key})
		has = has || e.ID == m.Parent.ID
	}
	if !has {
		out = append(out, ui.Option{Value: m.Parent.ID, Label: m.Parent.Summary, Description: m.Parent.Key})
	}
	return out
}

// parentTitle is the epic's full name as a tooltip on its picker, whose
// field cuts a long one.
func parentTitle(m Issue) templ.Attributes {
	if m.Parent == nil {
		return nil
	}
	return templ.Attributes{"title": m.Parent.Key + " " + m.Parent.Summary}
}

func parentValue(m Issue) string {
	if m.Parent == nil {
		return ""
	}
	return m.Parent.ID
}

func sprintLabel(m Issue) string {
	if m.Sprint == "" {
		return "Backlog"
	}
	return m.sprintName(m.Sprint)
}
