package tracker

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/zweiundeins/lith/events"
	"github.com/zweiundeins/lith/sqlite"
	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/demo/words"
	"github.com/zweiundeins/tickit/internal/tabs"
)

// Project categories (FR-159): a site admin's rows of project_categories,
// which the commands write. A project's category is a field of its
// stream (ProjectCreated, ProjectEdited); deleting a category clears it
// on each of its projects' streams in the same command.

// Category limits.
const (
	MaxCategoryName        = 50
	MaxCategoryDescription = 500
)

// CategoriesTopic is touched by every change to the categories; the
// commands touch ProjectsTopic too, since the list of projects groups by
// them.
const CategoriesTopic = "categories"

// ProjectCategory is a category of projects.
type ProjectCategory struct {
	ID, Name, Description string
	Projects              int // projects in it, archived ones included
	CreatedAt             time.Time
}

// ProjectCategories lists the categories by name.
func ProjectCategories(ctx context.Context, q sqlite.Querier) ([]ProjectCategory, error) {
	rows, err := q.QueryContext(ctx, `SELECT c.id, c.name, c.description, c.created_at,
		(SELECT count(*) FROM projects p WHERE p.category = c.id)
		FROM project_categories c ORDER BY c.name COLLATE NOCASE, c.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ProjectCategory
	for rows.Next() {
		var c ProjectCategory
		var at int64
		if err := rows.Scan(&c.ID, &c.Name, &c.Description, &at, &c.Projects); err != nil {
			return nil, err
		}
		c.CreatedAt = fromMillis(at)
		out = append(out, c)
	}
	return out, rows.Err()
}

// ProjectCategoryByRef finds a category by its id, or by its name
// without regard to case; another answers access.ErrNotFound.
func ProjectCategoryByRef(ctx context.Context, q sqlite.Querier, ref string) (ProjectCategory, error) {
	ref = strings.TrimSpace(ref)
	list, err := ProjectCategories(ctx, q)
	if err != nil {
		return ProjectCategory{}, err
	}
	for _, c := range list {
		if c.ID == ref || strings.EqualFold(c.Name, ref) {
			return c, nil
		}
	}
	return ProjectCategory{}, notFound("category", ref)
}

// categoryText checks a category's name and description.
func categoryText(name, desc string) (string, string, error) {
	n, ok := text(name, 1, MaxCategoryName)
	switch {
	case !ok:
		return "", "", tabs.Refuse("name", "A category's name has 1 to 50 characters.")
	case words.Blocked(n):
		return "", "", tabs.Refuse("name", words.Refusal)
	}
	d, ok := longText(desc, MaxCategoryDescription)
	if !ok {
		return "", "", tabs.Refuse("description", "A category's description has at most 500 characters.")
	}
	return n, d, nil
}

// categoryTaken refuses a name another category has, in any case.
func categoryTaken(tx *writer.Tx, name, except string) error {
	rows, err := tx.Query(`SELECT id, name FROM project_categories`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, other string
		if err := rows.Scan(&id, &other); err != nil {
			return err
		}
		if id != except && strings.EqualFold(other, name) {
			return tabs.Refuse("name", fmt.Sprintf("A category named %q exists.", other))
		}
	}
	return rows.Err()
}

// categoryExists reports whether a category with the id exists.
func categoryExists(tx *writer.Tx, id string) (bool, error) {
	var one int
	err := tx.QueryRow(`SELECT 1 FROM project_categories WHERE id = ?`, id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func touchCategories(tx *writer.Tx) { tx.Touch(CategoriesTopic, ProjectsTopic) }

// CreateProjectCategory adds a category (FR-159.1): a site admin does.
// Its result is the category's id as JSON: {"id": "..."}.
type CreateProjectCategory struct {
	By          tabs.By
	ID          string // optional
	Name        string
	Description string
}

func (c CreateProjectCategory) Validate() error {
	if err := checkBy(c.By); err != nil {
		return err
	}
	if c.ID != "" && !ValidID(c.ID) {
		return errors.New("tracker: a malformed category id")
	}
	return nil
}

func (c CreateProjectCategory) Apply(tx *writer.Tx) error {
	_, err := c.ApplyResult(tx)
	return err
}

func (c CreateProjectCategory) ApplyResult(tx *writer.Tx) ([]byte, error) {
	if err := access.Require(tx, c.By.Actor, access.Administer, access.Scope{}); err != nil {
		return nil, err
	}
	name, desc, err := categoryText(c.Name, c.Description)
	if err != nil {
		return nil, err
	}
	if err := categoryTaken(tx, name, ""); err != nil {
		return nil, err
	}
	id := c.ID
	if id == "" {
		id = NewID()
	}
	if _, err := tx.Exec(`INSERT INTO project_categories (id, name, description, created_by, created_at) VALUES (?, ?, ?, ?, ?)`,
		id, name, desc, c.By.Actor.ID, at(c.By).UnixMilli()); err != nil {
		return nil, err
	}
	touchCategories(tx)
	return json.Marshal(map[string]string{"id": id})
}

// EditProjectCategory renames a category or changes its description,
// those that are set (FR-159.1).
type EditProjectCategory struct {
	By          tabs.By
	Category    string
	Name        *string
	Description *string
}

func (c EditProjectCategory) Validate() error { return checkBy(c.By) }

func (c EditProjectCategory) Apply(tx *writer.Tx) error {
	if err := access.Require(tx, c.By.Actor, access.Administer, access.Scope{}); err != nil {
		return err
	}
	var name, desc string
	err := tx.QueryRow(`SELECT name, description FROM project_categories WHERE id = ?`, c.Category).Scan(&name, &desc)
	if errors.Is(err, sql.ErrNoRows) {
		return notFound("category", c.Category)
	}
	if err != nil {
		return err
	}
	if c.Name != nil {
		name = *c.Name
	}
	if c.Description != nil {
		desc = *c.Description
	}
	name, desc, err = categoryText(name, desc)
	if err != nil {
		return err
	}
	if err := categoryTaken(tx, name, c.Category); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE project_categories SET name = ?, description = ? WHERE id = ?`, name, desc, c.Category); err != nil {
		return err
	}
	touchCategories(tx)
	return nil
}

// DeleteProjectCategory deletes a category (FR-159.1): its projects are
// uncategorised, each by a change on its stream.
type DeleteProjectCategory struct {
	By       tabs.By
	Category string
}

func (c DeleteProjectCategory) Validate() error { return checkBy(c.By) }

var uncategorise = projectDecider(func(category string, s ProjectState) ([]ProjectEvent, error) {
	if !s.Exists || s.Category != category {
		return nil, nil
	}
	none := ""
	return []ProjectEvent{ProjectEdited{Category: &none}}, nil
})

func (c DeleteProjectCategory) Apply(tx *writer.Tx) error {
	if err := access.Require(tx, c.By.Actor, access.Administer, access.Scope{}); err != nil {
		return err
	}
	ok, err := categoryExists(tx, c.Category)
	switch {
	case err != nil:
		return err
	case !ok:
		return notFound("category", c.Category)
	}
	ids, err := issueIDs(tx, `SELECT id FROM projects WHERE category = ? ORDER BY id`, c.Category)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := events.Execute(Store(), tx, uncategorise, ProjectStream.ID(id), events.Any, c.Category, meta(c.By)); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM project_categories WHERE id = ?`, c.Category); err != nil {
		return err
	}
	touchCategories(tx)
	return nil
}

// projectCategory checks a project's category inside a command: empty,
// or the id of one that exists.
func projectCategory(tx *writer.Tx, id string) error {
	if id == "" {
		return nil
	}
	ok, err := categoryExists(tx, id)
	if err != nil {
		return err
	}
	if !ok {
		return tabs.Refuse("category", "That category does not exist.")
	}
	return nil
}
