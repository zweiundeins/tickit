package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/zweiundeins/lith/backup"
	"github.com/zweiundeins/lith/sqlite"
)

// replicaName is the database's name in the bucket, under -backup-prefix.
const replicaName = "tickit"

// envSecret holds the S3 secret key when -backup-secret-file does not:
// never a flag, so it shows in no process list (NFR-05).
const envSecret = "TICKIT_BACKUP_SECRET_ACCESS_KEY"

// replicaFlags configure Litestream (NFR-73). Without a bucket or a
// directory nothing replicates. The defaults suit Infomaniak's S3 in
// Geneva; there is no default bucket.
type replicaFlags struct {
	bucket, endpoint, region, keyID, secretFile, dir, prefix *string
	pathStyle, contentMD5                                    *bool
	retention, snapshots                                     *time.Duration
}

func addReplicaFlags(f *flag.FlagSet) *replicaFlags {
	return &replicaFlags{
		bucket:     f.String("backup-bucket", "", "replicate the database with Litestream to this S3 bucket; empty (and no -backup-dir): no replication"),
		endpoint:   f.String("backup-endpoint", "https://s3.gva2.infomaniak.cloud", "the S3 endpoint, https://host; empty for AWS"),
		region:     f.String("backup-region", "gva2", "the S3 region"),
		keyID:      f.String("backup-access-key-id", "", "the S3 access key id; its secret comes from "+envSecret+" or -backup-secret-file"),
		secretFile: f.String("backup-secret-file", "", "a file that holds the S3 secret access key"),
		pathStyle:  f.Bool("backup-force-path-style", true, "address the bucket in the path, as most S3-compatible storage other than AWS needs"),
		contentMD5: f.Bool("backup-content-md5", true, "send Content-MD5 with each upload, which a bucket with Object Lock requires"),
		dir:        f.String("backup-dir", "", "replicate to this directory instead of S3 (a mounted volume, tests)"),
		prefix:     f.String("backup-prefix", "tickit", "the key prefix of the replica in the bucket or directory"),
		retention:  f.Duration("backup-retention", backup.DefaultRetentionWindow, "how far back a restore can reach; the bucket's Object Lock retention must be at least this"),
		snapshots:  f.Duration("backup-snapshot-interval", backup.DefaultSnapshotInterval, "the time between two snapshots of the database"),
	}
}

// enabled reports whether the flags name a replica.
func (r *replicaFlags) enabled() bool { return *r.bucket != "" || *r.dir != "" }

// manager is the Manager the flags describe, disabled without a bucket or
// a directory. asOf, if not zero, reads the bucket as it was then.
func (r *replicaFlags) manager(log *slog.Logger, asOf time.Time) (*backup.Manager, error) {
	secret := os.Getenv(envSecret)
	if *r.secretFile != "" {
		b, err := os.ReadFile(*r.secretFile)
		if err != nil {
			return nil, fmt.Errorf("-backup-secret-file: %w", err)
		}
		secret = strings.TrimSpace(string(b))
	}
	if *r.bucket != "" && (*r.keyID == "") != (secret == "") {
		return nil, errors.New("-backup-access-key-id and its secret go together")
	}
	return backup.New(backup.Config{
		Bucket:           *r.bucket,
		Endpoint:         *r.endpoint,
		Region:           *r.region,
		AccessKeyID:      *r.keyID,
		SecretAccessKey:  secret,
		ForcePathStyle:   *r.pathStyle,
		ContentMD5:       *r.contentMD5,
		Dir:              *r.dir,
		Prefix:           *r.prefix,
		RetentionWindow:  *r.retention,
		SnapshotInterval: *r.snapshots,
		AsOf:             asOf,
		Logger:           log,
	})
}

// checkpoint is who checkpoints the WAL: Litestream while the database
// replicates, else the writer.
func checkpoint(m *backup.Manager) sqlite.Checkpoint {
	if m.Enabled() {
		return sqlite.CheckpointExternal
	}
	return sqlite.CheckpointWriter
}

// verifySchedule is the daily verification's first wait and retries; a
// provider's incidents last hours. Tests shorten it.
var verifySchedule = backup.VerifyOptions{
	FirstDelay: 10 * time.Minute,
	Retries:    []time.Duration{30 * time.Minute, 2 * time.Hour, 6 * time.Hour},
}

// replicate runs Litestream's snapshots and pruning, and the daily restore
// of the replica with integrity_check, until ctx ends. A replica that
// still fails after the retries is one ERROR line per run, the alert.
func replicate(ctx context.Context, m *backup.Manager, log *slog.Logger) {
	if !m.Enabled() {
		return
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		m.RunMaintenanceLoop(ctx, backup.MaintenanceOptions{})
	}()
	opts := verifySchedule
	opts.OnFail = func(failures []backup.VerifyFailure, span time.Duration) {
		f := failures[0]
		log.Error("backup: the replica does not restore", "replica", f.Name, "first", f.First, "last", f.Last, "attempts", f.Attempts, "span", span)
	}
	m.RunVerifyLoop(ctx, opts)
	<-done
}

// attachRetry is the first wait before Attach runs again; it doubles up
// to attachRetryMax. Tests shorten it.
var attachRetry, attachRetryMax = 10 * time.Second, 5 * time.Minute

// attachment is the replica's Attach, retried in the background until it
// succeeds or close.
type attachment struct {
	cancel   context.CancelFunc
	done     chan struct{}
	detach   func(context.Context) error
	attached atomic.Bool
}

func attachLater(m *backup.Manager, path string, log *slog.Logger) *attachment {
	ctx, cancel := context.WithCancel(context.Background())
	a := &attachment{cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(a.done)
		for wait := attachRetry; ; wait = min(2*wait, attachRetryMax) {
			detach, err := m.Attach(ctx, replicaName, path)
			if err == nil {
				a.detach = detach
				a.attached.Store(m.Enabled())
				return
			}
			if ctx.Err() != nil {
				return
			}
			log.Error("backup: attach failed, the database does not replicate", "err", err, "retry", wait)
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
		}
	}()
	return a
}

// close stops a pending Attach, or gives an attached replica its final sync.
func (a *attachment) close(ctx context.Context) error {
	a.cancel()
	<-a.done
	if a.detach == nil {
		return nil
	}
	return a.detach(ctx)
}

// openReplicated opens the database for a command that writes it beside
// the server or while it is stopped (account create, seed, demo mark). With
// replication on it restores a missing file first, so that no new database
// takes the replica's name, and leaves the checkpoints to Litestream: the
// command attaches nothing, since only one process may replicate, and the
// server's Litestream, now or at its next start, uploads what it wrote.
func openReplicated(ctx context.Context, path string, rf *replicaFlags, opts sqlite.Options) (*sqlite.DB, error) {
	m, err := rf.manager(slog.Default(), time.Time{})
	if err != nil {
		return nil, err
	}
	if err := restoreMissing(ctx, m, path); err != nil {
		return nil, err
	}
	if m.Enabled() {
		opts.Checkpoint = sqlite.CheckpointExternal
	}
	return sqlite.Open(ctx, path, opts)
}

// restoreMissing restores a missing database file from the replica. One it
// cannot restore stops the start, so no empty database takes its place.
func restoreMissing(ctx context.Context, m *backup.Manager, path string) error {
	if err := m.RestoreIfMissing(ctx, replicaName, path); err != nil {
		return fmt.Errorf("%s is missing and the replica does not restore it, so tickit does not start with an empty database in its place (docs/deploy.md, \"A replica that does not restore\"): %w", path, err)
	}
	return nil
}

// restoreCommand is "tickit restore": it writes the replica's latest state,
// or with -as-of the state the bucket held just before that time, to -db,
// which must not exist. -as-of reads object versions (backup.Config.AsOf):
// it is for a replica that a stolen key emptied or falsified, run with the
// read-only key, never the server's.
func restoreCommand(args []string) error {
	f := flags("restore")
	dbPath := f.String("db", "data/tickit.db", "where to write the restored database; it must not exist")
	var asOf time.Time
	f.Func("as-of", "read the bucket as it was just before this time, RFC 3339 (2026-12-22T04:10:00Z): its object versions, with a key that may read them", func(s string) (err error) {
		asOf, err = time.Parse(time.RFC3339, s)
		return err
	})
	rf := addReplicaFlags(f)
	if err := parse(f, args); err != nil {
		return err
	}
	for _, p := range []string{*dbPath, *dbPath + "-wal"} {
		if _, err := os.Lstat(p); err == nil {
			return fmt.Errorf("%s exists: restore into a path where no database is, or move it aside first", p)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	m, err := rf.manager(slog.Default(), asOf)
	if err != nil {
		return err
	}
	if !m.Enabled() {
		return errors.New("no replica configured: set -backup-bucket or -backup-dir")
	}
	if err := os.MkdirAll(filepath.Dir(*dbPath), 0o700); err != nil {
		return err
	}
	ctx := context.Background()
	if err := m.Restore(ctx, replicaName, *dbPath); err != nil {
		if errors.Is(err, backup.ErrNothingToRestore) {
			return fmt.Errorf("%s: nothing replicated under %q at that time", replicaName, *rf.prefix)
		}
		return err
	}
	if err := checkCopy(ctx, *dbPath); err != nil {
		return errors.Join(fmt.Errorf("restore %s: %w", *dbPath, err), os.Rename(*dbPath, *dbPath+".bad"))
	}
	slog.Info("restore", "db", *dbPath, "as_of", asOf, "replica", replicaName)
	return nil
}
