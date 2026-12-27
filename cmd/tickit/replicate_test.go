package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/johannesboyne/gofakes3"
	"github.com/johannesboyne/gofakes3/backend/s3mem"
	"github.com/zweiundeins/lith/backup"
	"github.com/zweiundeins/lith/sqlite"

	"github.com/zweiundeins/tickit/internal/demo"
	"github.com/zweiundeins/tickit/internal/web"
)

// logBuf is a log that the server writes while the test reads it.
type logBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}

// server is a serve run in process.
type server struct {
	site    *web.Server
	url     string
	metrics string
	log     *logBuf
	stop    func() error
}

func startServe(t *testing.T, args ...string) server {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	maddr := freeAddr(t)
	addr := freeAddr(t)
	s := server{url: "http://" + addr, metrics: "http://" + maddr + "/metrics", log: &logBuf{}}
	started := make(chan *web.Server, 1)
	done := make(chan error, 1)
	go func() {
		done <- serveWith(ctx, append([]string{"-addr", addr, "-metrics", maddr}, args...),
			hooks{log: s.log, started: func(site *web.Server) { started <- site }})
	}()
	select {
	case s.site = <-started:
	case err := <-done:
		cancel()
		t.Fatalf("serve: %v\n%s", err, s.log)
	case <-time.After(30 * time.Second):
		cancel()
		t.Fatalf("serve did not start\n%s", s.log)
	}
	var once sync.Once
	var err error
	s.stop = func() error {
		once.Do(func() { cancel(); err = <-done })
		return err
	}
	t.Cleanup(func() { s.stop() })
	return s
}

func metric(t *testing.T, url, name string) float64 {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	sc := bufio.NewScanner(res.Body)
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), name+" "); ok {
			f, err := strconv.ParseFloat(v, 64)
			if err != nil {
				t.Fatal(err)
			}
			return f
		}
	}
	t.Fatalf("no metric %s", name)
	return 0
}

// lose deletes the database as a lost disk does: the file, its WAL and
// Litestream's directory beside it.
func lose(t *testing.T, db string) {
	t.Helper()
	for _, p := range []string{db, db + "-wal", db + "-shm", backup.MetaPath(db)} {
		if err := os.RemoveAll(p); err != nil {
			t.Fatal(err)
		}
	}
}

func count(t *testing.T, db, query string) int {
	t.Helper()
	d, err := sqlite.Open(context.Background(), db, sqlite.Options{ReadOnly: true, Readers: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var n int
	if err := d.R.QueryRowContext(context.Background(), query).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func createAccount(t *testing.T, username string, args ...string) {
	t.Helper()
	t.Setenv("TICKIT_PASSWORD", "correct horse battery")
	if err := account(append([]string{"create", "-email", username + "@example.com", "-username", username}, args...)); err != nil {
		t.Fatal(err)
	}
}

const operator = "Example AG, it@example.com"

// NFR-73.1: without a bucket nothing replicates; the start warns and the
// metric says so.
func TestReplicationOff(t *testing.T) {
	s := startServe(t, "-db", filepath.Join(t.TempDir(), "tickit.db"), "-operator", operator)
	if v := metric(t, s.metrics, "tickit_backup_enabled"); v != 0 {
		t.Errorf("tickit_backup_enabled %v, want 0", v)
	}
	if err := s.stop(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.log.String(), "no replication") {
		t.Errorf("no warning at start:\n%s", s.log)
	}
}

// NFR-73.2, NFR-73.3, NFR-73.5: with a replica the database replicates,
// what a command writes beside the server too; a start on a disk that lost
// it restores it before the open; restore writes it into a new file and
// refuses to overwrite one.
func TestReplicationAndRestore(t *testing.T) {
	dir, rep := t.TempDir(), t.TempDir()
	db := filepath.Join(dir, "tickit.db")
	flags := []string{"-db", db, "-backup-dir", rep}

	s := startServe(t, append(flags, "-operator", operator)...)
	if v := metric(t, s.metrics, "tickit_backup_enabled"); v != 1 {
		t.Errorf("tickit_backup_enabled %v, want 1", v)
	}
	createAccount(t, "ada", flags...) // beside the server, which replicates it
	// The local copies run beside Litestream and leave its WAL alone.
	if err := backupCopy([]string{"-db", db, "-backups", filepath.Join(dir, "backups")}); err != nil {
		t.Errorf("backup while the server replicates: %v", err)
	}
	if err := s.stop(); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(s.log.String(), "no replication") {
		t.Errorf("a warning with a replica:\n%s", s.log)
	}
	lose(t, db)

	s = startServe(t, append(flags, "-operator", operator)...)
	if err := s.stop(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.log.String(), "restored the database from its replica") {
		t.Errorf("no restore at start:\n%s", s.log)
	}
	if n := count(t, db, `SELECT count(*) FROM accounts WHERE username = 'ada'`); n != 1 {
		t.Errorf("the restored database holds %d accounts ada, want 1", n)
	}

	if err := restoreCommand([]string{"-db", db, "-backup-dir", rep}); err == nil || !strings.Contains(err.Error(), "exists") {
		t.Errorf("restore over the database: %v", err)
	}
	other := filepath.Join(dir, "restored", "tickit.db")
	if err := restoreCommand([]string{"-db", other}); err == nil || !strings.Contains(err.Error(), "no replica") {
		t.Errorf("restore without a replica: %v", err)
	}
	if err := restoreCommand([]string{"-db", other, "-backup-dir", rep}); err != nil {
		t.Fatal(err)
	}
	if n := count(t, other, `SELECT count(*) FROM accounts WHERE username = 'ada'`); n != 1 {
		t.Errorf("the restored file holds %d accounts ada, want 1", n)
	}
	if err := restoreCommand([]string{"-db", other, "-backup-dir", rep}); err == nil || !strings.Contains(err.Error(), "exists") {
		t.Errorf("restore over the restored file: %v", err)
	}
}

// NFR-73.2: a replica that fails its first sync keeps the server from
// nothing; it serves, logs the failure, and attaches once the replica works.
func TestAttachRetries(t *testing.T) {
	retry, max := attachRetry, attachRetryMax
	attachRetry, attachRetryMax = 50*time.Millisecond, 100*time.Millisecond
	t.Cleanup(func() { attachRetry, attachRetryMax = retry, max })
	dir := t.TempDir()
	db, block := filepath.Join(dir, "tickit.db"), filepath.Join(dir, "rep")
	s := startServe(t, "-db", db, "-operator", operator) // the database, before it replicates
	if err := s.stop(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(block, nil, 0o600); err != nil { // the replica's directory cannot be made
		t.Fatal(err)
	}
	rep := filepath.Join(block, "replica")
	s = startServe(t, "-db", db, "-backup-dir", rep, "-operator", operator)
	if v := metric(t, s.metrics, "tickit_backup_attached"); v != 0 {
		t.Errorf("tickit_backup_attached %v while the replica fails, want 0", v)
	}
	if err := os.Remove(block); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(20 * time.Second); metric(t, s.metrics, "tickit_backup_attached") != 1; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("not attached once the replica works\n%s", s.log)
		}
	}
	if err := s.stop(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.log.String(), "attach failed") {
		t.Errorf("no log line of the failed attach:\n%s", s.log)
	}
	other := filepath.Join(dir, "restored.db")
	if err := restoreCommand([]string{"-db", other, "-backup-dir", rep}); err != nil {
		t.Fatal(err)
	}
}

// versionedBucket is gofakes3 with the versioned bucket "lith" and a clock
// an hour behind that tick moves on by whole seconds.
func versionedBucket(t *testing.T) (endpoint string, clock gofakes3.TimeSourceAdvancer) {
	t.Helper()
	clock = gofakes3.FixedTimeSource(time.Now().Add(-time.Hour).Truncate(time.Second))
	be := s3mem.New(s3mem.WithTimeSource(clock))
	if err := be.CreateBucket("lith"); err != nil {
		t.Fatal(err)
	}
	if err := be.SetVersioningConfiguration("lith", gofakes3.VersioningConfiguration{Status: gofakes3.VersioningEnabled}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(gofakes3.New(be, gofakes3.WithLogger(gofakes3.DiscardLog()), gofakes3.WithTimeSkewLimit(0)).Server())
	t.Cleanup(srv.Close)
	return srv.URL, clock
}

// NFR-73.6: restore -as-of reads the versioned bucket as it was before a
// time, so what was written to it later does not count.
func TestRestoreAsOf(t *testing.T) {
	endpoint, clock := versionedBucket(t)
	t.Setenv(envSecret, "test")
	dir := t.TempDir()
	db := filepath.Join(dir, "tickit.db")
	bucket := []string{"-backup-bucket", "lith", "-backup-endpoint", endpoint, "-backup-region", "us-east-1", "-backup-access-key-id", "test"}
	flags := append([]string{"-db", db}, bucket...)

	s := startServe(t, append(flags, "-operator", operator)...)
	createAccount(t, "ada", flags...)
	if err := s.stop(); err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Second)
	asOf := clock.Now().Format(time.RFC3339) // after ada, before bob
	clock.Advance(time.Second)
	s = startServe(t, append(flags, "-operator", operator)...)
	createAccount(t, "bob", flags...)
	if err := s.stop(); err != nil {
		t.Fatal(err)
	}

	then := filepath.Join(dir, "then.db")
	if err := restoreCommand(append([]string{"-db", then, "-as-of", asOf}, bucket...)); err != nil {
		t.Fatal(err)
	}
	if n := count(t, then, `SELECT count(*) FROM accounts WHERE username IN ('ada', 'bob')`); n != 1 {
		t.Errorf("as of %s: %d accounts, want ada alone", asOf, n)
	}
	now := filepath.Join(dir, "now.db")
	if err := restoreCommand(append([]string{"-db", now}, bucket...)); err != nil {
		t.Fatal(err)
	}
	if n := count(t, now, `SELECT count(*) FROM accounts WHERE username IN ('ada', 'bob')`); n != 2 {
		t.Errorf("the latest: %d accounts, want ada and bob", n)
	}
}

// NFR-73.4: the daily verification restores the replica and checks it,
// logs the outcome, and reports a replica that does not restore once, at
// ERROR.
func TestVerify(t *testing.T) {
	saved := verifySchedule
	verifySchedule = backup.VerifyOptions{FirstDelay: 50 * time.Millisecond, Retries: []time.Duration{}}
	t.Cleanup(func() { verifySchedule = saved })

	run := func(t *testing.T, breakIt bool) string {
		rep := t.TempDir()
		var log logBuf
		m, err := backup.New(backup.Config{Dir: rep, Prefix: "tickit", Logger: slog.New(slog.NewTextHandler(&log, nil))})
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "tickit.db")
		db, err := sqlite.Open(context.Background(), path, sqlite.Options{Readers: 1, Checkpoint: sqlite.CheckpointExternal})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.W.Exec(`CREATE TABLE t (x); INSERT INTO t VALUES (1)`); err != nil {
			t.Fatal(err)
		}
		detach, err := m.Attach(context.Background(), replicaName, path)
		if err != nil {
			t.Fatal(err)
		}
		if breakIt { // a file in the replica's place, which root cannot read as one either
			replaceWithFile(t, filepath.Join(rep, "tickit"))
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			defer close(done)
			replicate(ctx, m, slog.New(slog.NewTextHandler(&log, nil)))
		}()
		want := "backup: restore verified"
		if breakIt {
			want = "backup: the replica does not restore"
		}
		deadline := time.Now().Add(20 * time.Second)
		for !strings.Contains(log.String(), want) && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		cancel()
		<-done
		detach(context.Background())
		db.Close()
		return log.String()
	}
	t.Run("ok", func(t *testing.T) {
		if log := run(t, false); !strings.Contains(log, "backup: restore verified") || strings.Contains(log, "level=ERROR") {
			t.Errorf("log:\n%s", log)
		}
	})
	t.Run("broken", func(t *testing.T) {
		if log := run(t, true); strings.Count(log, "backup: the replica does not restore") != 1 {
			t.Errorf("log:\n%s", log)
		}
	})
}

// replaceWithFile puts an empty file where the directory dir was, again
// should the snapshot after Attach make the directory meanwhile.
func replaceWithFile(t *testing.T, dir string) {
	t.Helper()
	for i := 0; ; i++ {
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		err := os.WriteFile(dir, nil, 0o600)
		if err == nil {
			return
		}
		if i == 50 {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// NFR-73.7: the demo's nightly reset and demo unmark run with replication
// on, and the replica holds their outcome: a start on a lost disk gets the
// reset's state and the mark as the last command left it.
func TestDemoResetReplicated(t *testing.T) {
	dir, rep := t.TempDir(), t.TempDir()
	db := filepath.Join(dir, "tickit.db")
	flags := []string{"-db", db, "-backup-dir", rep}

	s := startServe(t, append(flags, "-demo")...) // seeds the empty database
	if err := s.site.Demo().Reset(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	if err := s.stop(); err != nil {
		t.Fatal(err)
	}
	if err := demoCommand(append([]string{"unmark"}, flags...)); err != nil {
		t.Fatal(err)
	}
	s = startServe(t, append(flags, "-operator", operator)...) // uploads what unmark wrote
	if err := s.stop(); err != nil {
		t.Fatal(err)
	}
	lose(t, db)

	restored := filepath.Join(dir, "restored.db")
	if err := restoreCommand([]string{"-db", restored, "-backup-dir", rep}); err != nil {
		t.Fatal(err)
	}
	if n := count(t, restored, `SELECT count(*) FROM demo_resets WHERE outcome = 'ok'`); n != 1 {
		t.Errorf("%d resets in the replica, want 1", n)
	}
	if n := count(t, restored, `SELECT count(*) FROM issues`); n == 0 {
		t.Error("the replica holds no seeded issues after the reset")
	}
	d, err := sqlite.Open(context.Background(), restored, sqlite.Options{ReadOnly: true, Readers: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if on, err := demo.IsDemo(context.Background(), d.R); err != nil || on {
		t.Errorf("the replica's mark: demo %v %v, want unmarked", on, err)
	}
}

// NFR-73.3: a replica that lost its full images but kept WAL segments does
// not restore, and the start fails instead of serving an empty database.
func TestRestoreWithoutTheImage(t *testing.T) {
	dir, rep := t.TempDir(), t.TempDir()
	db := filepath.Join(dir, "tickit.db")
	flags := []string{"-db", db, "-backup-dir", rep, "-operator", operator}
	s := startServe(t, flags...)
	if err := s.stop(); err != nil {
		t.Fatal(err)
	}
	lose(t, db)
	images, err := filepath.Glob(filepath.Join(rep, "*", replicaName, "ltx", "9"))
	if err != nil || len(images) != 1 {
		t.Fatalf("the replica's full images: %v %v", images, err)
	}
	if err := os.RemoveAll(images[0]); err != nil {
		t.Fatal(err)
	}
	err = serveWith(context.Background(), append([]string{"-addr", freeAddr(t), "-metrics", freeAddr(t)}, flags...), hooks{log: &logBuf{}})
	if err == nil || !strings.Contains(err.Error(), "full image") || !strings.Contains(err.Error(), "does not start with an empty database") {
		t.Errorf("start on a replica without a full image: %v", err)
	}
	if _, err := os.Stat(db); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the failed start left a database: %v", err)
	}
}
