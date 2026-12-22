package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/zweiundeins/lith/sqlite"
	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/demo"
	"github.com/zweiundeins/tickit/migrations"
)

// demoCommand marks a database as a demo's, or as not one (DM-13.4), on
// the host while the server is stopped:
//
//	tickit demo mark -db /var/lib/tickit/tickit.db
//	tickit demo unmark -db /var/lib/tickit/tickit.db
//
// Only a demo's database is seeded over or reset, and `serve -demo`
// refuses a database with content that is not one. The change goes into
// the security log.
func demoCommand(args []string) error {
	if len(args) == 0 || args[0] != "mark" && args[0] != "unmark" {
		return errors.New("usage: tickit demo mark|unmark -db ...")
	}
	f := flags("demo " + args[0])
	dbPath := f.String("db", "data/tickit.db", "the SQLite database, of a stopped server")
	rf := addReplicaFlags(f)
	if err := parse(f, args[1:]); err != nil {
		return err
	}
	if _, err := os.Stat(*dbPath); err != nil {
		return err // sqlite.Open would create an empty database
	}
	ctx := context.Background()
	db, err := openReplicated(ctx, *dbPath, rf, sqlite.Options{Migrations: migrations.FS, Readers: 1})
	if err != nil {
		return err
	}
	w, err := writer.New(db, writer.Options{})
	if err != nil {
		return errors.Join(err, db.Close())
	}
	go w.Run(context.Background())
	off := args[0] == "unmark"
	err = w.Do(ctx, demo.Mark{Off: off, By: "host", At: time.Now()})
	if err := errors.Join(err, w.Close(), db.Close()); err != nil {
		return fmt.Errorf("demo %s: %w", args[0], err)
	}
	slog.Info("demo "+args[0], "db", *dbPath, "demo", !off)
	return nil
}
