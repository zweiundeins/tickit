package tracker

import (
	"fmt"
	"slices"
	"strings"
)

// IssueType is one of the five types of section 4.2 (FR-19).
type IssueType string

const (
	Epic    IssueType = "epic"
	Story   IssueType = "story"
	Task    IssueType = "task"
	Bug     IssueType = "bug"
	Subtask IssueType = "subtask"
)

// Types are the issue types in the order menus list them.
var Types = []IssueType{Epic, Story, Task, Bug, Subtask}

// Valid reports whether t is one of the types.
func (t IssueType) Valid() bool { return slices.Contains(Types, t) }

// Name is the type as pages show it: "Story".
func (t IssueType) Name() string {
	switch t {
	case Epic:
		return "Epic"
	case Story:
		return "Story"
	case Task:
		return "Task"
	case Bug:
		return "Bug"
	case Subtask:
		return "Subtask"
	}
	return string(t)
}

// Priority is one of the four priorities, in order of severity (FR-18).
type Priority string

const (
	Low      Priority = "low"
	Medium   Priority = "medium"
	High     Priority = "high"
	Critical Priority = "critical"
)

// Priorities are the priorities from the least to the most severe.
var Priorities = []Priority{Low, Medium, High, Critical}

// Valid reports whether p is one of the priorities.
func (p Priority) Valid() bool { return slices.Contains(Priorities, p) }

// Order is the priority's severity, 1 for Low to 4 for Critical: lists
// sort by it (FR-53.2).
func (p Priority) Order() int { return slices.Index(Priorities, p) + 1 }

// Name is the priority as pages show it: "High".
func (p Priority) Name() string {
	switch p {
	case Low:
		return "Low"
	case Medium:
		return "Medium"
	case High:
		return "High"
	case Critical:
		return "Critical"
	}
	return string(p)
}

// Category is a status's category (section 4.2).
type Category string

const (
	ToDo       Category = "todo"
	InProgress Category = "inprogress"
	Done       Category = "done"
)

// Categories in workflow order.
var Categories = []Category{ToDo, InProgress, Done}

// Valid reports whether c is one of the categories.
func (c Category) Valid() bool { return slices.Contains(Categories, c) }

// Name is the category as pages show it: "In Progress".
func (c Category) Name() string {
	switch c {
	case ToDo:
		return "To Do"
	case InProgress:
		return "In Progress"
	case Done:
		return "Done"
	}
	return string(c)
}

// Status is a status of a workflow: a stable id, which issues and URLs
// hold, a name, which pages show and an Admin may change later (FR-36),
// and its category. Attention marks a status that needs someone's
// attention, such as Blocked: it shows with the warning lozenge. Dropped
// marks a Done status whose issues were closed without being done, such
// as Won't Do: its lozenge is the neutral one, and its points count in no
// sprint's progress.
type Status struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Category  Category `json:"category"`
	Attention bool     `json:"attention,omitempty"`
	Dropped   bool     `json:"dropped,omitempty"`
}

// IsDropped reports whether the status closes an issue without doing it:
// Dropped counts in the Done category only.
func (s Status) IsDropped() bool { return s.Dropped && s.Category == Done }

// Workflow is a project's ordered statuses and the rules of which may
// follow which (FR-35 to FR-37): Follows maps a status to those an issue
// may come from, and a status without an entry may follow any.
type Workflow struct {
	Statuses []Status            `json:"statuses"`
	Start    string              `json:"start"`
	Follows  map[string][]string `json:"follows,omitempty"`
}

// The statuses of the default workflow (section 4.2), by id.
const (
	StatusBacklog    = "backlog"
	StatusSelected   = "selected"
	StatusToDo       = "todo"
	StatusInProgress = "inprogress"
	StatusInReview   = "inreview"
	StatusBlocked    = "blocked"
	StatusDone       = "done"
	// StatusWontDo is the id AddStatus gives "Won't Do", so a project
	// that adds it later has the same id.
	StatusWontDo = "wont-do"
)

// DefaultWorkflow is the workflow every project starts with (FR-35.1):
// eight statuses in three categories, every transition allowed, new
// issues in To Do. Won't Do is a dropped Done status.
func DefaultWorkflow() Workflow {
	return Workflow{
		Statuses: []Status{
			{ID: StatusBacklog, Name: "Backlog", Category: ToDo},
			{ID: StatusSelected, Name: "Selected for Development", Category: ToDo},
			{ID: StatusToDo, Name: "To Do", Category: ToDo},
			{ID: StatusInProgress, Name: "In Progress", Category: InProgress},
			{ID: StatusInReview, Name: "In Review", Category: InProgress},
			{ID: StatusBlocked, Name: "Blocked", Category: InProgress},
			{ID: StatusDone, Name: "Done", Category: Done},
			{ID: StatusWontDo, Name: "Won't Do", Category: Done, Dropped: true},
		},
		Start: StatusToDo,
	}
}

// Status returns the status with the id, if the workflow has it.
func (w Workflow) Status(id string) (Status, bool) {
	for _, s := range w.Statuses {
		if s.ID == id {
			return s, true
		}
	}
	return Status{}, false
}

// Order is the status's position in the workflow, from 1; 0 when the
// workflow lacks it.
func (w Workflow) Order(id string) int {
	return slices.IndexFunc(w.Statuses, func(s Status) bool { return s.ID == id }) + 1
}

// Name is the status's name, or its id when the workflow lacks it.
func (w Workflow) Name(id string) string {
	if s, ok := w.Status(id); ok {
		return s.Name
	}
	return id
}

// Allows reports whether the workflow lets an issue go from one status
// to another (FR-37).
func (w Workflow) Allows(from, to string) bool {
	rule, ok := w.Follows[to]
	return !ok || from == to || slices.Contains(rule, from)
}

// BoardColumn is a column of a project's board (FR-43): its statuses in
// workflow order, and its work-in-progress limit, 0 for none.
type BoardColumn struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Statuses []string `json:"statuses,omitempty"`
	WIP      int      `json:"wip,omitempty"`
}

// DefaultBoard is the board a project starts with (FR-40.1): a column
// per status of its workflow but Backlog, keyed and named as its status.
// A dropped status goes in the column of the first Done status that is
// not, when there is one before it (FR-157.10): Won't Do is in Done's.
// Past MaxColumns a status joins a column (foldColumn).
func DefaultBoard(w Workflow) []BoardColumn {
	var out []BoardColumn
	for _, s := range w.Statuses {
		if s.ID == StatusBacklog {
			continue
		}
		if s.IsDropped() {
			i := slices.IndexFunc(out, func(c BoardColumn) bool {
				st, _ := w.Status(c.Statuses[0])
				return st.Category == Done && !st.Dropped
			})
			if i >= 0 {
				out[i].Statuses = append(out[i].Statuses, s.ID)
				continue
			}
		}
		if len(out) < MaxColumns {
			out = append(out, BoardColumn{ID: s.ID, Name: s.Name, Statuses: []string{s.ID}})
			continue
		}
		i := foldColumn(out, w, s.Category)
		out[i].Statuses = append(out[i].Statuses, s.ID)
	}
	return out
}

// foldColumn is the column a status joins on a full board: the last of
// its category, else the last one, so that every status has a column.
func foldColumn(board []BoardColumn, w Workflow, cat Category) int {
	for i := len(board) - 1; i >= 0; i-- {
		if len(board[i].Statuses) == 0 {
			continue
		}
		if st, ok := w.Status(board[i].Statuses[0]); ok && st.Category == cat {
			return i
		}
	}
	return len(board) - 1
}

// Limits of section 4.2 and DM-05.
const (
	MinKey           = 2
	MaxKey           = 6
	MaxProjectName   = 100
	MaxDescription   = 2000 // a project's description, in characters
	MaxSummary       = 255
	MaxIssueText     = 20000 // characters of text in an issue's description
	MaxCommentText   = 10000
	MaxDocBytes      = 256 << 10 // a description or comment as stored JSON
	MaxLabel         = 50
	MaxLabels        = 20 // per issue
	MaxComponents    = 20 // per issue
	MaxComponent     = 50 // a component's name
	MaxMentions      = 10 // per comment (DM-05)
	MaxPoints        = 100
	MaxEstimate      = 60000 // minutes: 1,000 hours
	MaxSprintName    = 60
	MaxSprintGoal    = 500
	MaxOpenSprints   = 50   // future and active per project, as the backlog shows them
	MaxSprints       = 1000 // per project, closed ones included
	MaxFilterName    = 60
	MaxFilterValues  = 100     // values of one field of a filter; the rest go unread
	MaxFilterQuery   = 4 << 10 // a saved filter's or a list's query, encoded
	MaxSavedFilters  = 50      // per owner
	MaxWIP           = 999
	MaxStatuses      = 20  // per workflow
	MaxStatusName    = 40  // a status's or a column's name
	MaxColumns       = 12  // per board
	MaxRepo          = 200 // a project's repository, a path or URL (FR-157.2)
	MaxRef           = 100 // an issue's external reference (FR-157.3)
	MaxSession       = 64  // an issue's or a project's default session (FR-157.7)
	PageSize         = 25  // issues per page of a list (FR-54.1)
	AssignableRecent = 24  // hours a guest stays assignable after acting in a project (FR-17.1)
)

// NormalizeKey turns a project key to upper case and checks it: 2 to 6
// letters A to Z (FR-02.1).
func NormalizeKey(key string) (string, bool) {
	k := strings.ToUpper(strings.TrimSpace(key))
	if len(k) < MinKey || len(k) > MaxKey {
		return k, false
	}
	for _, r := range k {
		if r < 'A' || r > 'Z' {
			return k, false
		}
	}
	return k, true
}

// SessionRefusal is the refusal of a malformed session (FR-157.7).
const SessionRefusal = "A session has 1 to 64 letters, digits and the characters . _ : -, and is not none."

// NoSession is the filter value of the issues without a session.
const NoSession = "none"

// NormalizeSession checks a session (FR-157.7): 1 to 64 ASCII letters,
// digits and "._:-", trimmed, not NoSession.
func NormalizeSession(session string) (string, bool) {
	v := strings.TrimSpace(session)
	if v == "" || len(v) > MaxSession || v == NoSession {
		return v, false
	}
	for _, c := range v {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("._:-", c)) {
			return v, false
		}
	}
	return v, true
}

// RefRefusal is the refusal of a malformed ref.
const RefRefusal = "A ref has 1 to 100 letters, digits and the characters : . _ / -, and no empty, . or .. part between slashes."

// NormalizeRef checks an issue's external reference (FR-157.3): 1 to
// 100 characters, ASCII letters, digits and ":._/-", trimmed, with no
// empty, "." or ".." path segment, which a URL path would not keep.
func NormalizeRef(ref string) (string, bool) {
	r := strings.TrimSpace(ref)
	if r == "" || len(r) > MaxRef {
		return r, false
	}
	for seg := range strings.SplitSeq(r, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return r, false
		}
	}
	for _, c := range r {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune(":._/-", c)) {
			return r, false
		}
	}
	return r, true
}

// IssueKey is an issue's key: "WEB-12".
func IssueKey(projectKey string, number int64) string {
	return fmt.Sprintf("%s-%d", projectKey, number)
}

// ParseIssueKey splits "web-12" into "WEB" and 12, matching without
// regard to case (FR-12.1).
func ParseIssueKey(s string) (project string, number int64, ok bool) {
	k, n, found := strings.Cut(strings.TrimSpace(s), "-")
	if !found {
		return "", 0, false
	}
	project, ok = NormalizeKey(k)
	if !ok || n == "" || len(n) > 9 || n[0] == '0' {
		return "", 0, false
	}
	for _, r := range n {
		if r < '0' || r > '9' {
			return "", 0, false
		}
		number = number*10 + int64(r-'0')
	}
	return project, number, true
}

// LinkType is a kind of link between two issues (FR-22). Each is stored
// on both issues: outward on the one that names it ("blocks"), inward on
// the other ("is blocked by").
type LinkType string

const (
	Blocks     LinkType = "blocks"
	RelatesTo  LinkType = "relates"
	Duplicates LinkType = "duplicates"
)

// LinkTypes in the order menus list them.
var LinkTypes = []LinkType{Blocks, RelatesTo, Duplicates}

// Valid reports whether l is one of the link types.
func (l LinkType) Valid() bool { return slices.Contains(LinkTypes, l) }

// Wording is how the issue that holds a link names it: outward "blocks",
// inward "is blocked by".
func (l LinkType) Wording(outward bool) string {
	switch {
	case l == Blocks && outward:
		return "blocks"
	case l == Blocks:
		return "is blocked by"
	case l == RelatesTo:
		return "relates to"
	case l == Duplicates && outward:
		return "duplicates"
	case l == Duplicates:
		return "is duplicated by"
	}
	return string(l)
}

// Sprint states (FR-46).
const (
	SprintFuture = "future"
	SprintActive = "active"
	SprintClosed = "closed"
)
