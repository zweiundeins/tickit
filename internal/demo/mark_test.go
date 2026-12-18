package demo_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/dbtest"
	"github.com/zweiundeins/tickit/internal/demo"
)

// rowsOf is every row of every table, as text: what a refused wipe, seed
// or reset must leave as it was.
func rowsOf(t *testing.T, e *dbtest.Env) string {
	t.Helper()
	var out []string
	e.View(t, func(tx *sql.Tx) error {
		var tables []string
		rows, err := tx.Query(`SELECT name FROM sqlite_schema WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				rows.Close()
				return err
			}
			tables = append(tables, n)
		}
		rows.Close()
		for _, table := range tables {
			rows, err := tx.Query(`SELECT * FROM "` + table + `"`)
			if err != nil {
				return err
			}
			cols, _ := rows.Columns()
			var lines []string
			for rows.Next() {
				vals := make([]any, len(cols))
				ptrs := make([]any, len(cols))
				for i := range vals {
					ptrs[i] = &vals[i]
				}
				if err := rows.Scan(ptrs...); err != nil {
					rows.Close()
					return err
				}
				lines = append(lines, fmt.Sprintf("%q", vals))
			}
			rows.Close()
			slices.Sort(lines)
			out = append(out, table+": "+strings.Join(lines, "\n"))
		}
		return nil
	})
	return strings.Join(out, "\n")
}

func isDemo(t *testing.T, e *dbtest.Env) bool {
	t.Helper()
	on, err := demo.IsDemo(context.Background(), e.DB.R)
	if err != nil {
		t.Fatal(err)
	}
	return on
}

// DM-13.1: a new database is not a demo's; the seed marks the one it
// seeds, and a wipe keeps the mark.
func TestSeedMarks(t *testing.T) {
	e := dbtest.Open(t)
	if isDemo(t, e) {
		t.Fatal("a new database is a demo's")
	}
	if _, err := demo.Seed(context.Background(), e.W, content(t), run, 1); err != nil {
		t.Fatal(err)
	}
	if !isDemo(t, e) {
		t.Fatal("the seed did not mark the database")
	}
	e.Do(t, writer.Func(func(tx *writer.Tx) error { _, err := demo.Wipe(tx); return err }))
	if !isDemo(t, e) {
		t.Error("the wipe took the mark")
	}
}

// DM-13.3: a wipe, a seed and a reset refuse a database with content that
// is not a demo's, and leave every row as it was.
func TestNotDemoRefused(t *testing.T) {
	e, _ := seeded(t)
	e.Do(t, demo.Mark{Off: true, By: "test", At: run})
	before := rowsOf(t, e)
	err := e.W.Do(context.Background(), writer.Func(func(tx *writer.Tx) error { _, err := demo.Wipe(tx); return err }))
	if !errors.Is(err, demo.ErrNotDemo) {
		t.Errorf("wipe: %v", err)
	}
	if _, err := demo.Seed(context.Background(), e.W, content(t), run, 1); !errors.Is(err, demo.ErrNotDemo) {
		t.Errorf("seed: %v", err)
	}
	d := newDemo(t, e)
	if err := d.Reset(context.Background(), ""); !errors.Is(err, demo.ErrNotDemo) {
		t.Errorf("reset: %v", err)
	}
	if after := rowsOf(t, e); after != before {
		t.Error("a refused wipe, seed or reset changed rows")
	}
}

// DM-13.4: Mark sets and clears the mark, and writes each to the security
// log.
func TestMark(t *testing.T) {
	e := dbtest.Open(t)
	e.Do(t, demo.Mark{By: "host", At: time.Now()})
	if !isDemo(t, e) {
		t.Fatal("mark")
	}
	e.Do(t, demo.Mark{Off: true, By: "host", At: time.Now()})
	if isDemo(t, e) {
		t.Fatal("unmark")
	}
	var details []string
	e.View(t, func(tx *sql.Tx) error {
		rows, err := tx.Query(`SELECT detail FROM security_log WHERE kind = ? ORDER BY id`, demo.EventMark)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var d string
			if err := rows.Scan(&d); err != nil {
				return err
			}
			details = append(details, d)
		}
		return rows.Err()
	})
	if len(details) != 2 || !strings.Contains(details[0], "a demo's") || !strings.Contains(details[1], "not a demo's") {
		t.Errorf("the security log: %q", details)
	}
}
