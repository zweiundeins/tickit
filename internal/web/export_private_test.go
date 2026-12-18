package web

import (
	"context"

	"github.com/zweiundeins/tickit/internal/people"
)

// Assignable is whom the server's assignee picker offers in a project.
func (s *Server) Assignable(ctx context.Context, project string) ([]people.Person, error) {
	return s.assignable(ctx, s.db.R, project)
}
