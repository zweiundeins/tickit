package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/zweiundeins/lith/sqlite"
	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tracker"
)

// Svc is the Service of tickit's database: its reads here and in
// reads.go, its writes in writes.go.
type Svc struct {
	*Writes
	db   *sqlite.DB
	w    *writer.Writer
	now  func() time.Time
	demo bool
}

// SvcConfig is what a Svc reads and writes.
type SvcConfig struct {
	DB *sqlite.DB
	W  *writer.Writer
	// Now is the clock, time.Now when nil.
	Now func() time.Time
	// Demo offers guests as the pickers do (DM-14.5): only on the demo.
	Demo bool
}

// NewSvc returns the Service of cfg's database.
func NewSvc(cfg SvcConfig) *Svc {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	s := &Svc{db: cfg.DB, w: cfg.W, now: cfg.Now, demo: cfg.Demo}
	s.Writes = NewWrites(cfg.DB, cfg.W, func(ctx context.Context, c Caller, key string) (Issue, error) {
		return s.Issue(ctx, c, key, DefaultIssue)
	})
	return s
}

var _ Service = (*Svc)(nil)

// Errors of the reads and writes.
func notFound(what string) *Error {
	return &Error{Status: http.StatusNotFound, Code: CodeNotFound, Message: what + " was not found."}
}

func invalid(field, msg string) *Error {
	return &Error{Status: http.StatusBadRequest, Code: CodeInvalid, Field: field, Message: msg}
}

func refused(field, msg string) *Error {
	return &Error{Status: http.StatusUnprocessableEntity, Code: CodeRefused, Field: field, Message: msg}
}

// apiError turns an error of a read into the *Error a client gets: a
// scope or a row that is not there, or not readable, is a 404.
func apiError(err error, what string) error {
	var e *Error
	switch {
	case err == nil:
		return nil
	case errors.As(err, &e):
		return e
	case errors.Is(err, access.ErrNotFound), errors.Is(err, sql.ErrNoRows):
		return notFound(what)
	}
	return fmt.Errorf("api: %w", err)
}

// person is a person as the API names them (FR-151.13).
func person(p people.Person) Person { return Person{ID: p.ID, Name: p.Name} }

// personPtr is a person of an optional field, nil for none.
func personPtr(m map[string]people.Person, id string) *Person {
	if id == "" {
		return nil
	}
	p := person(m[id])
	return &p
}

// reader is who reads, in one read transaction: the projects they may
// read, looked up once.
type reader struct {
	ctx      context.Context
	q        sqlite.Querier
	me       people.Person
	readable []string
	can      map[string]bool
}

func (s *Svc) reader(ctx context.Context, q sqlite.Querier, c Caller) (*reader, error) {
	ids, err := tracker.Readable(ctx, q, c.Token.Person)
	if err != nil {
		return nil, err
	}
	r := &reader{ctx: ctx, q: q, me: c.Token.Person, readable: ids, can: map[string]bool{}}
	for _, id := range ids {
		r.can[id] = true
	}
	return r, nil
}

// project resolves a project key the person may read; another is not
// found (FR-151.3).
func (r *reader) project(key string) (tracker.Project, error) {
	p, err := tracker.ProjectByKey(r.ctx, r.q, key)
	switch {
	case err != nil && !errors.Is(err, access.ErrNotFound):
		return tracker.Project{}, err
	case err != nil || !r.can[p.ID]:
		return tracker.Project{}, notFound("The project " + key)
	}
	return p, nil
}

// issue resolves an issue key, old keys too (FR-12), of a project the
// person may read and neither deleted nor hidden; another is not found.
func (r *reader) issue(key string) (tracker.Detail, error) {
	l, err := tracker.IssueByKey(r.ctx, r.q, key)
	switch {
	case err != nil && !errors.Is(err, access.ErrNotFound):
		return tracker.Detail{}, err
	case err != nil || l.Deleted || !r.can[l.Project]:
		return tracker.Detail{}, notFound("The issue " + key)
	}
	d, err := tracker.IssueDetail(r.ctx, r.q, l.Issue)
	if err != nil {
		return d, apiError(err, "The issue "+key)
	}
	if !d.Deleted.IsZero() || d.Hidden || !r.can[d.ProjectID] {
		return tracker.Detail{}, notFound("The issue " + key)
	}
	return d, nil
}
