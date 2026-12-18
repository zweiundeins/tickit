package tracker

import (
	"context"
	"database/sql"
	"errors"

	"github.com/zweiundeins/lith/sqlite"
	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/tabs"
)

// External references (FR-157.3): a name a client gives an issue, such as
// "ops-check:nats-server", unique in its project among the issues not
// deleted, so that it finds the issue again by it.

// refRule checks a new ref; holder is the key of another issue of the
// project that holds it already.
func refRule(ref, holder string) (string, error) {
	v, ok := NormalizeRef(ref)
	switch {
	case !ok:
		return "", tabs.Refuse(FieldRef, "A ref has 1 to 100 letters, digits and the characters : . _ / -.")
	case holder != "":
		return "", tabs.Refuse(FieldRef, holder+" holds the ref "+v+" already.")
	}
	return v, nil
}

// refHolder is the key of the issue of a project, other than self, that
// holds a ref and is not deleted; "" when none does or ref is empty.
func refHolder(tx *writer.Tx, project, ref, self string) (string, error) {
	v, ok := NormalizeRef(ref)
	if !ok {
		return "", nil
	}
	var key string
	err := tx.QueryRow(`SELECT key FROM issues WHERE project_id = ? AND ref = ? AND deleted_at IS NULL AND id != ?`, project, v, self).Scan(&key)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return key, err
}

// IssueByRef reads the issue of a project that holds a ref, not deleted;
// none answers access.ErrNotFound.
func IssueByRef(ctx context.Context, q sqlite.Querier, project, ref string) (Issue, error) {
	v, ok := NormalizeRef(ref)
	if !ok {
		return Issue{}, notFound("issue", ref)
	}
	i, err := scanIssue(q.QueryRowContext(ctx, `SELECT `+issueColumns+issueFrom+` WHERE i.project_id = ? AND i.ref = ? AND i.deleted_at IS NULL`, project, v))
	if errors.Is(err, sql.ErrNoRows) {
		return Issue{}, notFound("issue", ref)
	}
	return i, err
}
