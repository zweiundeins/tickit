package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/zweiundeins/lith/sqlite"
	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/docnodes"
	"github.com/zweiundeins/tickit/internal/markup"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tabs"
	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/wiki"
)

// Writes are the write calls of the Service (FR-151.5): each runs the
// tracker command a page's action runs, in the writer, as the token's
// person and without a tab (NFR-02.4).
type Writes struct {
	db *sqlite.DB
	w  *writer.Writer
	// Load reads an issue as GET /api/v1/issues/{key} answers it: a write
	// answers with the issue after it, a 409 with the issue as it is.
	Load func(ctx context.Context, c Caller, key string) (Issue, error)
}

// NewWrites makes the writes on a database and its writer; load is the
// reads' Issue.
func NewWrites(db *sqlite.DB, w *writer.Writer, load func(ctx context.Context, c Caller, key string) (Issue, error)) *Writes {
	return &Writes{db: db, w: w, Load: load}
}

// CreateProject is POST /api/v1/projects: the page's Create project
// (FR-02), open to every account (Q14), its creator its Admin and, unless
// in names another, its lead. It answers the project as Projects lists it.
func (s *Svc) CreateProject(ctx context.Context, c Caller, in NewProject) (Project, error) {
	if err := canWrite(c); err != nil {
		return Project{}, err
	}
	lead := meAs(c, in.Lead)
	if lead == "" {
		lead = c.Token.Person.ID
	}
	if !people.ValidID(lead) {
		return Project{}, writeRefused("lead", "That person does not exist.")
	}
	like := strings.TrimSpace(in.Like)
	if like != "" && len(in.Statuses) > 0 {
		return Project{}, writeInvalid("like", "Give like or statuses, not both.")
	}
	var wf *tracker.Workflow
	if like == "" {
		var err error
		if wf, err = newWorkflow(in); err != nil {
			return Project{}, err
		}
	}
	res, err := s.do(ctx, func(tx *writer.Tx) ([]byte, error) {
		cat, err := categoryID(tx, in.Category)
		if err != nil {
			return nil, err
		}
		if like != "" {
			if wf, err = likeWorkflow(tx, c, like, in.Start); err != nil {
				return nil, err
			}
		}
		cmd := tracker.CreateProject{By: callerBy(c), Key: in.Key, Name: in.Name, Description: in.Description, Lead: lead, Open: true,
			Repo: in.Repo, Category: cat, Workflow: wf, DefaultSession: in.DefaultSession}
		if err := cmd.Validate(); err != nil {
			return nil, err
		}
		res, err := cmd.ApplyResult(tx)
		if err != nil || lead == c.Token.Person.ID {
			return res, err
		}
		// After the command, so its rights and key come first; a refusal
		// here takes the project back with the transaction.
		return res, canLead(tx, lead)
	})
	if err != nil {
		return Project{}, err
	}
	var m map[string]string
	if err := json.Unmarshal(res, &m); err != nil {
		return Project{}, err
	}
	list, err := view(ctx, s, func(tx *sql.Tx) ([]Project, error) { return projectsOf(ctx, tx, []string{m["id"]}) })
	switch {
	case err != nil:
		return Project{}, err
	case len(list) != 1:
		return Project{}, notFound("The project " + m["key"])
	}
	return list[0], nil
}

// likeWorkflow is the statuses and start of the project like names, which
// the caller must read (FR-157.1); start, when given, picks another start.
func likeWorkflow(tx *writer.Tx, c Caller, like, start string) (*tracker.Workflow, error) {
	unknown := writeInvalid("like", "There is no project "+strings.ToUpper(like)+".")
	p, err := tracker.ProjectByKey(tx.Context(), tx, like)
	if errors.Is(err, access.ErrNotFound) {
		return nil, unknown
	} else if err != nil {
		return nil, err
	}
	if ok, err := access.Can(tx.Context(), tx, c.Token.Person, access.Read, access.ProjectScope(p.ID)); err != nil {
		return nil, err
	} else if !ok {
		return nil, unknown
	}
	w, err := tracker.ProjectWorkflow(tx.Context(), tx, p.ID)
	if err != nil {
		return nil, err
	}
	wf := &tracker.Workflow{Statuses: slices.Clone(w.Statuses), Start: w.Start}
	// An id shaped like a column's, which AddStatus once gave, gets a new one.
	for i, st := range wf.Statuses {
		if tracker.ColumnLike(st.ID) {
			if wf.Start == st.ID {
				wf.Start = st.Name
			}
			wf.Statuses[i].ID = ""
		}
	}
	if strings.TrimSpace(start) != "" {
		wf.Start = start
	}
	return wf, nil
}

// canLead refuses a lead who is no active account: in an open project
// every account is a Member, whom FR-03 lets lead.
func canLead(tx *writer.Tx, id string) error {
	p, err := people.Get(tx.Context(), tx, id)
	switch {
	case err != nil:
		return err
	case p.Kind != people.Account:
		return tabs.Refuse("lead", "That person does not exist.")
	case p.Inactive:
		return tabs.Refuse("lead", p.Name+" is deactivated and cannot lead a project.")
	}
	return nil
}

// CreateIssue is POST /api/v1/issues (FR-10).
func (s *Writes) CreateIssue(ctx context.Context, c Caller, in NewIssue) (Issue, error) {
	if err := canWrite(c); err != nil {
		return Issue{}, err
	}
	plan, err := s.prepareCreate(ctx, c, in)
	if err != nil {
		return Issue{}, err
	}
	res, err := s.do(ctx, func(tx *writer.Tx) ([]byte, error) {
		p, err := tracker.ProjectByKey(tx.Context(), tx, in.Project)
		if err != nil {
			return nil, err
		}
		if ok, err := access.Can(tx.Context(), tx, c.Token.Person, access.Read, access.ProjectScope(p.ID)); err != nil || !ok {
			return nil, cmpErr(err, access.ErrNotFound) // before the parent's refusal, which would name the key (FR-151.3)
		}
		return plan.apply(tx, p.ID)
	})
	if err != nil {
		return Issue{}, err
	}
	var m map[string]string
	if err := json.Unmarshal(res, &m); err != nil {
		return Issue{}, err
	}
	return s.Load(ctx, c, m["key"])
}

// issueCreate is a create's command as far as it is decided outside the
// writer: apply resolves the project and the parent's key in it.
type issueCreate struct {
	cmd    tracker.CreateIssue
	parent string
}

// tooManyLabels refuses a list longer than an issue's labels before the
// writer reads it.
func tooManyLabels() *Error {
	return writeRefused(tracker.FieldLabels, "An issue has 20 labels at most.")
}

func (s *Writes) prepareCreate(ctx context.Context, c Caller, in NewIssue) (issueCreate, error) {
	if len(in.Labels) > tracker.MaxLabels {
		return issueCreate{}, tooManyLabels()
	}
	assignee := meAs(c, in.Assignee)
	if assignee != "" && !people.ValidID(assignee) {
		return issueCreate{}, writeRefused(tracker.FieldAssignee, "That person does not exist.")
	}
	var estimate *int
	if in.Estimate != nil {
		m, err := minutes(*in.Estimate)
		if err != nil {
			return issueCreate{}, err
		}
		estimate = &m
	}
	desc, err := s.parse(ctx, c.Token.Person, in.Description, markup.Text, tracker.FieldDescription)
	if err != nil {
		return issueCreate{}, err
	}
	return issueCreate{parent: in.Parent, cmd: tracker.CreateIssue{By: callerBy(c), Type: tracker.IssueType(strings.ToLower(in.Type)), Summary: in.Summary,
		Description: desc, Priority: tracker.Priority(strings.ToLower(in.Priority)), Assignee: assignee, Labels: in.Labels,
		Due: strings.TrimSpace(in.Due), Estimate: estimate, Ref: in.Ref, Session: in.Session}}, nil
}

func (p issueCreate) apply(tx *writer.Tx, project string) ([]byte, error) {
	cmd := p.cmd
	cmd.Project = project
	if p.parent != "" {
		var err error
		if cmd.Parent, err = otherIssue(tx, cmd.By.Actor, p.parent, tracker.FieldParent, "That issue does not exist."); err != nil {
			return nil, err
		}
	}
	if err := cmd.Validate(); err != nil {
		return nil, err
	}
	return cmd.ApplyResult(tx)
}

// UpdateIssue is PATCH /api/v1/issues/{key} (FR-151.6, FR-151.7).
func (s *Writes) UpdateIssue(ctx context.Context, c Caller, key string, in IssuePatch) (Issue, error) {
	if err := canWrite(c); err != nil {
		return Issue{}, err
	}
	plan, err := s.preparePatch(ctx, c, in)
	if err != nil {
		return Issue{}, err
	}
	_, err = s.do(ctx, func(tx *writer.Tx) ([]byte, error) {
		id, err := readableIssueID(tx, plan.cmd.By.Actor, key)
		if err != nil {
			return nil, err
		}
		return nil, plan.apply(tx, id)
	})
	if err != nil {
		return Issue{}, s.withIssue(ctx, c, key, err)
	}
	return s.Load(ctx, c, key)
}

// issuePatch is a PATCH's command as far as it is decided outside the
// writer: apply names the issue and resolves the parent's key.
type issuePatch struct {
	cmd     tracker.UpdateIssue
	parent  *string // a key, "" to clear
	replace bool
}

func (s *Writes) preparePatch(ctx context.Context, c Caller, in IssuePatch) (issuePatch, error) {
	seen, descSeen, err := parseIfMatch(in.IfMatch)
	if err != nil {
		return issuePatch{}, err
	}
	p := issuePatch{cmd: tracker.UpdateIssue{By: callerBy(c), Seen: seen, Strict: seen != tracker.AnyVersion}, replace: in.DescriptionReplace}
	cmd := &p.cmd
	var descText *string
	for _, name := range patchFields(in.Fields) {
		raw := in.Fields[name]
		null := bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
		switch name {
		case "summary", "type", "priority":
			if null {
				return issuePatch{}, writeRefused(name, "The "+name+" cannot be cleared.")
			}
			v, err := jsonString(name, raw)
			if err != nil {
				return issuePatch{}, err
			}
			if name != "summary" {
				v = strings.ToLower(v)
			}
			cmd.Edits = append(cmd.Edits, tracker.FieldEdit{Field: name, Text: v})
		case "assignee", "due", "ref", "session":
			v, err := jsonOptString(name, raw, null)
			if err != nil {
				return issuePatch{}, err
			}
			if name == "assignee" {
				v = meAs(c, v)
			}
			if name == "assignee" && v != "" && !people.ValidID(v) {
				return issuePatch{}, writeRefused(tracker.FieldAssignee, "That person does not exist.")
			}
			cmd.Edits = append(cmd.Edits, tracker.FieldEdit{Field: name, Text: v})
		case "parent":
			v, err := jsonOptString(name, raw, null)
			if err != nil {
				return issuePatch{}, err
			}
			p.parent = &v
		case "estimate":
			e := tracker.FieldEdit{Field: tracker.FieldEstimate}
			if !null {
				var hours float64
				if err := json.Unmarshal(raw, &hours); err != nil {
					return issuePatch{}, writeInvalid(name, "The estimate is a number of hours.")
				}
				m, err := minutes(hours)
				if err != nil {
					return issuePatch{}, err
				}
				e.Num = &m
			}
			cmd.Edits = append(cmd.Edits, e)
		case "labels":
			labels := []string{}
			if !null {
				if err := json.Unmarshal(raw, &labels); err != nil {
					return issuePatch{}, writeInvalid(name, "The labels are a list of words.")
				}
			}
			if len(labels) > tracker.MaxLabels {
				return issuePatch{}, tooManyLabels()
			}
			cmd.Labels = &labels
		case "description":
			v, err := jsonOptString(name, raw, null)
			if err != nil {
				return issuePatch{}, err
			}
			descText = &v
		default:
			return issuePatch{}, writeInvalid(name, "No field "+name+" can be changed.")
		}
	}
	if descText != nil {
		doc, err := s.parse(ctx, c.Token.Person, *descText, markup.Text, tracker.FieldDescription)
		if err != nil {
			return issuePatch{}, err
		}
		cmd.Description = &tracker.DescriptionEdit{Doc: doc, Seen: descSeen}
	}
	return p, nil
}

func (p issuePatch) apply(tx *writer.Tx, id string) error {
	cmd := p.cmd
	cmd.Issue = id
	cmd.Edits = slices.Clone(cmd.Edits)
	// The right first, as the command checks it, so a reader is told 403 before any 422.
	if err := tracker.DescriptionEditable(tx, cmd.By, id); errors.As(err, new(*access.Denial)) {
		return err
	}
	if p.parent != nil {
		e := tracker.FieldEdit{Field: tracker.FieldParent}
		if *p.parent != "" {
			var err error
			if e.Text, err = otherIssue(tx, cmd.By.Actor, *p.parent, tracker.FieldParent, "That issue does not exist."); err != nil {
				return err
			}
		}
		cmd.Edits = append(cmd.Edits, e)
	}
	if cmd.Description != nil && !p.replace {
		if err := exactDescription(tx, cmd.By.Actor, id); err != nil {
			return err
		}
	}
	if err := cmd.Validate(); err != nil {
		return err
	}
	return cmd.Apply(tx)
}

// Transition is POST /api/v1/issues/{key}/transitions: the status menu's
// SetStatus (FR-16), with the status by id or name.
func (s *Writes) Transition(ctx context.Context, c Caller, key string, in TransitionIn) (Issue, error) {
	if err := canWrite(c); err != nil {
		return Issue{}, err
	}
	seen, _, err := parseIfMatch(in.IfMatch)
	if err != nil {
		return Issue{}, err
	}
	by := callerBy(c)
	_, err = s.do(ctx, func(tx *writer.Tx) ([]byte, error) {
		id, err := readableIssueID(tx, by.Actor, key)
		if err != nil {
			return nil, err
		}
		status, err := statusID(tx, id, in.Status)
		if err != nil {
			return nil, err
		}
		cmd := tracker.SetStatus{By: by, Issue: id, Seen: seen, Status: status, Strict: seen != tracker.AnyVersion}
		if err := cmd.Validate(); err != nil {
			return nil, err
		}
		return nil, cmd.Apply(tx)
	})
	if err != nil {
		return Issue{}, s.withIssue(ctx, c, key, err)
	}
	return s.Load(ctx, c, key)
}

// AddComment is POST /api/v1/issues/{key}/comments (FR-65, FR-67).
func (s *Writes) AddComment(ctx context.Context, c Caller, key string, in CommentIn) (Comment, error) {
	if err := canWrite(c); err != nil {
		return Comment{}, err
	}
	body, err := s.parse(ctx, c.Token.Person, in.Body, markup.Comment, "body")
	if err != nil {
		return Comment{}, err
	}
	if body == nil {
		return Comment{}, writeRefused("body", "Write something first.")
	}
	by := callerBy(c)
	var now string
	res, err := s.do(ctx, func(tx *writer.Tx) ([]byte, error) {
		l, err := readableIssue(tx, by.Actor, key)
		if err != nil {
			return nil, err
		}
		now = l.Key
		cmd := tracker.AddComment{By: by, Issue: l.Issue, Body: body}
		if err := cmd.Validate(); err != nil {
			return nil, err
		}
		return cmd.ApplyResult(tx)
	})
	if err != nil {
		return Comment{}, err
	}
	var m map[string]string
	if err := json.Unmarshal(res, &m); err != nil {
		return Comment{}, err
	}
	out := Comment{ID: m["id"], Issue: now, Author: Person{ID: by.Actor.ID, Name: by.Actor.Name}, Created: by.At.UTC().Truncate(time.Millisecond)} // as the reads give it
	out.Body, err = s.db.ViewValue(ctx, func(tx *sql.Tx) (string, error) {
		return markup.Write(body, (&textResolver{ctx: ctx, q: tx, me: by.Actor}).pageRef)
	})
	if err != nil {
		return Comment{}, err
	}
	out.Markdown, err = s.markdown(ctx, by.Actor, body)
	return out, err
}

// Link is POST /api/v1/issues/{key}/links (FR-22): kind as the issue
// names the link, "blocks" or "is blocked by".
func (s *Writes) Link(ctx context.Context, c Caller, key string, in LinkIn) (Issue, error) {
	if err := canWrite(c); err != nil {
		return Issue{}, err
	}
	t, outward, ok := linkKind(in.Kind)
	if !ok {
		return Issue{}, writeRefused(tracker.FieldLinks, "Pick blocks, is blocked by, relates to, duplicates or is duplicated by.")
	}
	by := callerBy(c)
	_, err := s.do(ctx, func(tx *writer.Tx) ([]byte, error) {
		id, err := readableIssueID(tx, by.Actor, key)
		if err != nil {
			return nil, err
		}
		other, err := otherIssue(tx, by.Actor, in.Issue, tracker.FieldLinks, "No issue has the key "+strings.ToUpper(strings.TrimSpace(in.Issue))+".")
		if err != nil {
			return nil, err
		}
		cmd := tracker.LinkIssues{By: by, Issue: id, Type: t, Other: other}
		if !outward {
			cmd.Issue, cmd.Other = other, id
		}
		if err := cmd.Validate(); err != nil {
			return nil, err
		}
		return nil, cmd.Apply(tx)
	})
	if err != nil {
		return Issue{}, err
	}
	return s.Load(ctx, c, key)
}

// Unlink is DELETE /api/v1/issues/{key}/links: the issue page's unlink
// (FR-22), the link named as Link names it. A link that is not there
// changes nothing.
func (s *Writes) Unlink(ctx context.Context, c Caller, key string, in LinkIn) (Issue, error) {
	if err := canWrite(c); err != nil {
		return Issue{}, err
	}
	t, outward, ok := linkKind(in.Kind)
	if !ok {
		return Issue{}, writeRefused(tracker.FieldLinks, "Pick blocks, is blocked by, relates to, duplicates or is duplicated by.")
	}
	by := callerBy(c)
	_, err := s.do(ctx, func(tx *writer.Tx) ([]byte, error) {
		id, err := readableIssueID(tx, by.Actor, key)
		if err != nil {
			return nil, err
		}
		other, err := otherIssue(tx, by.Actor, in.Issue, tracker.FieldLinks, "No issue has the key "+strings.ToUpper(strings.TrimSpace(in.Issue))+".")
		if err != nil {
			return nil, err
		}
		// A kind whose two sides read alike has no inverse to keep.
		cmd := tracker.UnlinkIssues{By: by, Issue: id, Type: t, Other: other, Exact: t.Wording(true) != t.Wording(false)}
		if !outward {
			cmd.Issue, cmd.Other = other, id
		}
		if err := cmd.Validate(); err != nil {
			return nil, err
		}
		return nil, cmd.Apply(tx)
	})
	if err != nil {
		return Issue{}, err
	}
	return s.Load(ctx, c, key)
}

// meAs is a person id a write takes, me for the token's person.
func meAs(c Caller, id string) string {
	if id = strings.TrimSpace(id); strings.EqualFold(id, tracker.Me) {
		return c.Token.Person.ID
	}
	return id
}

// minutes is an estimate in hours as the tracker keeps it.
func minutes(hours float64) (int, error) {
	if math.IsNaN(hours) || math.Abs(hours) > 1e6 {
		return 0, writeInvalid(tracker.FieldEstimate, "The estimate is a number of hours.")
	}
	return int(math.Round(hours * 60)), nil
}

// do runs fn in the writer and turns its failure into an *Error.
func (s *Writes) do(ctx context.Context, fn func(tx *writer.Tx) ([]byte, error)) ([]byte, error) {
	res, err := s.w.DoValue(ctx, func(tx *writer.Tx) ([]byte, error) {
		res, err := fn(tx)
		if err != nil {
			return res, err
		}
		return res, markOnce(ctx, tx)
	})
	return res, writeError(err)
}

// withIssue adds the issue as it is now to a conflict (FR-151.8).
func (s *Writes) withIssue(ctx context.Context, c Caller, key string, err error) error {
	var e *Error
	if errors.As(err, &e) && e.Code == CodeConflict && s.Load != nil {
		if is, lerr := s.Load(ctx, c, key); lerr == nil {
			e.Issue = &is
		}
	}
	return err
}

// canWrite refuses a read-only token (FR-151.3).
func canWrite(c Caller) error {
	if !c.Token.Write {
		return &Error{Status: http.StatusForbidden, Code: CodeForbidden, Message: "This token may only read."}
	}
	return nil
}

func callerBy(c Caller) tabs.By {
	at := c.At
	if at.IsZero() {
		at = time.Now()
	}
	return tabs.By{Actor: c.Token.Person, Op: c.Op, At: at}
}

// writeError maps a command's error to FR-151.8's: a denial 403, a
// conflict 409, a refusal 422, what the person may not read 404.
func writeError(err error) error {
	if err == nil {
		return nil
	}
	var e *Error
	var denial *access.Denial
	var conflict *tracker.Conflict
	var refusal *writer.Refusal
	switch {
	case errors.As(err, &e):
		return e
	case unavailable(err) != nil:
		return unavailable(err)
	case errors.Is(err, access.ErrNotFound):
		return &Error{Status: http.StatusNotFound, Code: CodeNotFound, Message: "Not found."}
	case errors.As(err, &denial):
		return &Error{Status: http.StatusForbidden, Code: CodeForbidden, Message: denial.Msg}
	case errors.As(err, &conflict):
		fields := conflict.Fields
		if len(fields) == 0 {
			fields = []string{conflict.Field}
		}
		return &Error{Status: http.StatusConflict, Code: CodeConflict, Message: conflict.Msg, Fields: fields}
	case errors.As(err, &refusal):
		out := &Error{Status: http.StatusUnprocessableEntity, Code: CodeRefused, Message: refusal.Msg}
		var f interface{ OnField() string }
		if errors.As(err, &f) {
			out.Field = f.OnField()
		}
		return out
	}
	return err
}

func writeRefused(field, msg string) *Error {
	return &Error{Status: http.StatusUnprocessableEntity, Code: CodeRefused, Message: msg, Field: field}
}

func writeInvalid(field, msg string) *Error {
	return &Error{Status: http.StatusBadRequest, Code: CodeInvalid, Message: msg, Field: field}
}

// parseIfMatch reads If-Match, the strong ETag "<issue>.<description>"
// (FR-151.7), quoted as HTTP sends it or bare as MCP's version; without
// it, or with "*", the change applies to the versions now.
func parseIfMatch(h string) (issue, desc int64, err error) {
	h = strings.TrimSpace(h)
	if h == "" || h == "*" {
		return tracker.AnyVersion, tracker.AnyVersion, nil
	}
	bad := writeInvalid("If-Match", `If-Match is the issue's ETag as sent, in quotes: "12.3".`)
	if strings.HasPrefix(h, `"`) {
		if len(h) < 2 || !strings.HasSuffix(h, `"`) {
			return 0, 0, bad
		}
		h = h[1 : len(h)-1]
	}
	a, b, ok := strings.Cut(h, ".")
	i, err1 := strconv.ParseUint(a, 10, 63)
	d, err2 := strconv.ParseUint(b, 10, 63)
	if !ok || err1 != nil || err2 != nil {
		return 0, 0, bad
	}
	return int64(i), int64(d), nil
}

// PatchFields are the fields a PATCH changes (FR-151.6), in the order
// they are decided and named.
var PatchFields = []string{"summary", "type", "priority", "assignee", "parent", "due", "estimate", "labels", "description", "ref", "session"}

// patchFields are a PATCH's fields in PatchFields' order, the others
// after them (refused as unknown).
func patchFields(fields map[string]json.RawMessage) []string {
	var out []string
	for _, f := range PatchFields {
		if _, ok := fields[f]; ok {
			out = append(out, f)
		}
	}
	for f := range fields {
		if !slices.Contains(PatchFields, f) {
			out = append(out, f)
		}
	}
	return out
}

func jsonString(field string, raw json.RawMessage) (string, error) {
	var v string
	if err := json.Unmarshal(raw, &v); err != nil {
		return "", writeInvalid(field, "The "+field+" is a string.")
	}
	return v, nil
}

func jsonOptString(field string, raw json.RawMessage, null bool) (string, error) {
	if null {
		return "", nil
	}
	return jsonString(field, raw)
}

// parse reads markup in a mode (FR-151.5) as actor names things in it
// (Resolver); blank text is no document.
func (s *Writes) parse(ctx context.Context, actor people.Person, text string, mode markup.Mode, field string) (json.RawMessage, error) {
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}
	doc, err := s.db.ViewValue(ctx, func(tx *sql.Tx) (json.RawMessage, error) {
		res := &textResolver{ctx: ctx, q: tx, me: actor}
		doc, err := markup.ParseMode(text, res, mode)
		if res.err != nil {
			return nil, &lookupError{res.err}
		}
		return doc, err
	})
	var lookup *lookupError
	if errors.As(err, &lookup) {
		return nil, lookup.err
	}
	if err != nil {
		msg := err.Error()
		if i := strings.Index(msg, ": "); strings.HasPrefix(msg, "line ") && i > 0 {
			msg = msg[i+2:]
		}
		return nil, writeRefused(field, "This text cannot be saved: "+msg+".")
	}
	return doc, nil
}

// lookupError is a lookup that failed while parsing: no refusal (K6).
type lookupError struct{ err error }

func (e *lookupError) Error() string { return e.err.Error() }

// markdown is a document as Markdown, its chips as the person may read them.
func (s *Writes) markdown(ctx context.Context, actor people.Person, raw json.RawMessage) (string, error) {
	d, err := docnodes.ParseDoc(raw)
	if err != nil {
		return "", err
	}
	return s.db.ViewValue(ctx, func(tx *sql.Tx) (string, error) {
		r, err := wiki.Resolve(ctx, tx, docnodes.References(d), func(project string) bool {
			ok, err := access.Can(ctx, tx, actor, access.Read, access.ProjectScope(project))
			return err == nil && ok
		})
		if err != nil {
			return "", err
		}
		return docnodes.Markdown(d, r), nil
	})
}

// readableIssueID resolves an issue key the actor may read, an old key too
// (FR-12); any other answers access.ErrNotFound.
func readableIssueID(tx *writer.Tx, actor people.Person, key string) (string, error) {
	l, err := readableIssue(tx, actor, key)
	return l.Issue, err
}

// readableIssue is readableIssueID's lookup, with the issue's key now.
func readableIssue(tx *writer.Tx, actor people.Person, key string) (tracker.KeyLookup, error) {
	l, err := tracker.IssueByKey(tx.Context(), tx, key)
	if err != nil {
		return tracker.KeyLookup{}, err
	}
	ok, err := access.Can(tx.Context(), tx, actor, access.Read, access.ProjectScope(l.Project))
	if err != nil {
		return tracker.KeyLookup{}, err
	}
	if !ok || l.Hidden && !access.SiteCan(actor, access.Moderate) {
		return tracker.KeyLookup{}, access.ErrNotFound
	}
	return l, nil
}

// otherIssue resolves a key a write names besides its issue: one the
// actor may not read is writeRefused on field as if it did not exist.
func otherIssue(tx *writer.Tx, actor people.Person, key, field, msg string) (string, error) {
	id, err := readableIssueID(tx, actor, strings.TrimSpace(key))
	if errors.Is(err, access.ErrNotFound) {
		return "", tabs.Refuse(field, msg)
	}
	return id, err
}

// statusID is a status of the issue's workflow by id or name; anything
// else goes to the command as it came, which refuses it.
func statusID(tx *writer.Tx, issue, status string) (string, error) {
	d, err := tracker.IssueDetail(tx.Context(), tx, issue)
	if err != nil {
		return "", err
	}
	list, err := tracker.Statuses(tx.Context(), tx, d.ProjectID)
	if err != nil {
		return "", err
	}
	for _, st := range list {
		if st.ID == status {
			return st.ID, nil
		}
	}
	for _, st := range list {
		if strings.EqualFold(st.Name, strings.TrimSpace(status)) {
			return st.ID, nil
		}
	}
	return status, nil
}

// linkKind reads a link's kind as the issue names it: "blocks" is
// outward, "is blocked by" inward; the type's own name is outward.
func linkKind(kind string) (tracker.LinkType, bool, bool) {
	k := strings.TrimSpace(kind)
	for _, t := range tracker.LinkTypes {
		for _, out := range []bool{true, false} {
			if strings.EqualFold(k, t.Wording(out)) {
				return t, out, true
			}
		}
		if strings.EqualFold(k, string(t)) {
			return t, true, true
		}
	}
	return "", false, false
}

// exactDescription refuses to replace a description the markup cannot
// say without loss (FR-151.7): markupExact is false.
func exactDescription(tx *writer.Tx, actor people.Person, issue string) error {
	var raw json.RawMessage
	h, err := tracker.DescriptionHead(tx.Context(), tx, issue)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		d, err := tracker.IssueDetail(tx.Context(), tx, issue)
		if err != nil {
			return err
		}
		raw = d.Description
	case err != nil:
		return err
	default:
		raw = docnodes.Marshal(h.Doc)
	}
	if !markupExact(tx.Context(), tx, actor, raw) {
		return tabs.Refuse(tracker.FieldDescription, "The description holds what tickit's markup cannot say: send \"description_replace\": true to replace it all the same.")
	}
	return nil
}

// markupExact reports whether markup says a document without loss, as
// actor reads and writes it: markup.Text, the writes' mode, of Write of it,
// with what q holds, gives it again. Mentions compare without their labels,
// so a renamed person does not count as a loss; a person, issue, page or
// image that is gone does, and so does a page actor may not read. The
// reads' description_exact and the writes' check are this one function.
func markupExact(ctx context.Context, q sqlite.Querier, actor people.Person, raw json.RawMessage) bool {
	if docnodes.IsBlank(raw) {
		return true
	}
	res := &textResolver{ctx: ctx, q: q, me: actor}
	text, err := markup.Write(raw, res.pageRef)
	if err != nil {
		return false
	}
	again, err := markup.ParseMode(text, res, markup.Text)
	if err != nil || res.err != nil {
		return false
	}
	a, err := unlabeled(raw)
	if err != nil {
		return false
	}
	b, err := unlabeled(again)
	return err == nil && bytes.Equal(a, b)
}

// unlabeled is a document in Marshal's form with its mentions' labels
// left out: a label is only what a mention shows of a person who is gone.
func unlabeled(raw json.RawMessage) ([]byte, error) {
	d, err := docnodes.ParseDoc(raw)
	if err != nil {
		return nil, err
	}
	var v any
	if err := json.Unmarshal(docnodes.Marshal(d), &v); err != nil {
		return nil, err
	}
	dropLabels(v)
	return json.Marshal(v)
}

func dropLabels(v any) {
	switch n := v.(type) {
	case map[string]any:
		if n["type"] == "mention" {
			if a, ok := n["attrs"].(map[string]any); ok {
				delete(a, "label")
			}
		}
		for _, c := range n {
			dropLabels(c)
		}
	case []any:
		for _, c := range n {
			dropLabels(c)
		}
	}
}
