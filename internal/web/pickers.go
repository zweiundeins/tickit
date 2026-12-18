package web

import (
	"context"
	"time"

	"github.com/zweiundeins/lith/sqlite"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/wiki"
)

// assignable is whom a project's assignee picker offers (FR-17.1): on the
// demo its members, who acted in it lately and the seeded people; without
// the demo every active account that may read the project (DM-14.5).
func (s *Server) assignable(ctx context.Context, q sqlite.Querier, project string) ([]people.Person, error) {
	if s.demoOn {
		return tracker.Assignable(ctx, q, project, "", time.Now())
	}
	return access.AccountReaders(ctx, q, access.ProjectScope(project))
}

// mentionable is whom a space's comments mention by "@" (FR-67.1), as
// assignable says.
func (s *Server) mentionable(ctx context.Context, q sqlite.Querier, space string) ([]people.Person, error) {
	if s.demoOn {
		return wiki.Mentionable(ctx, q, space, time.Now())
	}
	return access.AccountReaders(ctx, q, access.SpaceScope(space))
}
