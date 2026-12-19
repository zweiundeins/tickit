package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/tabs"
	"github.com/zweiundeins/tickit/internal/tracker"
)

// CategoryService is the projects' categories (FR-159.4) and the change
// of a project's settings that sets one.
type CategoryService interface {
	Categories(ctx context.Context, c Caller) ([]Category, error)
	CreateCategory(ctx context.Context, c Caller, in NewCategory) (Category, error)
	// UpdateProject is PATCH /api/v1/projects/{key}: the settings'
	// Details and key (FR-07.5).
	UpdateProject(ctx context.Context, c Caller, key string, in ProjectPatch) (Project, error)
}

// Category is a category of projects; Projects counts those the token's
// person may read.
type Category struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Projects    int    `json:"projects"`
}

type NewCategory struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// ProjectPatch is a project's PATCH body: the fields of ProjectPatchFields
// it holds; null clears the category.
type ProjectPatch struct {
	Fields map[string]json.RawMessage
}

// ProjectPatchFields are the fields a project's PATCH changes.
var ProjectPatchFields = []string{"key", "name", "description", "repo", "category", "default_session"}

var _ CategoryService = (*Svc)(nil)

func (s *Svc) Categories(ctx context.Context, c Caller) ([]Category, error) {
	return view(ctx, s, func(tx *sql.Tx) ([]Category, error) {
		r, err := s.reader(ctx, tx, c)
		if err != nil {
			return nil, err
		}
		return categoriesOf(ctx, tx, r.readable, access.SiteCan(c.Token.Person, access.Administer))
	})
}

// categoriesOf are the categories that hold a readable project, as the
// projects page shows them (FR-159.3), or all of them for a site admin.
func categoriesOf(ctx context.Context, tx *sql.Tx, readable []string, all bool) ([]Category, error) {
	list, err := tracker.ProjectCategories(ctx, tx)
	if err != nil {
		return nil, err
	}
	ps, err := tracker.Projects(ctx, tx, readable)
	if err != nil {
		return nil, err
	}
	n := map[string]int{}
	for _, p := range ps {
		n[p.Category]++
	}
	out := []Category{}
	for _, c := range list {
		if n[c.ID] > 0 || all {
			out = append(out, Category{ID: c.ID, Name: c.Name, Description: c.Description, Projects: n[c.ID]})
		}
	}
	return out, nil
}

// CreateCategory is POST /api/v1/categories, a site admin's (FR-159.4).
func (s *Svc) CreateCategory(ctx context.Context, c Caller, in NewCategory) (Category, error) {
	if err := canWrite(c); err != nil {
		return Category{}, err
	}
	res, err := s.do(ctx, func(tx *writer.Tx) ([]byte, error) {
		cmd := tracker.CreateProjectCategory{By: callerBy(c), Name: in.Name, Description: in.Description}
		if err := cmd.Validate(); err != nil {
			return nil, err
		}
		return cmd.ApplyResult(tx)
	})
	if err != nil {
		return Category{}, err
	}
	var m map[string]string
	if err := json.Unmarshal(res, &m); err != nil {
		return Category{}, err
	}
	list, err := s.Categories(ctx, c)
	if err != nil {
		return Category{}, err
	}
	for _, cat := range list {
		if cat.ID == m["id"] {
			return cat, nil
		}
	}
	return Category{}, notFound("The category")
}

// UpdateProject changes the fields the patch gives as the settings'
// Details do, in one command with the Admin's right (FR-159.4).
func (s *Svc) UpdateProject(ctx context.Context, c Caller, key string, in ProjectPatch) (Project, error) {
	if err := canWrite(c); err != nil {
		return Project{}, err
	}
	var newKey, name, desc, repo, cat, session *string
	for k, raw := range in.Fields {
		null := string(raw) == "null"
		var v string
		if !null {
			if err := json.Unmarshal(raw, &v); err != nil {
				return Project{}, writeInvalid(k, "The "+k+" is a string.")
			}
		}
		switch k {
		case "key":
			newKey = &v
		case "name":
			name = &v
		case "description":
			desc = &v
		case "repo":
			repo = &v
		case "category":
			cat = &v
		case "default_session": // FR-157.8
			session = &v
		default:
			return Project{}, writeInvalid(k, "There is no field "+k+" to change.")
		}
		if null && k != "category" && k != "repo" && k != "default_session" {
			return Project{}, writeInvalid(k, "The "+k+" cannot be null.")
		}
	}
	var id string
	_, err := s.do(ctx, func(tx *writer.Tx) ([]byte, error) {
		p, err := tracker.ProjectByKey(tx.Context(), tx, key)
		if err != nil {
			return nil, err
		}
		id = p.ID
		if newKey != nil { // FR-07.5: in the same command as the other fields
			rekey := tracker.ChangeProjectKey{By: callerBy(c), Project: p.ID, Key: *newKey}
			if err := rekey.Validate(); err != nil {
				return nil, err
			}
			if err := rekey.Apply(tx); err != nil {
				return nil, err
			}
		}
		cmd := tracker.EditProject{By: callerBy(c), Project: p.ID, Name: name, Description: desc, Repo: repo, DefaultSession: session}
		if cat != nil {
			catID, err := categoryID(tx, *cat)
			if err != nil {
				if ok, rerr := access.Can(tx.Context(), tx, c.Token.Person, access.Read, access.ProjectScope(p.ID)); rerr != nil || !ok {
					return nil, errors.Join(rerr, access.ErrNotFound) // not a word of a project they may not read
				}
				return nil, err
			}
			cmd.Category = &catID
		}
		if err := cmd.Validate(); err != nil {
			return nil, err
		}
		return nil, cmd.Apply(tx)
	})
	if err != nil {
		var e *Error
		if errors.As(err, &e) && e.Status == http.StatusNotFound {
			return Project{}, notFound("The project " + key)
		}
		return Project{}, err
	}
	list, err := view(ctx, s, func(tx *sql.Tx) ([]Project, error) { return projectsOf(ctx, tx, []string{id}) })
	switch {
	case err != nil:
		return Project{}, err
	case len(list) != 1:
		return Project{}, notFound("The project " + key)
	}
	return list[0], nil
}

// categoryID resolves a category by id or name inside a command, "" for
// none; one that does not exist is refused on category.
func categoryID(tx *writer.Tx, ref string) (string, error) {
	if ref == "" {
		return "", nil
	}
	c, err := tracker.ProjectCategoryByRef(tx.Context(), tx, ref)
	if errors.Is(err, access.ErrNotFound) {
		return "", tabs.Refuse("category", "That category does not exist.")
	}
	return c.ID, err
}
