package tracker

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"slices"

	"github.com/zweiundeins/lith/sqlite"
	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tabs"
)

// Saved filters (FR-56) are relational rows, written by these commands:
// in the demo everyone sees every one, and their owners rename and
// delete them.

// SavedFilter is a saved filter as the Filters menu lists it.
type SavedFilter struct {
	ID      string
	Owner   string
	Name    string
	Filter  Filter
	Sort    Sort
	Stars   int
	Starred bool // by the person who asked
}

// SaveFilter saves a filter and a sort under a name. Its result is the
// saved filter's id as JSON: {"id": "..."}.
type SaveFilter struct {
	By     tabs.By
	ID     string // optional
	Name   string
	Filter Filter
	Sort   Sort
}

func (c SaveFilter) Validate() error {
	if c.ID != "" && !ValidID(c.ID) {
		return errors.New("tracker: a malformed filter id")
	}
	return checkBy(c.By)
}

func (c SaveFilter) Apply(tx *writer.Tx) error {
	_, err := c.ApplyResult(tx)
	return err
}

func filterName(name string) (string, error) {
	n, ok := text(name, 1, MaxFilterName)
	if !ok {
		return "", tabs.Refuse("name", "A filter's name has 1 to 60 characters.")
	}
	return n, nil
}

func (c SaveFilter) ApplyResult(tx *writer.Tx) ([]byte, error) {
	name, err := filterName(c.Name)
	if err != nil {
		return nil, err
	}
	if c.ID == "" {
		c.ID = NewID()
	}
	v := c.Filter.Normalize("").Values()
	for k, x := range c.Sort.Values() {
		v[k] = x
	}
	query := v.Encode()
	if len(query) > MaxFilterQuery {
		return nil, tabs.Refuse("name", "This filter is too long to save.")
	}
	var n int
	if err := tx.QueryRow(`SELECT count(*) FROM saved_filters WHERE owner = ? AND id != ?`, c.By.Actor.ID, c.ID).Scan(&n); err != nil {
		return nil, err
	}
	if n >= MaxSavedFilters {
		return nil, tabs.Refuse("name", "You have 50 saved filters, the most there can be. Delete one first.")
	}
	when := at(c.By).UnixMilli()
	if _, err := tx.Exec(`INSERT INTO saved_filters (id, owner, name, query, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO NOTHING`, c.ID, c.By.Actor.ID, name, query, when, when); err != nil {
		return nil, err
	}
	tx.Touch(FiltersTopic)
	return json.Marshal(map[string]string{"id": c.ID})
}

// ownFilter refuses a change to a saved filter by anyone but its owner.
func ownFilter(tx *writer.Tx, by tabs.By, id string) error {
	var owner string
	err := tx.QueryRow(`SELECT owner FROM saved_filters WHERE id = ?`, id).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) {
		return notFound("filter", id)
	}
	if err != nil {
		return err
	}
	if owner != by.Actor.ID && by.Actor.Role != people.Admin {
		return &denial{writer.Refusal{Msg: "Only its owner can change this filter."}}
	}
	return nil
}

// denial is a refusal for want of a right: the action answers 403.
type denial struct{ writer.Refusal }

func (d *denial) Error() string { return d.Msg }
func (d *denial) Unwrap() error { return &d.Refusal }
func (d *denial) Denied() bool  { return true }

// RenameFilter renames a saved filter: its owner does (FR-56.3).
type RenameFilter struct {
	By     tabs.By
	Filter string
	Name   string
}

func (c RenameFilter) Validate() error { return checkBy(c.By) }

func (c RenameFilter) Apply(tx *writer.Tx) error {
	if err := ownFilter(tx, c.By, c.Filter); err != nil {
		return err
	}
	name, err := filterName(c.Name)
	if err != nil {
		return err
	}
	res, err := tx.Exec(`UPDATE saved_filters SET name = ?, updated_at = ? WHERE id = ? AND name != ?`, name, at(c.By).UnixMilli(), c.Filter, name)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		tx.Touch(FiltersTopic)
	}
	return nil
}

// DeleteFilter deletes a saved filter: its owner does.
type DeleteFilter struct {
	By     tabs.By
	Filter string
}

func (c DeleteFilter) Validate() error { return checkBy(c.By) }

func (c DeleteFilter) Apply(tx *writer.Tx) error {
	if err := ownFilter(tx, c.By, c.Filter); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM saved_filter_stars WHERE filter_id = ?`, c.Filter); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM saved_filters WHERE id = ?`, c.Filter); err != nil {
		return err
	}
	tx.Touch(FiltersTopic)
	return nil
}

// StarFilter stars a saved filter for the actor, or takes the star off.
type StarFilter struct {
	By     tabs.By
	Filter string
	Star   bool
}

func (c StarFilter) Validate() error { return checkBy(c.By) }

func (c StarFilter) Apply(tx *writer.Tx) error {
	var one int
	if err := tx.QueryRow(`SELECT 1 FROM saved_filters WHERE id = ?`, c.Filter).Scan(&one); errors.Is(err, sql.ErrNoRows) {
		return notFound("filter", c.Filter)
	} else if err != nil {
		return err
	}
	q := `DELETE FROM saved_filter_stars WHERE filter_id = ? AND person_id = ?`
	if c.Star {
		q = `INSERT INTO saved_filter_stars (filter_id, person_id) VALUES (?, ?) ON CONFLICT DO NOTHING`
	}
	res, err := tx.Exec(q, c.Filter, c.By.Actor.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		tx.Touch(FiltersTopic)
	}
	return nil
}

// savedFiltersQuery reads the saved filters in the order of
// saved_filters_name (migration 103); SavedFilters puts the starred first.
const savedFiltersQuery = `SELECT f.id, f.owner, f.name, f.query,
		(SELECT count(*) FROM saved_filter_stars s WHERE s.filter_id = f.id),
		EXISTS (SELECT 1 FROM saved_filter_stars s WHERE s.filter_id = f.id AND s.person_id = ?)
		FROM saved_filters f ORDER BY f.name COLLATE NOCASE, f.id`

// SavedFilters lists every saved filter, the ones person starred first,
// then by name.
func SavedFilters(ctx context.Context, q sqlite.Querier, person string) ([]SavedFilter, error) {
	out, err := savedFilters(ctx, q, savedFiltersQuery, person)
	slices.SortStableFunc(out, func(a, b SavedFilter) int {
		switch {
		case a.Starred == b.Starred:
			return 0
		case a.Starred:
			return -1
		}
		return 1
	})
	return out, err
}

// StarredFilters lists the first limit saved filters person starred, by
// name, reading no others.
func StarredFilters(ctx context.Context, q sqlite.Querier, person string, limit int) ([]SavedFilter, error) {
	return savedFilters(ctx, q, `SELECT f.id, f.owner, f.name, f.query,
		(SELECT count(*) FROM saved_filter_stars s WHERE s.filter_id = f.id), 1
		FROM saved_filter_stars m JOIN saved_filters f ON f.id = m.filter_id
		WHERE m.person_id = ? ORDER BY f.name COLLATE NOCASE, f.id LIMIT ?`, person, limit)
}

func savedFilters(ctx context.Context, q sqlite.Querier, query string, args ...any) ([]SavedFilter, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SavedFilter
	for rows.Next() {
		var f SavedFilter
		var query string
		if err := rows.Scan(&f.ID, &f.Owner, &f.Name, &query, &f.Stars, &f.Starred); err != nil {
			return nil, err
		}
		v, _ := url.ParseQuery(query)
		f.Filter, f.Sort = ParseFilter(v), ParseSort(v)
		out = append(out, f)
	}
	return out, rows.Err()
}

// SavedFilterByID is one saved filter, access.ErrNotFound for none.
func SavedFilterByID(ctx context.Context, q sqlite.Querier, id string) (SavedFilter, error) {
	var f SavedFilter
	var query string
	err := q.QueryRowContext(ctx, `SELECT id, owner, name, query FROM saved_filters WHERE id = ?`, id).Scan(&f.ID, &f.Owner, &f.Name, &query)
	if errors.Is(err, sql.ErrNoRows) {
		return f, notFound("filter", id)
	}
	if err != nil {
		return f, err
	}
	v, _ := url.ParseQuery(query)
	f.Filter, f.Sort = ParseFilter(v), ParseSort(v)
	return f, nil
}

// BoardPart is what a saved filter adds to a board's quick filter
// (FR-56.2): its statuses, categories, priorities, reporters, components,
// parents and dates. Its assignees, types, labels and text are the quick filter's
// own, which the board's Filters menu sets from it; its projects and
// sprints are the board's.
func (f Filter) BoardPart() Filter {
	return Filter{Statuses: f.Statuses, Categories: f.Categories, Priorities: f.Priorities, Reporters: f.Reporters, Components: f.Components, Parents: f.Parents,
		DueFrom: f.DueFrom, DueTo: f.DueTo, CreatedFrom: f.CreatedFrom, CreatedTo: f.CreatedTo, ResolvedFrom: f.ResolvedFrom, ResolvedTo: f.ResolvedTo}
}

// With is f with the fields that o sets and f does not: a quick filter
// with a saved filter's BoardPart, whose fields it never sets.
func (f Filter) With(o Filter) Filter {
	pick := func(a, b []string) []string {
		if len(a) > 0 {
			return a
		}
		return b
	}
	str := func(a, b string) string {
		if a != "" {
			return a
		}
		return b
	}
	n := f
	n.Statuses, n.Reporters, n.Components = pick(f.Statuses, o.Statuses), pick(f.Reporters, o.Reporters), pick(f.Components, o.Components)
	n.Parents = pick(f.Parents, o.Parents)
	if len(n.Categories) == 0 {
		n.Categories = o.Categories
	}
	if len(n.Priorities) == 0 {
		n.Priorities = o.Priorities
	}
	n.DueFrom, n.DueTo = str(f.DueFrom, o.DueFrom), str(f.DueTo, o.DueTo)
	n.CreatedFrom, n.CreatedTo = str(f.CreatedFrom, o.CreatedFrom), str(f.CreatedTo, o.CreatedTo)
	n.ResolvedFrom, n.ResolvedTo = str(f.ResolvedFrom, o.ResolvedFrom), str(f.ResolvedTo, o.ResolvedTo)
	return n
}

// An erased account's saved filters, their stars and its own stars go
// with it (NFR-27.1), and so do its typing indicators.
func init() {
	people.RegisterEraser(func(tx *writer.Tx, person string) error {
		for _, q := range []string{
			`DELETE FROM saved_filter_stars WHERE person_id = ?1 OR filter_id IN (SELECT id FROM saved_filters WHERE owner = ?1)`,
			`DELETE FROM saved_filters WHERE owner = ?1`,
			`DELETE FROM issue_typing WHERE person_id = ?1`,
		} {
			if _, err := tx.Exec(q, person); err != nil {
				return err
			}
		}
		tx.Touch(FiltersTopic)
		return nil
	})
}
