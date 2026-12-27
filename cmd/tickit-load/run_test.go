package main

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/zweiundeins/lith/sqlite"

	"github.com/zweiundeins/tickit/internal/demo"
)

// NFR-38, DM-13.2: a cached base.db from before the demo's mark serves
// with -demo once the run marks its copy.
func TestMarkDemo(t *testing.T) {
	dir := t.TempDir()
	bin, db := filepath.Join(dir, "tickit"), filepath.Join(dir, "run.db")
	if out, err := exec.Command("go", "build", "-o", bin, "../tickit").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	for _, args := range [][]string{{"seed", "-db", db}, {"demo", "unmark", "-db", db}} {
		if out, err := exec.Command(bin, args...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	markDemo(bin, db)
	d, err := sqlite.Open(context.Background(), db, sqlite.Options{ReadOnly: true, Readers: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if ok, err := demo.IsDemo(context.Background(), d.R); err != nil || !ok {
		t.Errorf("the copy is a demo's: %v %v", ok, err)
	}
}
