package web_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/zweiundeins/lith/sqlite"
	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tabs"
	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/web"
	"github.com/zweiundeins/tickit/internal/web/webtest"
)

// BenchmarkIssueView renders the issue view of an issue with 150 history
// entries; with TICKIT_BENCH_DB, of the issue with the most events in that
// database (the load test's base, read only).
func BenchmarkIssueView(b *testing.B) {
	benchIssue(b, func(ctx context.Context, tx *sql.Tx, id string) error {
		_, err := web.RenderIssue(ctx, tx, id)
		return err
	})
}

// BenchmarkIssueHistory reads the issue's history as the view does.
func BenchmarkIssueHistory(b *testing.B) {
	benchIssue(b, func(ctx context.Context, tx *sql.Tx, id string) error {
		_, err := tracker.History(ctx, tx, id)
		return err
	})
}

func benchIssue(b *testing.B, read func(ctx context.Context, tx *sql.Tx, id string) error) {
	ctx := context.Background()
	var db *sql.DB
	var id string
	if path := os.Getenv("TICKIT_BENCH_DB"); path != "" {
		d, err := sqlite.Open(ctx, path, sqlite.Options{ReadOnly: true})
		if err != nil {
			b.Fatal(err)
		}
		defer d.Close()
		db = d.R
		if err := db.QueryRow(`SELECT stream_id FROM lith_events WHERE stream = 'issue' GROUP BY stream_id ORDER BY count(*) DESC LIMIT 1`).Scan(&id); err != nil {
			b.Fatal(err)
		}
	} else {
		e := startWiki(b)
		id = issueWithHistory(b, e, 150)
		db = e.DB.R
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM lith_events WHERE stream = 'issue' AND stream_id = ?`, id).Scan(&n); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for b.Loop() {
		tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			b.Fatal(err)
		}
		if err := read(ctx, tx, id); err != nil {
			b.Fatal(err)
		}
		tx.Rollback()
	}
	b.ReportMetric(float64(n), "events")
}

// issueWithHistory creates an issue and changes its priority and summary
// n times in all.
func issueWithHistory(t testing.TB, e *webtest.Env, n int) string {
	t.Helper()
	ada := people.Seeded[0]
	by := func(op string) tabs.By { return wikiBy(ada, op) }
	e.Do(t, people.SeedPeople{At: time.Now()})
	var id string
	e.Do(t, writer.Func(func(tx *writer.Tx) error {
		b, err := tracker.CreateProject{By: by("p1"), Key: "WEB", Name: "Web", Open: true}.ApplyResult(tx)
		if err != nil {
			return err
		}
		var m map[string]string
		json.Unmarshal(b, &m)
		b, err = tracker.CreateIssue{By: by("i1"), Project: m["id"], Type: tracker.Bug, Summary: "Fix the login"}.ApplyResult(tx)
		json.Unmarshal(b, &m)
		id = m["id"]
		return err
	}))
	for i := range n {
		var cmd writer.Command = tracker.SetPriority{By: by(fmt.Sprint("p", i)), Issue: id, Seen: 1 << 40, Priority: tracker.Priorities[i%len(tracker.Priorities)]}
		if i%3 == 0 {
			cmd = tracker.SetSummary{By: by(fmt.Sprint("s", i)), Issue: id, Seen: 1 << 40, Summary: fmt.Sprint("Fix the login, take ", i)}
		}
		e.Do(t, cmd)
	}
	return id
}
