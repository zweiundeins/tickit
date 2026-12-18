package demo

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/zweiundeins/lith/sqlite"
	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/people"
)

// Only a demo's database is seeded over or reset (DM-13): demo_state.demo
// says whether a database is one. Seed sets it in its first command,
// Mark sets or clears it on purpose, and Wipe keeps it and refuses a
// database without it.

// ErrNotDemo is the error of a seed, a wipe or a reset of a database that
// is not a demo's.
var ErrNotDemo = errors.New("the database is not a demo's: only a demo's database is seeded over or reset (tickit demo mark)")

// EventMark is the security log's kind of `tickit demo mark` and
// `unmark` (DM-13.4).
const EventMark = "demo_mark"

// IsDemo reports whether the database is a demo's.
func IsDemo(ctx context.Context, q sqlite.Querier) (bool, error) {
	var on bool
	err := q.QueryRowContext(ctx, `SELECT demo FROM demo_state WHERE id = 1`).Scan(&on)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return on, err
}

// Mark marks the database as a demo's, or with Off as not one, and writes
// it to the security log (DM-13.4). By names who did it: "host" for the
// command line.
type Mark struct {
	Off bool
	By  string
	At  time.Time
}

func (c Mark) Apply(tx *writer.Tx) error {
	if _, err := tx.Exec(`UPDATE demo_state SET demo = ? WHERE id = 1`, !c.Off); err != nil {
		return err
	}
	detail := "marked as a demo's database"
	if c.Off {
		detail = "marked as not a demo's database"
	}
	if c.By != "" {
		detail += " by " + c.By
	}
	tx.Touch(Topic)
	return people.LogSecurity{Kind: EventMark, Outcome: people.OutcomeOK, Detail: detail, At: c.At}.Apply(tx)
}

// markForSeed is the seed's first command: it refuses a database with
// content that is not a demo's, and marks the one it seeds (DM-13.1).
type markForSeed struct{}

func (markForSeed) Apply(tx *writer.Tx) error {
	ctx := tx.Context()
	on, err := IsDemo(ctx, tx)
	if err != nil || on {
		return err
	}
	empty, err := Empty(ctx, tx)
	if err != nil {
		return err
	}
	if !empty {
		return ErrNotDemo
	}
	_, err = tx.Exec(`UPDATE demo_state SET demo = 1 WHERE id = 1`)
	return err
}
