package wiki

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/zweiundeins/lith/sqlite"
	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tabs"
)

// SetSpaceMember gives a person a role in a space, or changes it
// (FR-77.1, as FR-05.1 for projects): the space's Admins do. The last
// Admin keeps the role.
type SetSpaceMember struct {
	By     tabs.By
	Space  string
	Person string
	Role   access.Role
}

func (c SetSpaceMember) Validate() error {
	if err := checkBy(c.By); err != nil {
		return err
	}
	if !ValidID(c.Space) || !people.ValidID(c.Person) || !c.Role.Valid() {
		return errors.New("wiki: a malformed membership")
	}
	return nil
}

func (c SetSpaceMember) Apply(tx *writer.Tx) error {
	if _, err := spaceState(tx, c.Space); err != nil {
		return err
	}
	if err := require(tx, c.By, access.ManageMembers, c.Space); err != nil {
		return err
	}
	p, err := people.Get(tx.Context(), tx, c.Person)
	if err != nil {
		return err
	}
	if p.Kind == people.Deleted || p.Kind == people.Seed {
		return tabs.Refuse("person", "Only guests and accounts can be members.")
	}
	return access.SetMember(tx, access.SpaceScope(c.Space), c.Person, c.Role, c.By.Actor.ID, at(c.By))
}

// RemoveSpaceMember ends a person's membership of a space (FR-77.1). In an
// open space they keep a Member's rights, as everyone does (Q14).
type RemoveSpaceMember struct {
	By     tabs.By
	Space  string
	Person string
}

func (c RemoveSpaceMember) Validate() error {
	if err := checkBy(c.By); err != nil {
		return err
	}
	if !ValidID(c.Space) || !people.ValidID(c.Person) {
		return errors.New("wiki: a malformed membership")
	}
	return nil
}

func (c RemoveSpaceMember) Apply(tx *writer.Tx) error {
	if _, err := spaceState(tx, c.Space); err != nil {
		return err
	}
	if err := require(tx, c.By, access.ManageMembers, c.Space); err != nil {
		return err
	}
	return access.RemoveMember(tx, access.SpaceScope(c.Space), c.Person)
}

// Member is a person's membership of a space.
type Member struct {
	Person  string
	Role    access.Role
	AddedAt time.Time
}

// Members lists a space's members: Admins first, then by when they were
// added.
func Members(ctx context.Context, q sqlite.Querier, space string) ([]Member, error) {
	rows, err := q.QueryContext(ctx, `SELECT person_id, role, added_at FROM memberships WHERE scope_kind = 'space' AND scope_id = ?
		ORDER BY CASE role WHEN 'admin' THEN 0 WHEN 'member' THEN 1 ELSE 2 END, added_at, person_id`, space)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Member
	for rows.Next() {
		var m Member
		var added int64
		if err := rows.Scan(&m.Person, &m.Role, &added); err != nil {
			return nil, err
		}
		m.AddedAt = time.Unix(added, 0)
		out = append(out, m)
	}
	return out, rows.Err()
}

// MemberCandidates are whom a space's members picker offers: its members
// and the guests and accounts who created or edited its pages.
func MemberCandidates(ctx context.Context, q sqlite.Querier, space string) ([]people.Person, error) {
	rows, err := q.QueryContext(ctx, `SELECT person_id FROM memberships WHERE scope_kind = 'space' AND scope_id = ?1
		UNION SELECT created_by FROM pages WHERE space_id = ?1
		UNION SELECT edited_by FROM pages WHERE space_id = ?1`, space)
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
	var out []people.Person
	for _, id := range ids {
		p := found[id]
		if (p.Kind == people.Guest || p.Kind == people.Account) && !p.Inactive {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(a, b people.Person) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out, nil
}
