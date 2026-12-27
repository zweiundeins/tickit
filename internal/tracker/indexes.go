package tracker

import (
	"context"
	"regexp"
	"strings"
	"sync"

	"github.com/zweiundeins/lith/sqlite"
)

// issueIndexes maps the indexes of issues by the name their migration gave
// them to the name they have now: a rebuild of tracker_issues to version N
// renames x to x__vN (lith events), and SQLite refuses INDEXED BY a
// missing index.
type issueIndexes map[string]string

var versioned = regexp.MustCompile(`__v[0-9]+$`)

func readIssueIndexes(ctx context.Context, q sqlite.Querier) (issueIndexes, error) {
	rows, err := q.QueryContext(ctx, `SELECT name FROM sqlite_schema WHERE type = 'index' AND tbl_name = 'issues'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := issueIndexes{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		m[versioned.ReplaceAllString(name, "")] = name
	}
	return m, rows.Err()
}

// hinted are the texts of hint, by base text and index name, so that
// each runs on its cached statement; a database has one name per index.
var hinted sync.Map

// hint has from read issues INDEXED BY the index named base, under its
// name now; from stays as it is when the database lacks the index.
func (m issueIndexes) hint(from, base string) string {
	name, ok := m[base]
	if !ok {
		return from
	}
	key := [2]string{from, name}
	if s, ok := hinted.Load(key); ok {
		return s.(string)
	}
	s := strings.Replace(from, "FROM issues i JOIN", `FROM issues i INDEXED BY "`+name+`" JOIN`, 1)
	hinted.Store(key, s)
	return s
}
