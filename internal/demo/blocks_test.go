package demo_test

import (
	"testing"
	"time"

	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/dbtest"
	"github.com/zweiundeins/tickit/internal/demo"
)

// DM-07.2: the hourly sweep deletes the blocks that ended, and keeps those
// in force.
func TestSweepBlocks(t *testing.T) {
	e := dbtest.Open(t)
	now := time.Now()
	e.Do(t, writer.Func(func(tx *writer.Tx) error {
		_, err := tx.Exec(`INSERT INTO blocks (person_id, until, by, reason, at) VALUES ('g-ended', ?, 's-ada', '', ?), ('g-blocked', ?, 's-ada', '', ?)`,
			now.Add(-time.Hour).Unix(), now.Add(-25*time.Hour).Unix(), now.Add(time.Hour).Unix(), now.Add(-23*time.Hour).Unix())
		return err
	}))
	e.Do(t, demo.SweepBlocks{At: now})
	if n := count(t, e, `SELECT count(*) FROM blocks WHERE person_id = 'g-ended'`); n != 0 {
		t.Error("an ended block stays")
	}
	if n := count(t, e, `SELECT count(*) FROM blocks WHERE person_id = 'g-blocked'`); n != 1 {
		t.Error("the sweep took a block in force")
	}
}
