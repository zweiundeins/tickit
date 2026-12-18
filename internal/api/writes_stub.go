package api

import (
	"context"
	"net/http"
)

// The writes until rw/apiwrites brings writes.go; this file goes then.

func notYet() error {
	return &Error{Status: http.StatusNotImplemented, Code: "not_implemented", Message: "Writes are not implemented yet."}
}

func (s *Svc) CreateIssue(context.Context, Caller, NewIssue) (Issue, error) { return Issue{}, notYet() }
func (s *Svc) UpdateIssue(context.Context, Caller, string, IssuePatch) (Issue, error) {
	return Issue{}, notYet()
}
func (s *Svc) Transition(context.Context, Caller, string, TransitionIn) (Issue, error) {
	return Issue{}, notYet()
}
func (s *Svc) AddComment(context.Context, Caller, string, CommentIn) (Comment, error) {
	return Comment{}, notYet()
}
func (s *Svc) Link(context.Context, Caller, string, LinkIn) (Issue, error) { return Issue{}, notYet() }
