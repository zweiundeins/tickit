package wiki

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/zweiundeins/lith/sqlite"
	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/demo/words"
	"github.com/zweiundeins/tickit/internal/editing"
	"github.com/zweiundeins/tickit/internal/tabs"
)

// A space's own templates (FR-92.1): its Admin saves a page's document
// under a name, renames and deletes them; creating a page in the space
// offers them after the seeded ones. Rows of space_templates, which the
// commands write; they touch TemplatesTopic.

// Template limits.
const (
	MaxTemplateName = 100
	MaxTemplates    = 50 // a space's own
)

// TemplatesTopic is touched by every change to a space's own templates.
func TemplatesTopic(space string) string { return "templates:" + space }

// SpaceTemplate is one of a space's own templates.
type SpaceTemplate struct {
	ID, Space, Name string
	CreatedBy       string
	CreatedAt       time.Time
}

// SpaceTemplates lists a space's own templates by name.
func SpaceTemplates(ctx context.Context, q sqlite.Querier, space string) ([]SpaceTemplate, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, space_id, name, created_by, created_at FROM space_templates WHERE space_id = ? ORDER BY name COLLATE NOCASE, id`, space)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SpaceTemplate
	for rows.Next() {
		var t SpaceTemplate
		var at int64
		if err := rows.Scan(&t.ID, &t.Space, &t.Name, &t.CreatedBy, &at); err != nil {
			return nil, err
		}
		t.CreatedAt = time.UnixMilli(at)
		out = append(out, t)
	}
	return out, rows.Err()
}

// SpaceTemplateDoc is the document of a space's template, which must be
// the space's: a template of another space is not found.
func SpaceTemplateDoc(ctx context.Context, q sqlite.Querier, space, id string) (name string, doc json.RawMessage, err error) {
	var d string
	err = q.QueryRowContext(ctx, `SELECT name, doc FROM space_templates WHERE id = ? AND space_id = ?`, id, space).Scan(&name, &d)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, notFound("template", id)
	}
	return name, json.RawMessage(d), err
}

// templateName checks a template's name.
func templateName(s string) (string, error) {
	name, ok := text(s, 1, MaxTemplateName)
	switch {
	case !ok:
		return "", tabs.Refuse("name", "A template's name has 1 to 100 characters.")
	case words.Blocked(name):
		return "", tabs.Refuse("name", words.Refusal)
	}
	return name, nil
}

// nameTaken refuses a name another template of the space has.
func nameTaken(tx *writer.Tx, space, name, except string) error {
	var one int
	err := tx.QueryRow(`SELECT 1 FROM space_templates WHERE space_id = ? AND name = ? COLLATE NOCASE AND id != ?`, space, name, except).Scan(&one)
	switch {
	case err == nil:
		return tabs.Refuse("name", fmt.Sprintf("A template named %q exists in this space.", name))
	case errors.Is(err, sql.ErrNoRows):
		return nil
	}
	return err
}

// SaveTemplate saves a page's document as it is now as a template of its
// space, named Name, or the page's title (FR-92.1): the space's Admin
// does. A template takes images of the library only, as every new page.
type SaveTemplate struct {
	By   tabs.By
	ID   string // optional
	Page string
	Name string
}

func (c SaveTemplate) Validate() error {
	if err := checkBy(c.By); err != nil {
		return err
	}
	if c.ID != "" && !ValidID(c.ID) {
		return errors.New("wiki: a malformed template id")
	}
	return nil
}

func (c SaveTemplate) Apply(tx *writer.Tx) error {
	p, err := pageState(tx, c.Page)
	if err != nil {
		return err
	}
	if err := require(tx, c.By, access.Configure, p.Space); err != nil {
		return err
	}
	if p.State != Current {
		return errGone
	}
	raw := c.Name
	if strings.TrimSpace(raw) == "" {
		raw = p.Title
	}
	name, err := templateName(raw)
	if err != nil {
		return err
	}
	if err := nameTaken(tx, p.Space, name, ""); err != nil {
		return err
	}
	var n int
	if err := tx.QueryRow(`SELECT count(*) FROM space_templates WHERE space_id = ?`, p.Space).Scan(&n); err != nil {
		return err
	}
	if n >= MaxTemplates {
		return tabs.Refuse("name", fmt.Sprintf("A space keeps at most %d templates: delete one first.", MaxTemplates))
	}
	h, err := HeadOf(tx.Context(), tx, c.Page)
	if err != nil {
		return err
	}
	if err := editing.LibraryRules.Check(nil, h.Doc); err != nil {
		return tabs.Refuse("name", "A template takes images of the library only: this page has an uploaded one.")
	}
	id := c.ID
	if id == "" {
		id = NewID()
	}
	if _, err := tx.Exec(`INSERT INTO space_templates (id, space_id, name, doc, created_by, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		id, p.Space, name, string(marshalDoc(h.Doc)), c.By.Actor.ID, at(c.By).UnixMilli()); err != nil {
		return err
	}
	tx.Touch(TemplatesTopic(p.Space))
	return nil
}

// templateSpace is the space of a template, whose Admin the actor must
// be.
func templateSpace(tx *writer.Tx, by tabs.By, id string) (string, error) {
	var space string
	err := tx.QueryRow(`SELECT space_id FROM space_templates WHERE id = ?`, id).Scan(&space)
	if errors.Is(err, sql.ErrNoRows) {
		return "", notFound("template", id)
	}
	if err != nil {
		return "", err
	}
	return space, require(tx, by, access.Configure, space)
}

// RenameTemplate renames a space's template (FR-92): its Admin does.
type RenameTemplate struct {
	By       tabs.By
	Template string
	Name     string
}

func (c RenameTemplate) Validate() error { return checkBy(c.By) }

func (c RenameTemplate) Apply(tx *writer.Tx) error {
	space, err := templateSpace(tx, c.By, c.Template)
	if err != nil {
		return err
	}
	name, err := templateName(c.Name)
	if err != nil {
		return err
	}
	if err := nameTaken(tx, space, name, c.Template); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE space_templates SET name = ? WHERE id = ?`, name, c.Template); err != nil {
		return err
	}
	tx.Touch(TemplatesTopic(space))
	return nil
}

// DeleteTemplate deletes a space's template (FR-92): its Admin does.
// Pages made from it keep their documents.
type DeleteTemplate struct {
	By       tabs.By
	Template string
}

func (c DeleteTemplate) Validate() error { return checkBy(c.By) }

func (c DeleteTemplate) Apply(tx *writer.Tx) error {
	space, err := templateSpace(tx, c.By, c.Template)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM space_templates WHERE id = ?`, c.Template); err != nil {
		return err
	}
	tx.Touch(TemplatesTopic(space))
	return nil
}
