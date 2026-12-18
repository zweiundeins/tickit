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
	"github.com/zweiundeins/tickit/internal/images"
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

// CreateIssue is POST /api/v1/issues (FR-10).
func (s *Writes) CreateIssue(ctx context.Context, c Caller, in NewIssue) (Issue, error) {
	if err := canWrite(c); err != nil {
		return Issue{}, err
	}
	if in.Assignee != "" && !people.ValidID(in.Assignee) {
		return Issue{}, writeRefused(tracker.FieldAssignee, "That person does not exist.")
	}
	desc, err := s.parse(ctx, in.Description, markup.Text, tracker.FieldDescription)
	if err != nil {
		return Issue{}, err
	}
	by := callerBy(c)
	res, err := s.do(ctx, func(tx *writer.Tx) ([]byte, error) {
		p, err := tracker.ProjectByKey(tx.Context(), tx, in.Project)
		if err != nil {
			return nil, err
		}
		cmd := tracker.CreateIssue{By: by, Project: p.ID, Type: tracker.IssueType(strings.ToLower(in.Type)), Summary: in.Summary,
			Description: desc, Priority: tracker.Priority(strings.ToLower(in.Priority)), Assignee: in.Assignee, Labels: in.Labels}
		if in.Parent != "" {
			if cmd.Parent, err = otherIssue(tx, by.Actor, in.Parent, tracker.FieldParent, "That issue does not exist."); err != nil {
				return nil, err
			}
		}
		if err := cmd.Validate(); err != nil {
			return nil, err
		}
		return cmd.ApplyResult(tx)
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

// UpdateIssue is PATCH /api/v1/issues/{key} (FR-151.6, FR-151.7).
func (s *Writes) UpdateIssue(ctx context.Context, c Caller, key string, in IssuePatch) (Issue, error) {
	if err := canWrite(c); err != nil {
		return Issue{}, err
	}
	seen, descSeen, err := parseIfMatch(in.IfMatch)
	if err != nil {
		return Issue{}, err
	}
	cmd := tracker.UpdateIssue{By: callerBy(c), Seen: seen, Strict: seen != tracker.AnyVersion}
	var parent *string // a key, "" to clear
	var descText *string
	for _, name := range patchFields(in.Fields) {
		raw := in.Fields[name]
		null := bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
		switch name {
		case "description_replace":
			continue
		case "summary", "type", "priority":
			if null {
				return Issue{}, writeRefused(name, "The "+name+" cannot be cleared.")
			}
			v, err := jsonString(name, raw)
			if err != nil {
				return Issue{}, err
			}
			if name != "summary" {
				v = strings.ToLower(v)
			}
			cmd.Edits = append(cmd.Edits, tracker.FieldEdit{Field: name, Text: v})
		case "assignee", "due":
			v, err := jsonOptString(name, raw, null)
			if err != nil {
				return Issue{}, err
			}
			if name == "assignee" && v != "" && !people.ValidID(v) {
				return Issue{}, writeRefused(tracker.FieldAssignee, "That person does not exist.")
			}
			cmd.Edits = append(cmd.Edits, tracker.FieldEdit{Field: name, Text: v})
		case "parent":
			v, err := jsonOptString(name, raw, null)
			if err != nil {
				return Issue{}, err
			}
			parent = &v
		case "estimate":
			e := tracker.FieldEdit{Field: tracker.FieldEstimate}
			if !null {
				var hours float64
				if err := json.Unmarshal(raw, &hours); err != nil || math.IsNaN(hours) || math.Abs(hours) > 1e6 {
					return Issue{}, writeInvalid(name, "The estimate is a number of hours.")
				}
				m := int(math.Round(hours * 60))
				e.Num = &m
			}
			cmd.Edits = append(cmd.Edits, e)
		case "labels":
			labels := []string{}
			if !null {
				if err := json.Unmarshal(raw, &labels); err != nil {
					return Issue{}, writeInvalid(name, "The labels are a list of words.")
				}
			}
			cmd.Labels = &labels
		case "description":
			v, err := jsonOptString(name, raw, null)
			if err != nil {
				return Issue{}, err
			}
			descText = &v
		default:
			return Issue{}, writeInvalid(name, "No field "+name+" can be changed.")
		}
	}
	if descText != nil {
		doc, err := s.parse(ctx, *descText, markup.Text, tracker.FieldDescription)
		if err != nil {
			return Issue{}, err
		}
		cmd.Description = &tracker.DescriptionEdit{Doc: doc, Seen: descSeen}
	}
	replace := in.DescriptionReplace || bytes.Equal(bytes.TrimSpace(in.Fields["description_replace"]), []byte("true"))
	_, err = s.do(ctx, func(tx *writer.Tx) ([]byte, error) {
		id, err := readableIssueID(tx, cmd.By.Actor, key)
		if err != nil {
			return nil, err
		}
		cmd.Issue = id
		if parent != nil {
			e := tracker.FieldEdit{Field: tracker.FieldParent}
			if *parent != "" {
				if e.Text, err = otherIssue(tx, cmd.By.Actor, *parent, tracker.FieldParent, "That issue does not exist."); err != nil {
					return nil, err
				}
			}
			cmd.Edits = append(cmd.Edits, e)
		}
		if cmd.Description != nil && !replace {
			if err := exactDescription(tx, id); err != nil {
				return nil, err
			}
		}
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
	body, err := s.parse(ctx, in.Body, markup.Comment, "body")
	if err != nil {
		return Comment{}, err
	}
	if body == nil {
		return Comment{}, writeRefused("body", "Write something first.")
	}
	by := callerBy(c)
	res, err := s.do(ctx, func(tx *writer.Tx) ([]byte, error) {
		id, err := readableIssueID(tx, by.Actor, key)
		if err != nil {
			return nil, err
		}
		cmd := tracker.AddComment{By: by, Issue: id, Body: body}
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
	out := Comment{ID: m["id"], Author: Person{ID: by.Actor.ID, Name: by.Actor.Name}, Created: by.At.UTC().Truncate(time.Millisecond)} // as the reads give it
	if out.Body, err = markup.Write(body, nil); err != nil {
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

// do runs fn in the writer and turns its failure into an *Error.
func (s *Writes) do(ctx context.Context, fn func(tx *writer.Tx) ([]byte, error)) ([]byte, error) {
	res, err := s.w.DoValue(ctx, fn)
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

// parseIfMatch reads If-Match, "<issue>.<description>" (FR-151.7); without it
// the change applies to the versions now.
func parseIfMatch(h string) (issue, desc int64, err error) {
	h = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(h), "W/"))
	h = strings.Trim(h, `"`)
	if h == "" || h == "*" {
		return tracker.AnyVersion, tracker.AnyVersion, nil
	}
	a, b, ok := strings.Cut(h, ".")
	i, err1 := strconv.ParseInt(a, 10, 64)
	d, err2 := strconv.ParseInt(b, 10, 64)
	if !ok || err1 != nil || err2 != nil || i < 0 || d < 0 {
		return 0, 0, writeInvalid("", `If-Match is the issue's ETag, "<issue>.<description>".`)
	}
	return i, d, nil
}

// patchFields is the order a PATCH's fields are decided and named in.
func patchFields(fields map[string]json.RawMessage) []string {
	order := []string{"summary", "type", "priority", "assignee", "parent", "due", "estimate", "labels", "description", "description_replace"}
	var out []string
	for _, f := range order {
		if _, ok := fields[f]; ok {
			out = append(out, f)
		}
	}
	for f := range fields {
		if !slices.Contains(order, f) {
			out = append(out, f) // writeRefused as unknown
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

// parse reads markup in a mode (FR-151.5); blank text is no document.
func (s *Writes) parse(ctx context.Context, text string, mode markup.Mode, field string) (json.RawMessage, error) {
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}
	doc, err := s.db.ViewValue(ctx, func(tx *sql.Tx) (json.RawMessage, error) {
		return markup.ParseMode(text, markupResolver{ctx, tx}, mode)
	})
	if err != nil {
		msg := err.Error()
		if i := strings.Index(msg, ": "); strings.HasPrefix(msg, "line ") && i > 0 {
			msg = msg[i+2:]
		}
		return nil, writeRefused(field, "This text cannot be saved: "+msg+".")
	}
	return doc, nil
}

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

// markupResolver answers what a person's markup names: issues by key, people by
// id, pages by id or "SPACE/Title", images of the library and uploads.
// What it does not know stays text (markup.Text).
type markupResolver struct {
	ctx context.Context
	q   sqlite.Querier
}

func (r markupResolver) Issue(key string) bool {
	ref, err := tracker.RefByKey(r.ctx, r.q, key)
	return err == nil && ref != nil
}

func (r markupResolver) Person(id string) (string, bool) {
	if !people.ValidID(id) {
		return "", false
	}
	p, err := people.Get(r.ctx, r.q, id)
	if err != nil || p.Kind == people.Deleted {
		return "", false
	}
	return p.Name, true
}

func (r markupResolver) Page(ref string) (string, bool) {
	var id string
	var err error
	if space, title, ok := strings.Cut(ref, "/"); ok {
		err = r.q.QueryRowContext(r.ctx, `SELECT p.id FROM pages p JOIN spaces s ON s.id = p.space_id
			WHERE s.key = ? AND lower(p.title) = lower(?) AND p.state = 'current'`, strings.ToUpper(space), title).Scan(&id)
	} else {
		err = r.q.QueryRowContext(r.ctx, `SELECT id FROM pages WHERE id = ? AND state = 'current'`, ref).Scan(&id)
	}
	return id, err == nil
}

func (r markupResolver) Image(id string) bool {
	if images.InLibrary(id) {
		return true
	}
	ok, _ := images.Exists(r.ctx, r.q, id)
	return ok
}

// readableIssueID resolves an issue key the actor may read, an old key too
// (FR-12); any other answers access.ErrNotFound.
func readableIssueID(tx *writer.Tx, actor people.Person, key string) (string, error) {
	l, err := tracker.IssueByKey(tx.Context(), tx, key)
	if err != nil {
		return "", err
	}
	ok, err := access.Can(tx.Context(), tx, actor, access.Read, access.ProjectScope(l.Project))
	if err != nil {
		return "", err
	}
	if !ok || l.Hidden && !access.SiteCan(actor, access.Moderate) {
		return "", access.ErrNotFound
	}
	return l.Issue, nil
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
// say without loss (FR-151.7): markup.Parse of markup.Write of it is
// another document.
func exactDescription(tx *writer.Tx, issue string) error {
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
	if !markupExact(tx.Context(), tx, raw) {
		return tabs.Refuse(tracker.FieldDescription, "The description holds what tickit's markup cannot say: send \"description_replace\": true to replace it all the same.")
	}
	return nil
}

// markupExact reports whether markup says a document without loss: Parse
// of Write of it, with what q holds, gives it again. Mentions keep their
// labels, so a renamed person does not count as a loss; a person, issue,
// page or image that is gone does. The reads' description_exact and the
// writes' check are this one function.
func markupExact(ctx context.Context, q sqlite.Querier, raw json.RawMessage) bool {
	if docnodes.IsBlank(raw) {
		return true
	}
	d, err := docnodes.ParseDoc(raw)
	if err != nil {
		return false
	}
	text, err := markup.Write(raw, nil)
	if err != nil {
		return false
	}
	labels := map[string]string{}
	collectLabels(raw, labels)
	again, err := markup.Parse(text, exactResolver{markupResolver{ctx, q}, labels})
	if err != nil {
		return false
	}
	d2, err := docnodes.ParseDoc(again)
	if err != nil {
		return false
	}
	return bytes.Equal(docnodes.Marshal(d), docnodes.Marshal(d2))
}

// exactResolver resolves as the writes do, a mention by its own label.
type exactResolver struct {
	markupResolver
	labels map[string]string
}

func (r exactResolver) Person(id string) (string, bool) {
	if _, ok := r.markupResolver.Person(id); !ok {
		return "", false
	}
	return r.labels[id], true
}

// collectLabels finds the labels of a document's mentions.
func collectLabels(raw json.RawMessage, into map[string]string) {
	var n struct {
		Type  string `json:"type"`
		Attrs struct {
			PersonID string `json:"personId"`
			Label    string `json:"label"`
		} `json:"attrs"`
		Content []json.RawMessage `json:"content"`
	}
	if json.Unmarshal(raw, &n) != nil {
		return
	}
	if n.Type == "mention" {
		into[n.Attrs.PersonID] = n.Attrs.Label
	}
	for _, c := range n.Content {
		collectLabels(c, into)
	}
}
