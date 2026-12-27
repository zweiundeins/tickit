package notify

import (
	"context"
	"database/sql"
	"errors"

	"github.com/zweiundeins/lith/sqlite"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/people"
)

// canRead reports whether person may read a subject, which a notification
// names and quotes (NFR-01); cache keeps the answers by scope.
func canRead(ctx context.Context, q sqlite.Querier, person people.Person, kind, id string, cache map[string]bool) (bool, error) {
	query, scope := `SELECT project_id FROM issues WHERE id = ?`, access.ProjectScope
	switch kind {
	case SubjectIssue:
	case SubjectPage:
		query, scope = `SELECT space_id FROM pages WHERE id = ?`, access.SpaceScope
	default:
		return false, nil
	}
	var in string
	err := q.QueryRowContext(ctx, query, id).Scan(&in)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	key := kind + ":" + in
	if ok, seen := cache[key]; seen {
		return ok, nil
	}
	ok, err := access.Can(ctx, q, person, access.Read, scope(in))
	if errors.Is(err, access.ErrNotFound) {
		ok, err = false, nil
	}
	cache[key] = ok
	return ok, err
}
