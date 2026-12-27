// Package api is tickit's JSON API (FR-151) and the functions its routes
// and the MCP tools (FR-154) share. This file is the contract the parts
// are built against: the transport, the tokens, the writes and MCP.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/zweiundeins/tickit/internal/people"
)

// Token is an authenticated personal token (FR-153): the person it acts
// for, as people.Lookup gives them at the time of the call.
type Token struct {
	ID     string // the token's row id, never the token itself
	Person people.Person
	Write  bool // read and write; false is read only
}

// Authenticator resolves a bearer token. internal/tokens implements it.
// Every failure is ErrUnauthorized, so the 401 is the same in each case.
type Authenticator interface {
	Authenticate(ctx context.Context, bearer string, now time.Time) (Token, error)
}

// ErrUnauthorized is a missing, unknown, expired or revoked token.
var ErrUnauthorized = errors.New("api: unauthorized")

// Codes of FR-151.8.
const (
	CodeRefused             = "refused"
	CodeConflict            = "conflict"
	CodeUnauthorized        = "unauthorized"
	CodeForbidden           = "forbidden"
	CodeNotFound            = "not_found"
	CodeIdempotencyMismatch = "idempotency_mismatch"
	CodeRateLimited         = "rate_limited"
	CodeInvalid             = "invalid"  // a body or parameter that does not parse, 400
	CodeInternal            = "internal" // a failure of the server, 500 or 503
)

// Error is the error of FR-151.8, for the JSON routes and the MCP tools.
type Error struct {
	Status  int      `json:"-"`
	Code    string   `json:"code"`
	Message string   `json:"message,omitempty"`
	Field   string   `json:"field,omitempty"`
	Fields  []string `json:"fields,omitempty"`
	Issue   *Issue   `json:"-"` // a 409's issue as it is now, sent beside "error"
	// RetryAfter is a 429's wait (FR-151.11), sent as Retry-After.
	RetryAfter time.Duration `json:"-"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// Caller is who makes a call: the token and the operation id of
// FR-151.9 (the Idempotency-Key, or a fresh id).
type Caller struct {
	Token Token
	Op    string
	At    time.Time
}

// Service is every call of FR-151.4 and FR-151.5. The JSON routes and the
// MCP tools call it; neither calls the other over HTTP. A method returns
// an *Error for every failure a client is told about.
type Service interface {
	Projects(ctx context.Context, c Caller, q ProjectQuery) ([]Project, error)
	People(ctx context.Context, c Caller, project string) ([]Person, error)
	Issues(ctx context.Context, c Caller, q IssueQuery) (IssuePage, error)
	Me(ctx context.Context, c Caller) (Me, error)
	Sprints(ctx context.Context, c Caller, project string) ([]Sprint, error)
	Components(ctx context.Context, c Caller, project string) ([]Component, error)
	Issue(ctx context.Context, c Caller, key string, o IssueOptions) (Issue, error)
	Comments(ctx context.Context, c Caller, key, cursor string) (CommentPage, error)
	History(ctx context.Context, c Caller, key, cursor string) (HistoryPage, error)
	Activity(ctx context.Context, c Caller, q ActivityQuery) (ActivityPage, error)

	CreateProject(ctx context.Context, c Caller, in NewProject) (Project, error)
	CreateIssue(ctx context.Context, c Caller, in NewIssue) (Issue, error)
	UpdateIssue(ctx context.Context, c Caller, key string, in IssuePatch) (Issue, error)
	Transition(ctx context.Context, c Caller, key string, in TransitionIn) (Issue, error)
	AddComment(ctx context.Context, c Caller, key string, in CommentIn) (Comment, error)
	Link(ctx context.Context, c Caller, key string, in LinkIn) (Issue, error)
	Unlink(ctx context.Context, c Caller, key string, in LinkIn) (Issue, error)

	// UpsertIssue creates the issue of a project that holds a ref, or
	// changes it; created says which (FR-157.4).
	UpsertIssue(ctx context.Context, c Caller, project, ref string, in IssueUpsert) (i Issue, created bool, err error)
	PageService     // the wiki's spaces and pages (FR-158), pages.go
	CategoryService // the projects' categories (FR-159), categories.go
	WorkflowService // a status added to a workflow (FR-157.10), statuses.go
	ImageService    // upload URLs for images (FR-151.16), images.go
}

// Me is the token's person and what the token may do.
type Me struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Permission string `json:"permission"` // PermissionRead or PermissionWrite
}

// Permissions of a token (FR-153.1).
const (
	PermissionRead  = "read"
	PermissionWrite = "write" // read and write
)

type Sprint struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	State string `json:"state"` // active, future or closed
	Goal  string `json:"goal,omitempty"`
	Start string `json:"start,omitempty"` // YYYY-MM-DD
	End   string `json:"end,omitempty"`
}

type Component struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// IssueOptions say how many of an issue's newest comments and history
// entries a read holds, 0 to IssueComments each.
type IssueOptions struct {
	Comments int
	History  int
}

// DefaultIssue is what GET of an issue and a write's answer hold.
var DefaultIssue = IssueOptions{Comments: 10}

type Project struct {
	Key        string   `json:"key"`
	Name       string   `json:"name"`
	Lead       *Person  `json:"lead,omitempty"`
	Statuses   []Status `json:"statuses"`
	OpenIssues int      `json:"open_issues"`
	Repo       string   `json:"repo,omitempty"`     // FR-157.2
	Category   string   `json:"category,omitempty"` // FR-159.4: its name
	// DefaultSession is the session of new issues (FR-157.8).
	DefaultSession string `json:"default_session,omitempty"`
}

// ProjectQuery filters the projects: Repo, when set, exactly; Category,
// when set, by a category's id or name.
type ProjectQuery struct {
	Repo     string
	Category string
}

type Status struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Category  string `json:"category"`
	Attention bool   `json:"attention,omitempty"` // shows as a warning
	Dropped   bool   `json:"dropped,omitempty"`   // a Done status that closes without doing (FR-157.10)
}

type Person struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// IssueQuery holds the issue list's query parameters by their names
// (tracker.Filter's Values and Sort), plus limit and cursor.
type IssueQuery struct {
	Params map[string][]string
	Limit  int // 50 when 0, at most 100
	Cursor string
}

type IssuePage struct {
	Issues []IssueSummary `json:"issues"`
	Next   string         `json:"next,omitempty"`
}

type IssueSummary struct {
	Key      string    `json:"key"`
	Summary  string    `json:"summary"`
	Type     string    `json:"type"`
	Status   Status    `json:"status"`
	Priority string    `json:"priority"`
	Assignee *Person   `json:"assignee,omitempty"`
	Labels   []string  `json:"labels"`
	Due      string    `json:"due,omitempty"`     // YYYY-MM-DD
	Ref      string    `json:"ref,omitempty"`     // FR-157.3
	Session  string    `json:"session,omitempty"` // FR-157.7
	Updated  time.Time `json:"updated"`
}

type Issue struct {
	IssueSummary
	Project             string         `json:"project"`
	Reporter            *Person        `json:"reporter,omitempty"`
	Parent              string         `json:"parent,omitempty"`
	Children            []string       `json:"children"`
	Links               []IssueLink    `json:"links"`
	Estimate            *float64       `json:"estimate,omitempty"`
	Created             time.Time      `json:"created"`
	Description         string         `json:"description"`
	DescriptionMarkdown string         `json:"description_markdown"`
	DescriptionExact    bool           `json:"description_exact"`
	Comments            []Comment      `json:"comments"`
	CommentsNext        string         `json:"comments_next,omitempty"`
	History             []HistoryEntry `json:"history"`
	HistoryNext         string         `json:"history_next,omitempty"`
	// Version is the ETag of FR-151.7: the issue's version and its
	// description document's, "<issue>.<description>".
	Version string `json:"version"`
}

type IssueLink struct {
	Kind  string `json:"kind"` // as the issue page names it, e.g. "blocks"
	Issue string `json:"issue"`
}

type Comment struct {
	ID       string    `json:"id"`
	Issue    string    `json:"issue,omitempty"` // the issue's key now, in a write's answer (FR-07.5)
	Author   Person    `json:"author"`
	Created  time.Time `json:"created"`
	Body     string    `json:"body"`          // markup
	Markdown string    `json:"body_markdown"` // for display
}

type CommentPage struct {
	Comments []Comment `json:"comments"`
	Next     string    `json:"next,omitempty"`
}

type HistoryEntry struct {
	At     time.Time       `json:"at"`
	Person Person          `json:"person"`
	Field  string          `json:"field"`
	From   json.RawMessage `json:"from"`
	To     json.RawMessage `json:"to"`
}

type HistoryPage struct {
	History []HistoryEntry `json:"history"`
	Next    string         `json:"next,omitempty"`
}

type ActivityQuery struct {
	Since   time.Time
	Cursor  string
	Project string
}

type ActivityPage struct {
	Changes []Change `json:"changes"`
	Next    string   `json:"next,omitempty"`
}

type Change struct {
	At     time.Time `json:"at"`
	Person Person    `json:"person"`
	Issue  string    `json:"issue"`
	Kind   string    `json:"kind"`
	Fields []string  `json:"fields,omitempty"`
}

type NewProject struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"` // plain text
	Lead        string `json:"lead,omitempty"`        // a person id or me; the caller when empty
	Repo        string `json:"repo,omitempty"`        // FR-157.2
	Category    string `json:"category,omitempty"`    // FR-159.4: an id or a name
	// DefaultSession is the session of new issues (FR-157.8).
	DefaultSession string `json:"default_session,omitempty"`
	// Statuses and Start are the workflow (FR-157.1); none: the default.
	Statuses []NewStatus `json:"statuses,omitempty"`
	Start    string      `json:"start,omitempty"` // a status's id or name
	// Like is a project whose statuses and start the new one copies
	// (FR-157.1); not with Statuses.
	Like string `json:"like,omitempty"`
}

// NewStatus is a status of a new project's workflow; its id comes from
// its name when empty.
type NewStatus struct {
	ID        string `json:"id,omitempty"`
	Name      string `json:"name"`
	Category  string `json:"category"`
	Attention bool   `json:"attention,omitempty"`
	Dropped   bool   `json:"dropped,omitempty"`
}

type NewIssue struct {
	Project     string   `json:"project"`
	Type        string   `json:"type"`
	Summary     string   `json:"summary"`
	Description string   `json:"description,omitempty"` // markup
	Assignee    string   `json:"assignee,omitempty"`
	Priority    string   `json:"priority,omitempty"`
	Labels      []string `json:"labels,omitempty"`
	Parent      string   `json:"parent,omitempty"`
	Due         string   `json:"due,omitempty"`      // YYYY-MM-DD
	Estimate    *float64 `json:"estimate,omitempty"` // hours
	Ref         string   `json:"ref,omitempty"`      // FR-157.3
	Session     string   `json:"session,omitempty"`  // FR-157.7; the project's default when empty
}

// IssueUpsert is the body of PUT .../issues/by-ref/{ref} (FR-157.4): the
// fields of a create, or of a PATCH when an issue holds the ref, and
// Reopen, which moves a closed issue to the workflow's start.
type IssueUpsert struct {
	Fields             map[string]json.RawMessage
	Reopen             bool
	DescriptionReplace bool
	IfMatch            string
}

// IssuePatch is a PATCH body (FR-151.6): a field present with null clears
// it, a field absent stays. Each value is the field's raw JSON so the two
// can be told apart; IfMatch comes from the If-Match header.
type IssuePatch struct {
	Fields             map[string]json.RawMessage
	DescriptionReplace bool
	IfMatch            string
}

type TransitionIn struct {
	Status  string `json:"status"` // id or name
	IfMatch string `json:"-"`
}

type CommentIn struct {
	Body string `json:"body"` // markup
}

type LinkIn struct {
	Kind  string `json:"kind"`
	Issue string `json:"issue"`
}
