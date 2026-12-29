package tracker

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/zweiundeins/lith/events"
	"github.com/zweiundeins/lith/sqlite"
	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/demo/words"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tabs"
)

// ProjectKeyChanged gives a project a new key (FR-07); its issues take it
// in KeyChanged events of their own, in the same command.
type ProjectKeyChanged struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// KeyChanged gives an issue its project's new key with the same number
// (FR-07.1); the old key keeps resolving.
type KeyChanged struct {
	From string `json:"from"`
	To   string `json:"to"`
}

func (ProjectKeyChanged) projectEvent() {}
func (KeyChanged) issueEvent()          {}

var (
	ProjectKeyChangedType = defineProject[ProjectKeyChanged]("project.key_changed")
	KeyChangedType        = defineIssue[KeyChanged]("issue.key_changed")
)

// MaxOldKeys is how many keys a project may have had before its key now
// (FR-07.1); taking one back adds none.
const MaxOldKeys = 10

// MaxKeyChanges is how often a project's key changes in a day but by a
// site admin (FR-07.1): each change writes an event on every issue of the
// project, and taking an old key back adds no old key.
const MaxKeyChanges = 3

// FieldKey is an issue's key, as its history names a key change.
const FieldKey = "key"

// ChangeProjectKey changes a project's key (FR-07): the project's Admin
// or a site admin runs it. Every issue of the project takes the new key
// with its number, the old keys stay the project's and keep resolving
// (issue_keys holds each issue's key under every key of its project).
// Its result is {"key": "NEW"}.
type ChangeProjectKey struct {
	By      tabs.By
	Project string
	Key     string
}

func (c ChangeProjectKey) Validate() error { return checkBy(c.By) }

func (c ChangeProjectKey) Apply(tx *writer.Tx) error {
	_, err := c.ApplyResult(tx)
	return err
}

var rekeyProject = projectDecider(func(c ProjectKeyChanged, s ProjectState) ([]ProjectEvent, error) {
	if !s.Exists {
		return nil, errNoProject
	}
	if s.Key == c.To {
		return nil, nil
	}
	return []ProjectEvent{ProjectKeyChanged{From: s.Key, To: c.To}}, nil
})

// rekeyIssue is an issue's part of a key change: its project's new key.
type rekeyIssue struct{ Project, Key string }

var rekeyIssueDecider = issueDecider(func(c rekeyIssue, s IssueState) ([]IssueEvent, error) {
	if !s.Exists || s.Project != c.Project {
		return nil, nil
	}
	to := IssueKey(c.Key, s.Number)
	if to == s.Key {
		return nil, nil
	}
	return []IssueEvent{KeyChanged{From: s.Key, To: to}}, nil
})

func (c ChangeProjectKey) ApplyResult(tx *writer.Tx) ([]byte, error) {
	p, err := projectState(tx, c.Project)
	if err != nil {
		return nil, err
	}
	if err := require(tx, c.By, access.Configure, c.Project); err != nil {
		return nil, err
	}
	key, ok := NormalizeKey(c.Key)
	if !ok {
		return nil, tabs.Refuse("key", "A key has 2 to 6 letters A to Z.")
	}
	if words.Blocked(key) {
		return nil, tabs.Refuse("key", words.Refusal)
	}
	result, _ := json.Marshal(map[string]string{"key": key})
	if key == p.Key {
		return result, nil
	}
	old, err := access.OldKeys(tx.Context(), tx, access.ProjectScope(c.Project))
	if err != nil {
		return nil, err
	}
	if len(old) >= MaxOldKeys && !slices.Contains(old, key) {
		return nil, tabs.Refuse("key", fmt.Sprintf("This project has had %d keys before; take one of them back.", MaxOldKeys))
	}
	if c.By.Actor.Kind != people.Seed && !access.SiteCan(c.By.Actor, access.Administer) {
		var n int
		err := tx.QueryRow(`SELECT count(*) FROM lith_events WHERE stream = ? AND stream_id = ? AND type = ? AND at > ?`,
			ProjectStream.Kind(), c.Project, ProjectKeyChangedType.Name(), at(c.By).Add(-24*time.Hour).UnixMilli()).Scan(&n)
		if err != nil {
			return nil, err
		}
		if n >= MaxKeyChanges {
			return nil, tabs.Refuse("key", fmt.Sprintf("This project's key changed %d times in the last day. Try again tomorrow.", MaxKeyChanges))
		}
	}
	if _, err := access.RekeyScope(tx, access.ProjectScope(c.Project), key); err != nil {
		return nil, err
	}
	m := meta(c.By)
	if err := events.Execute(Store(), tx, rekeyProject, ProjectStream.ID(c.Project), events.Exactly(p.Version), ProjectKeyChanged{To: key}, m); err != nil {
		return nil, err
	}
	// Every number the project gave, moved issues' too, under the new key.
	if _, err := tx.Exec(`INSERT INTO issue_keys (key, project_id, number, issue_id)
		SELECT ?1 || '-' || number, project_id, number, min(issue_id) FROM issue_keys WHERE project_id = ?2 GROUP BY number
		ON CONFLICT (key) DO NOTHING`, key, c.Project); err != nil {
		return nil, err
	}
	ids, err := issueIDs(tx, `SELECT id FROM issues WHERE project_id = ? ORDER BY number`, c.Project)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if err := events.Execute(Store(), tx, rekeyIssueDecider, IssueStream.ID(id), events.Any, rekeyIssue{Project: c.Project, Key: key}, m); err != nil {
			return nil, err
		}
	}
	tx.Touch(IssuesTopic)
	return result, nil
}

// oldKeyRows records a new issue's key under the project's old keys too
// (FR-07.2), so that OLD-n names it as NEW-n does.
func oldKeyRows(tx *writer.Tx, project string, number int64, issue string) error {
	_, err := tx.Exec(`INSERT INTO issue_keys (key, project_id, number, issue_id)
		SELECT key || '-' || ?2, ?1, ?2, ?3 FROM scope_keys WHERE kind = 'project' AND scope_id = ?1
		ON CONFLICT (key) DO NOTHING`, project, number, issue)
	return err
}

// ProjectKeys are a project's key and the keys it had before (FR-07.2).
func ProjectKeys(ctx context.Context, q sqlite.Querier, p Project) ([]string, error) {
	old, err := access.OldKeys(ctx, q, access.ProjectScope(p.ID))
	return append([]string{p.Key}, old...), err
}

// IssueCount is how many issues of a project are not deleted, as a key
// change's confirmation names them; deleted ones, which nobody sees, take
// the new key too.
func IssueCount(ctx context.Context, q sqlite.Querier, project string) (int, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT count(*) FROM issues WHERE project_id = ? AND deleted_at IS NULL`, project).Scan(&n)
	return n, err
}

// KeysNow gives each key of a project among readable that had it before
// its key now (FR-07.1), so a filter or a search of an old key shows the
// project under its key now; other keys stay as they are.
func KeysNow(ctx context.Context, q sqlite.Querier, readable, keys []string) ([]string, error) {
	var out []string
	for _, k := range keys {
		var now string
		err := q.QueryRowContext(ctx, `SELECT p.key FROM scope_keys k JOIN projects p ON p.id = k.scope_id
			WHERE k.kind = 'project' AND k.key = ? AND p.id IN (SELECT value FROM json_each(?))`, k, jsonList(readable)).Scan(&now)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			now = k
		case err != nil:
			return nil, err
		}
		if !slices.Contains(out, now) {
			out = append(out, now)
		}
	}
	return out, nil
}
