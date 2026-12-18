package web

import (
	"cmp"
	"context"
	"slices"
	"strings"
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
	return accountReaders(ctx, q, access.ProjectScope(project))
}

// mentionable is whom a space's comments mention by "@" (FR-67.1), as
// assignable says.
func (s *Server) mentionable(ctx context.Context, q sqlite.Querier, space string) ([]people.Person, error) {
	if s.demoOn {
		return wiki.Mentionable(ctx, q, space, time.Now())
	}
	return accountReaders(ctx, q, access.SpaceScope(space))
}

// accountReaders are the active accounts that may read a scope, by name, as they
// act without the demo: a moderator with no site role (DM-12.5).
func accountReaders(ctx context.Context, q sqlite.Querier, sc access.Scope) ([]people.Person, error) {
	all, err := activeAccounts(ctx, q)
	if err != nil {
		return nil, err
	}
	var out []people.Person
	for _, p := range all {
		if p.Role == people.Moderator {
			p.Role = people.NoRole
		}
		ok, err := access.Can(ctx, q, p, access.Read, sc)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, p)
		}
	}
	return out, nil
}

// activeAccounts are every active account, by name.
func activeAccounts(ctx context.Context, q sqlite.Querier) ([]people.Person, error) {
	rows, err := q.QueryContext(ctx, `SELECT person_id FROM accounts WHERE status = 'active'`)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	found, err := people.Lookup(ctx, q, ids...)
	if err != nil {
		return nil, err
	}
	out := make([]people.Person, 0, len(found))
	for _, p := range found {
		if p.Kind == people.Account && !p.Inactive {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(a, b people.Person) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.ID, b.ID))
	})
	return out, nil
}
