package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zweiundeins/lith/sqlite"

	"github.com/zweiundeins/tickit/internal/mcp"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/migrations"
)

// NFR-07.3: a staff account's password comes from the environment or
// standard input, never from a flag.
func TestAccountCreate(t *testing.T) {
	db := filepath.Join(t.TempDir(), "tickit.db")
	t.Setenv("TICKIT_PASSWORD", "correct horse battery")
	if err := account([]string{"create", "-db", db, "-email", "ada@example.com", "-username", "ada", "-role", "admin"}); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Errorf("a missing -db: %v", err) // a typo makes no database of its own
	}
	if _, err := os.Stat(db); err == nil {
		t.Error("a missing -db was created")
	}
	if err := account([]string{"create", "-create", "-db", db, "-email", "ada@example.com", "-username", "ada", "-name", "Ada Admin", "-role", "admin"}); err != nil {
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

// DM-12.5: the moderator role grants nothing outside the demo, so the host
// refuses it on a database that is not a demo's.
func TestAccountCreateModerator(t *testing.T) {
	db := filepath.Join(t.TempDir(), "tickit.db")
	t.Setenv("TICKIT_PASSWORD", "correct horse battery")
	create := func(username string, args ...string) error {
		return account(append([]string{"create", "-db", db, "-email", username + "@example.com", "-username", username, "-role", "moderator"}, args...))
	}
	if err := create("mo", "-create"); err == nil || !strings.Contains(err.Error(), "outside the demo") {
		t.Errorf("a moderator on a new database: %v", err)
	}
	if _, err := os.Stat(db); err == nil {
		t.Error("the refused moderator left a database behind")
	}
	if err := seedCommand([]string{"-db", db}); err != nil {
		t.Fatal(err)
	}
	if err := create("mo"); err != nil {
		t.Errorf("a moderator on a demo's database: %v", err)
	}
	if err := demoCommand([]string{"unmark", "-db", db}); err != nil {
		t.Fatal(err)
	}
	if err := create("mo2"); err == nil {
		t.Error("a moderator on a database unmarked since")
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

// DM-12.6, DM-12.7: without -demo the operator is required; the demo
// comes from -demo alone, not from -dev, which serve parses apart.
func TestServeOptions(t *testing.T) {
	for _, c := range []struct {
		args []string
		demo bool
		ok   bool
	}{
		{nil, false, false},
		{[]string{"-operator", "  "}, false, false},
		{[]string{"-operator", "Example AG, it@example.com"}, false, true},
		{[]string{"-demo"}, true, true},
		// FR-151.1: the API is refused with the demo.
		{[]string{"-api", "-operator", "Example AG, it@example.com"}, false, true},
		{[]string{"-api", "-demo"}, true, false},
		{[]string{"-api", "-demo", "-operator", "Example AG, it@example.com"}, true, false},
	} {
		f := flags("serve")
		o := serveFlags(f)
		if err := f.Parse(c.args); err != nil {
			t.Fatal(err)
		}
		err := o.check()
		if (err == nil) != c.ok || o.Demo != c.demo {
			t.Errorf("%q: demo %v, %v", c.args, o.Demo, err)
		}
	}
	// serve refuses these before it opens the database.
	if err := serve([]string{"-dev"}); err == nil || !strings.Contains(err.Error(), "-operator") {
		t.Errorf("-dev alone: %v", err)
	}
	if err := serve([]string{"-dev", "-demo", "-api"}); err == nil || !strings.Contains(err.Error(), "-api") {
		t.Errorf("-dev -demo -api: %v", err)
	}
}

// FR-157.6: -mcp-instructions reads its file at start; a missing file, one
// over 8 KB and the flag without -api are errors.
func TestMCPInstructionsFlag(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "mcp.md")
	if err := os.WriteFile(file, []byte("Use the project of your repository."), 0o600); err != nil {
		t.Fatal(err)
	}
	big := filepath.Join(dir, "big.md")
	if err := os.WriteFile(big, []byte(strings.Repeat("x", mcp.MaxInstructions+1)), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		args []string
		err  string
	}{
		{[]string{"-api", "-mcp-instructions", file}, ""},
		{[]string{"-api", "-mcp-instructions", filepath.Join(dir, "missing.md")}, "no such file"},
		{[]string{"-api", "-mcp-instructions", big}, "more than 8192"},
		{[]string{"-mcp-instructions", file}, "needs -api"},
	} {
		f := flags("serve")
		o := serveFlags(f)
		if err := f.Parse(append(c.args, "-operator", "Example AG, it@example.com")); err != nil {
			t.Fatal(err)
		}
		err := o.check()
		switch {
		case c.err == "" && (err != nil || o.Instructions != "Use the project of your repository."):
			t.Errorf("%q: %q %v", c.args, o.Instructions, err)
		case c.err != "" && (err == nil || !strings.Contains(err.Error(), c.err)):
			t.Errorf("%q: %v, want %q", c.args, err, c.err)
		}
	}
}

// FR-151.15: -base-url (TICKIT_BASE_URL) is checked at start and kept
// without a trailing slash; serve refuses a bad one before it opens the
// database.
func TestBaseURLFlag(t *testing.T) {
	for _, c := range []struct {
		args []string
		env  string
		want string
		err  bool
	}{
		{nil, "", "", false},
		{[]string{"-base-url", "http://intranet:7106/"}, "", "http://intranet:7106", false},
		{[]string{"-base-url", "https://tickit.example/tracker"}, "", "https://tickit.example/tracker", false},
		{nil, "https://tickit.example/", "https://tickit.example", false},
		{[]string{"-base-url", "north:7106"}, "", "", true},
		{[]string{"-base-url", "ftp://tickit.example"}, "", "", true},
		{[]string{"-base-url", "https://tickit.example/?a=1"}, "", "", true},
		{nil, "/tracker", "", true},
	} {
		t.Setenv("TICKIT_BASE_URL", c.env)
		if c.env == "" {
			os.Unsetenv("TICKIT_BASE_URL")
		}
		f := flags("serve")
		o := serveFlags(f)
		if err := parse(f, append(c.args, "-api", "-operator", "Example AG, it@example.com")); err != nil {
			t.Fatal(err)
		}
		err := o.check()
		if (err != nil) != c.err || (!c.err && o.BaseURL != c.want) {
			t.Errorf("%q %q: %q %v, want %q", c.args, c.env, o.BaseURL, err, c.want)
		}
	}
	db := filepath.Join(t.TempDir(), "tickit.db")
	if err := serve([]string{"-db", db, "-operator", "Example AG", "-base-url", "ftp://tickit.example"}); err == nil || !strings.Contains(err.Error(), "-base-url") {
		t.Errorf("serve with a bad -base-url: %v", err)
	}
	if _, err := os.Stat(db); !os.IsNotExist(err) {
		t.Errorf("serve opened the database before it checked -base-url: %v", err)
	}
}

// DM-13.2: serve -demo takes an empty database or a demo's, and refuses
// one with content that is not a demo's; without -demo it takes any.
func TestDemoDatabase(t *testing.T) {
	db := filepath.Join(t.TempDir(), "tickit.db")
	open := func() *sqlite.DB {
		d, err := sqlite.Open(context.Background(), db, sqlite.Options{Migrations: migrations.FS, Readers: 1})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	d := open()
	if err := demoDatabase(context.Background(), d, true); err != nil {
		t.Errorf("an empty database: %v", err)
	}
	d.Close()
	if err := seedCommand([]string{"-db", db}); err != nil {
		t.Fatal(err)
	}
	d = open()
	if err := demoDatabase(context.Background(), d, true); err != nil {
		t.Errorf("a demo's database: %v", err)
	}
	d.Close()
	if err := demoCommand([]string{"unmark", "-db", db}); err != nil {
		t.Fatal(err)
	}
	d = open()
	defer d.Close()
	if err := demoDatabase(context.Background(), d, true); err == nil {
		t.Error("serve -demo took a database with content that is not a demo's")
	}
	if err := demoDatabase(context.Background(), d, false); err != nil {
		t.Errorf("without -demo: %v", err)
	}
}
