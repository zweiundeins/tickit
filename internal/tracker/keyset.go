package tracker

import (
	"context"
	"fmt"
	"strings"

	"github.com/zweiundeins/lith/sqlite"
)

// The API's issue list (FR-151.4) pages by keyset rather than by number:
// a page starts after the values of the sort's terms of the last issue
// before it, which hold its key and number last, so a page neither
// repeats nor skips an issue when others change.

// sortTerm is one term of a sort's ORDER BY: an expression and its
// direction.
type sortTerm struct {
	expr string
	desc bool
}

// terms are the sort's ORDER BY terms as orderBy writes them, the exact
// key first and the key and number last.
func (s Sort) terms() []sortTerm {
	if !s.Valid() {
		s = DefaultSort
	}
	out := []sortTerm{{"(i.id IN (SELECT issue_id FROM issue_keys WHERE key = ?17))", true}}
	for _, c := range sortColumns[s.By] {
		if e, ok := strings.CutPrefix(c, "!"); ok {
			out = append(out, sortTerm{"(" + e + ")", false})
			continue
		}
		out = append(out, sortTerm{c, s.Desc})
	}
	return append(out, sortTerm{"p.key", false}, sortTerm{"i.number", false})
}

// after is the condition that a row sorts after the values of the terms,
// whose parameters start at ?from. Equality is IS, so that a term that
// is NULL in both (an issue without points among others without) ties.
func after(terms []sortTerm, from int) string {
	var b strings.Builder
	for i, t := range terms {
		op := ">"
		if t.desc {
			op = "<"
		}
		if i > 0 {
			b.WriteString(" OR (")
			fmt.Fprintf(&b, "%s IS ?%d AND (", terms[i-1].expr, from+i-1)
		}
		fmt.Fprintf(&b, "%s %s ?%d", t.expr, op, from+i)
	}
	for range len(terms) - 1 {
		b.WriteString("))")
	}
	return "(" + b.String() + ")"
}

// SearchAfter returns up to limit issues of a query in its order (Page
// is ignored), starting after the issue whose sort values are cursor (as
// an earlier call returned them, nil for the first page), and the sort
// values of each issue returned, a cursor of the page after it.
func SearchAfter(ctx context.Context, q sqlite.Querier, query Query, cursor []any, limit int) ([]Issue, [][]any, error) {
	f := query.Filter.Normalize(query.Me)
	args := filterArgs(query.Readable, f)
	terms := query.Sort.terms()
	if cursor != nil && len(cursor) != len(terms) {
		return nil, nil, fmt.Errorf("tracker: a cursor of %d values for %d terms", len(cursor), len(terms))
	}
	from, where := issueFrom, filterWhere
	if len(f.Assignees) > 0 {
		idx, err := readIssueIndexes(ctx, q)
		if err != nil {
			return nil, nil, err
		}
		from, where = fromByAssignee(idx), filterWhere+byAssignee
	}
	if query.Sort.By == SortAssignee || query.Sort.By == SortReporter {
		from += ` LEFT JOIN people pa ON pa.id = i.assignee LEFT JOIN people pr ON pr.id = i.reporter`
	}
	cols := make([]string, len(terms))
	for i, t := range terms {
		cols[i] = t.expr
	}
	next := filterNext
	if cursor != nil {
		where += " AND " + after(terms, next)
		args = append(args, cursor...)
		next += len(cursor)
	}
	text := `SELECT ` + issueColumns + `, ` + strings.Join(cols, ", ") + from + where + query.Sort.orderBy() + fmt.Sprintf(` LIMIT ?%d`, next)
	rows, err := q.QueryContext(sqlite.Uncached(ctx), text, append(args, limit)...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var out []Issue
	var cursors [][]any
	for rows.Next() {
		vals := make([]any, len(terms))
		ptrs := make([]any, len(terms))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		i, err := scanIssue(scanFunc(func(dest ...any) error { return rows.Scan(append(dest, ptrs...)...) }))
		if err != nil {
			return nil, nil, err
		}
		for k, v := range vals {
			if b, ok := v.([]byte); ok {
				vals[k] = string(b)
			}
		}
		out = append(out, i)
		cursors = append(cursors, vals)
	}
	return out, cursors, rows.Err()
}

// CursorLen is how many values a cursor of SearchAfter holds for s.
func (s Sort) CursorLen() int { return len(s.terms()) }
