package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zweiundeins/lith/sqlite"

	"github.com/zweiundeins/tickit/internal/people"
)

// NFR-07.3: a staff account's password comes from the environment or
// standard input, never from a flag.
func TestAccountCreate(t *testing.T) {
	db := filepath.Join(t.TempDir(), "tickit.db")
	t.Setenv("TICKIT_PASSWORD", "correct horse battery")
	if err := account([]string{"create", "-db", db, "-email", "ada@example.com", "-username", "ada", "-name", "Ada Admin", "-role", "admin"}); err != nil {
		t.Fatal(err)
	}
	if err := account([]string{"create", "-db", db, "-email", "ada@example.com", "-username", "ada2"}); err == nil || !strings.Contains(err.Error(), "email exists") {
		t.Errorf("the same email again: %v", err)
	}
	if err := account([]string{"create", "-db", db, "-email", "bob@example.com", "-username", "bob", "-role", "root"}); err == nil {
		t.Error("a role that is none")
	}
	t.Setenv("TICKIT_PASSWORD", "short")
	if err := account([]string{"create", "-db", db, "-email", "bob@example.com", "-username", "bob"}); err == nil {
		t.Error("a short password")
	}
	d, err := sqlite.Open(context.Background(), db, sqlite.Options{ReadOnly: true, Readers: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	c, err := people.Verify(context.Background(), d.R, "ada@example.com", "correct horse battery")
	if err != nil || c.Person.Role != people.Admin || c.Person.Name != "Ada Admin" {
		t.Errorf("the account: %+v %v", c.Person, err)
	}
}

func TestReadPassword(t *testing.T) {
	t.Setenv("TICKIT_PASSWORD", "")
	os.Unsetenv("TICKIT_PASSWORD") // restored after the test
	if pw, err := readPassword(strings.NewReader("secret words\nmore")); err != nil || pw != "secret words" {
		t.Errorf("from stdin: %q %v", pw, err)
	}
	if _, err := readPassword(strings.NewReader("")); err == nil {
		t.Error("an empty stdin")
	}
}

// NFR-76: metrics only on loopback.
func TestLoopback(t *testing.T) {
	for addr, ok := range map[string]bool{"": true, "127.0.0.1:7205": true, "[::1]:7205": true, "localhost:7205": true, "0.0.0.0:7205": false, ":7205": false, "192.0.2.1:7205": false, "nope": false} {
		if err := loopback(addr); (err == nil) != ok {
			t.Errorf("%q: %v", addr, err)
		}
	}
}

// DM-13.3, DM-13.4: `tickit seed` seeds and marks a new database, refuses
// one that `tickit demo unmark` marked as not a demo's, with -force too,
// and goes on once `tickit demo mark` marked it again.
func TestSeedAndMark(t *testing.T) {
	db := filepath.Join(t.TempDir(), "tickit.db")
	if err := demoCommand([]string{"mark", "-db", db}); err == nil {
		t.Error("mark created a database")
	}
	if err := seedCommand([]string{"-db", db}); err != nil {
		t.Fatal(err)
	}
	if err := demoCommand([]string{"unmark", "-db", db}); err != nil {
		t.Fatal(err)
	}
	if err := seedCommand([]string{"-db", db, "-force"}); err == nil || !strings.Contains(err.Error(), "not a demo's") {
		t.Errorf("seed -force of a database that is not a demo's: %v", err)
	}
	if err := demoCommand([]string{"mark", "-db", db}); err != nil {
		t.Fatal(err)
	}
	if err := seedCommand([]string{"-db", db, "-force"}); err != nil {
		t.Errorf("seed -force of a demo's database: %v", err)
	}
}
