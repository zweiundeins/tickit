package main

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// TestMain clears the shell's TICKIT_* settings, which parse would take
// for every flag a test leaves off; a test sets its own with t.Setenv.
func TestMain(m *testing.M) {
	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); strings.HasPrefix(k, "TICKIT_") {
			os.Unsetenv(k)
		}
	}
	os.Exit(m.Run())
}

// DM-12.6, NFR-73.1: the tests that serve hold with a production shell's
// settings exported, which would serve forever or replicate.
func TestShellSettingsIgnored(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run", "^(TestServeOptions|TestReplicationOff)$", "-test.count", "1")
	cmd.Env = append(os.Environ(), "TICKIT_OPERATOR=Shell AG, it@example.com", "TICKIT_DEMO=1", "TICKIT_ADDR=127.0.0.1:0", "TICKIT_METRICS=", "TICKIT_BACKUP_DIR="+t.TempDir())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("with TICKIT_* exported: %v\n%s", err, out)
	}
}
