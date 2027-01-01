// Command tickit serves tickit, an issue tracker and wiki for several
// people at once: one binary, one SQLite file.
//
//	tickit [serve] [flags]       run the server (the default)
//	tickit backup [flags]        copy the database while the server runs, and keep the newest copies
//	tickit restore [flags]       restore the database from its replica into a new file (-as-of: the bucket as it was then)
//	tickit account create [flags] make a staff account; the password comes from TICKIT_PASSWORD or stdin
//	tickit seed [flags]          write the demo's seed into a new database (-force empties one first)
//	tickit demo mark|unmark [flags] mark a stopped server's database as a demo's, or as not one
//	tickit migrations-pending [flags] print how many migrations the database has not had yet
//	tickit --version             print the version
//
// Every flag can also come from the environment: -db from TICKIT_DB, -addr
// from TICKIT_ADDR. The command line wins. No setting is a secret, so
// none has a default that would be one (NFR-05).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/zweiundeins/lith/backup"
	"github.com/zweiundeins/lith/edge"
	"github.com/zweiundeins/lith/events"
	"github.com/zweiundeins/lith/live"
	"github.com/zweiundeins/lith/prom"
	"github.com/zweiundeins/lith/sqlite"
	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/api"
	"github.com/zweiundeins/tickit/internal/demo"
	"github.com/zweiundeins/tickit/internal/docnodes"
	"github.com/zweiundeins/tickit/internal/mcp"
	"github.com/zweiundeins/tickit/internal/notify"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/recent"
	"github.com/zweiundeins/tickit/internal/tabs"
	"github.com/zweiundeins/tickit/internal/tokens"
	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/web"
	"github.com/zweiundeins/tickit/internal/wiki"
	"github.com/zweiundeins/tickit/migrations"
)

// version is set at build time: -ldflags "-X main.version=v1.2.3".
var version string

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "--version" || os.Args[1] == "-version") {
		fmt.Println("tickit", buildVersion())
		return
	}
	cmd, args := "serve", os.Args[1:]
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	var err error
	switch cmd {
	case "serve":
		err = serve(args)
	case "backup":
		err = backupCopy(args)
	case "restore":
		err = restoreCommand(args)
	case "account":
		err = account(args)
	case "seed":
		err = seedCommand(args)
	case "demo":
		err = demoCommand(args)
	case "migrations-pending":
		err = migrationsPending(args, os.Stdout)
	default:
		err = fmt.Errorf("unknown command %q: serve, backup, restore, account, seed, demo or migrations-pending", cmd)
	}
	if err != nil {
		slog.Error(cmd, "err", err)
		os.Exit(1)
	}
}

// parts are the projectors and upcasters of every domain package, for the
// one event store: append each area's here.
func parts() []events.Part {
	var p []events.Part
	p = append(p, tracker.Parts()...)
	p = append(p, notify.Parts()...)
	p = append(p, wiki.Parts()...)
	return p
}

// serveOptions are the settings of serve that decide which parts of
// tickit run, parsed in one place (serveFlags).
type serveOptions struct {
	// Demo runs the public demo (DM-12): guests, the seed of an empty
	// database, the nightly reset, moderation, the caps and the notice.
	Demo bool
	// Operator names who runs an instance without the demo, and how to
	// reach them (DM-12.6, NFR-05): required without -demo.
	Operator string
	// API serves the JSON API, MCP and personal tokens (FR-151, FR-153,
	// FR-154); never with the demo (FR-151.1).
	API bool
	// MCPInstructions is a Markdown file the MCP server's instructions end
	// with, under "This instance" (FR-157.6); Instructions its text, which
	// check reads.
	MCPInstructions string
	Instructions    string
	// BaseURL is the site's public URL, which the API's and MCP's
	// absolute URLs start with (FR-151.15); check normalises it.
	BaseURL string
}

// serveFlags adds the flags of serveOptions to f; check them with check
// once f is parsed.
func serveFlags(f *flag.FlagSet) *serveOptions {
	o := &serveOptions{}
	f.BoolVar(&o.Demo, "demo", false, "run the public demo: guests, the seed of an empty database, the nightly reset, moderation, the caps and the demo notice; without it every page needs a login")
	f.BoolVar(&o.API, "api", false, "serve the JSON API under /api/v1/ and /mcp, and personal tokens on /account (FR-151, FR-153, FR-154); not with -demo")
	f.StringVar(&o.Operator, "operator", "", "who runs this tickit and how to reach them, as the login and privacy pages show it (required without -demo)")
	f.StringVar(&o.MCPInstructions, "mcp-instructions", "", "a Markdown file of at most 8 KB that the MCP server's instructions end with, under \"This instance\" (FR-157.6); needs -api")
	f.StringVar(&o.BaseURL, "base-url", "", "the site's public URL, such as https://tickit.example.com or http://intranet:7106/tickit, which the API's and MCP's links start with (FR-151.15); the request's host when empty")
	return o
}

// check completes o once the flags are parsed: without the demo the
// operator is required (DM-12.6), and the API is refused with the demo,
// where strangers write the text an API client would read (FR-151.1).
// -dev has no say in either, so a development server runs both modes.
func (o *serveOptions) check() error {
	o.Operator = strings.TrimSpace(o.Operator)
	if o.Demo && o.API {
		return errors.New("-api cannot run with -demo: on the demo, strangers write the issue text an API client would read")
	}
	if !o.Demo && o.Operator == "" {
		return errors.New("without -demo, set -operator (TICKIT_OPERATOR): who runs this tickit and how to reach them, as the login and privacy pages show it")
	}
	if o.BaseURL != "" {
		u, err := api.ParseBaseURL(o.BaseURL)
		if err != nil {
			return err
		}
		o.BaseURL = u
	}
	if o.MCPInstructions != "" {
		if !o.API {
			return errors.New("-mcp-instructions needs -api: without it there is no MCP server")
		}
		b, err := os.ReadFile(o.MCPInstructions)
		switch {
		case err != nil:
			return fmt.Errorf("-mcp-instructions: %w", err)
		case len(b) > mcp.MaxInstructions:
			return fmt.Errorf("-mcp-instructions: %s has %d bytes, more than %d", o.MCPInstructions, len(b), mcp.MaxInstructions)
		case !utf8.Valid(b):
			return fmt.Errorf("-mcp-instructions: %s is not UTF-8", o.MCPInstructions)
		}
		o.Instructions = string(b)
	}
	return nil
}

// mode is the mode as the log line at start names it (DM-12.9).
func (o *serveOptions) mode() string {
	if o.Demo {
		return "demo"
	}
	return "private"
}

func serve(args []string) error { return serveWith(context.Background(), args, hooks{}) }

// hooks let a test in this package watch a server it runs in process. The
// zero value is a real run.
// shutdownTimeout is how long requests may run once the server stops.
// Tests shorten it.
var shutdownTimeout = 10 * time.Second

type hooks struct {
	log     io.Writer         // the log, instead of stderr
	started func(*web.Server) // called once the server listens
}

func serveWith(ctx context.Context, args []string, hk hooks) error {
	f := flags("serve")
	opts := serveFlags(f)
	addr := f.String("addr", "127.0.0.1:7105", "listen on host:port, or on a Unix socket as unix:/path (go tool task dev uses 127.0.0.1:8080)")
	metricsAddr := f.String("metrics", "127.0.0.1:7205", "serve Prometheus metrics on this loopback host:port, empty for none; a socket systemd passes as \"metrics\" goes first")
	dbPath := f.String("db", "data/tickit.db", "the SQLite database")
	synchronous := f.String("synchronous", "NORMAL", "NORMAL (a power loss can undo up to about 35 s of commits), or FULL (one fsync per batch, loses none)")
	streams := f.Int("streams", 200, "how many streams may be open at once; more get 503")
	sessionTTL := f.Duration("session-ttl", people.DefaultSessionTTL, "how long a login lasts")
	secure := f.Bool("secure", false, "served over HTTPS: a __Host- cookie and HSTS")
	dev := f.Bool("dev", false, "development: serve the static files as written, not minified; the mode still comes from -demo or -operator")
	debugLog := f.Bool("debug", false, "log at debug level")
	pageLimits := f.String("limits", "demo", "a page's size limits: demo (200 KB, 2,000 blocks) for the public demo, private (1 MB, 10,000 blocks) for a private instance (PI-18)")
	rf := addReplicaFlags(f)
	if err := parse(f, args); err != nil {
		return err
	}
	if err := opts.check(); err != nil {
		return err
	}
	switch *pageLimits {
	case "demo", "private":
		docnodes.UsePrivateLimits(*pageLimits == "private")
	default:
		return fmt.Errorf("-limits is demo or private, not %q", *pageLimits)
	}
	level := slog.LevelInfo
	if *debugLog {
		level = slog.LevelDebug
	}
	out := io.Writer(os.Stderr)
	if hk.log != nil {
		out = hk.log
	}
	log := slog.New(slog.NewTextHandler(out, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(log)
	if err := loopback(*metricsAddr); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	replicas, err := rf.manager(log, time.Time{})
	if err != nil {
		return err
	}

	store, err := events.New(parts()...)
	if err != nil {
		return err
	}
	tracker.Bind(store)
	wiki.Bind(store)
	// A lost disk gets the replica's state before the open creates a file.
	if err := restoreMissing(ctx, replicas, *dbPath); err != nil {
		return err
	}
	db, err := sqlite.Open(ctx, *dbPath, sqlite.Options{
		Synchronous: *synchronous,
		Migrations:  migrations.FS,
		Readers:     runtime.GOMAXPROCS(0) + 4, // the render workers hold one each, GETs need the rest
		Checkpoint:  checkpoint(replicas),
	})
	if err != nil {
		return err
	}
	if err := demoDatabase(ctx, db, opts.Demo); err != nil {
		return errors.Join(err, db.Close())
	}
	hub := live.New(live.Options{Read: db.R, MaxStreams: *streams, MaxStreamsPerClient: web.MaxStreamsPerAddr, HeartbeatSignal: "_ping", Log: log,
		OnTick: func(d time.Duration) { tickSeconds.Observe(d.Seconds()) }, Stopping: web.Stopping})
	w, err := writer.New(db, writer.Options{OnCommit: hub.Changed, Log: log})
	if err != nil {
		return errors.Join(err, db.Close())
	}
	// The first sync runs beside the server, so a failing or slow replica
	// never keeps it from listening (NFR-73).
	att := attachLater(replicas, *dbPath, log)
	// The writer drains, the replica gets its final sync, then the file closes.
	closeDB := func() error {
		err := w.Close()
		err = errors.Join(err, att.close(context.Background()))
		return errors.Join(err, db.Close())
	}
	notify.Bind(w) // the reactions' commands
	runner := events.NewRunner(store, db, w, events.Options{Log: log})
	var ln, metricsLn net.Listener
	site, err := web.New(web.Config{DB: db, W: w, Hub: hub, Store: store, Log: log, Dev: *dev, Secure: *secure, SessionTTL: *sessionTTL, Projectors: runner.Stats,
		Demo: opts.Demo, Operator: opts.Operator, API: opts.API, MCPInstructions: opts.Instructions, BaseURL: opts.BaseURL, Version: buildVersion(), MaxStreams: *streams})
	if err == nil {
		ln, err = listen(*addr)
	}
	if err == nil {
		if metricsLn, err = metricsListener(*metricsAddr); err != nil {
			ln.Close()
			err = fmt.Errorf("metrics: %w", err)
		}
	}
	if err != nil {
		return errors.Join(err, closeDB())
	}

	var writerUp, hubUp, runnerUp atomic.Bool
	ready := &edge.Ready{Log: log}
	ready.Add("database", func(ctx context.Context) error {
		var one int
		return db.R.QueryRowContext(ctx, "SELECT 1").Scan(&one)
	})
	ready.Add("writer", running(&writerUp)) // never the writer itself: a probe must not queue behind it
	ready.Add("hub", running(&hubUp))
	ready.Add("events", running(&runnerUp))
	ready.Add("static", site.Static().Warmed) // until then, a file not compressed yet waits for it
	mux := http.NewServeMux()
	mux.Handle("GET /healthz", edge.Health(buildVersion()))
	mux.Handle("GET /readyz", ready)
	mux.Handle("/", inFlight(*streams).Handler(site.Handler())) // probes skip the edge: no cookie, no log line

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		// A body that does not arrive ends here, read or not; streams have
		// none, and an upload moves its own deadline (edge.Upload).
		ReadTimeout: 15 * time.Second,
		IdleTimeout: 2 * time.Minute,
		ErrorLog:    slog.NewLogLogger(log.Handler(), slog.LevelWarn),
		// No WriteTimeout: a stream gives each of its writes a deadline, and
		// edge.BoundWrites the other answers.
		MaxHeaderBytes: MaxHeaderBytes, // Go's 1 MB would let a few hundred requests take the memory
	}

	// The writer runs until Close, so actions still write while the HTTP
	// server drains. Cancelling the hub's context ends every stream at once.
	writerUp.Store(true)
	go func() {
		w.Run(context.Background())
		writerUp.Store(false)
	}()
	hubCtx, stopHub := context.WithCancel(context.Background())
	defer stopHub()
	hubDone := make(chan struct{})
	hubUp.Store(true)
	go func() {
		defer close(hubDone)
		defer hubUp.Store(false)
		if err := hub.Run(hubCtx); err != nil {
			log.Error("render loop", "err", err)
			stop()
		}
	}()
	// The events runner keeps the projections current, on a context of
	// its own: it stops before the writer closes.
	runCtx, stopRunner := context.WithCancel(context.Background())
	defer stopRunner()
	runnerDone := make(chan struct{})
	runnerUp.Store(true)
	go func() {
		defer close(runnerDone)
		defer runnerUp.Store(false)
		if err := runner.Run(runCtx); err != nil {
			log.Error("events runner", "err", err) // e.g. a projector's table is missing
			stop()
		}
	}()
	if opts.Demo { // DM-13.2: an empty database is seeded and marked
		if err := seedIfEmpty(ctx, db, w, site.Demo(), log); err != nil {
			log.Error("seed", "err", err)
		}
	}
	var jobs sync.WaitGroup
	jobs.Go(func() { sweep(ctx, w, site.Tokens(), log) })
	jobs.Go(site.Tokens().Follow(ctx, w))
	jobs.Go(func() { site.WikiJobs(ctx) })
	jobs.Go(func() { site.PresenceJobs(ctx) })        // who turned away (MP-02.4)
	jobs.Go(func() { replicate(ctx, replicas, log) }) // snapshots, pruning, the daily restore (NFR-73)
	if opts.Demo {
		jobs.Go(func() { site.Demo().Run(ctx) }) // the nightly reset (DM-03)
	}
	isDemo, derr := demo.IsDemo(ctx, db.R)
	if derr != nil {
		log.Warn("read whether the database is a demo's", "err", derr)
	}

	var metricsSrv *http.Server
	metricsAt := *metricsAddr
	if metricsLn != nil {
		metricsAt = metricsLn.Addr().String()
		metricsSrv = metricsServer(w, hub, runner, store, site, replicas, att, log)
		go metricsSrv.Serve(metricsLn)
	}

	served := make(chan error, 1)
	go func() { served <- srv.Serve(edge.BoundWrites(ln, 0)) }()
	if hk.started != nil {
		hk.started(site)
	}
	if !replicas.Enabled() {
		log.Warn("no replication: a lost disk loses the database (set -backup-bucket)")
	}
	log.Info("serving", "addr", *addr, "metrics", metricsAt, "db", *dbPath, "version", buildVersion(), "mode", opts.mode(), "demo_db", isDemo, "replicated", replicas.Enabled()) // DM-12.9
	select {
	case err = <-served:
	case <-ctx.Done():
	}
	stop() // the jobs end; a second signal kills the process

	log.Info("shutting down")
	stopHub() // 1. every stream ends, so Shutdown does not wait for them
	sctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(sctx); err != nil { // 2. actions finish, and still reach the writer
		log.Warn("shutdown", "err", err)
	}
	if metricsSrv != nil {
		metricsSrv.Shutdown(sctx)
	}
	jobs.Wait()
	// The API tokens' last uses (FR-151.14), on a context of their own:
	// a Shutdown that ran out of time has spent sctx.
	uctx, ucancel := context.WithTimeout(context.Background(), 5*time.Second)
	if err := w.Do(uctx, site.Tokens().Uses()); err != nil {
		log.Warn("token uses", "err", err)
	}
	ucancel()
	<-hubDone
	stopRunner() // 3. the projectors stop, before the writer closes
	<-runnerDone
	return errors.Join(err, closeDB()) // 4. the writer applies what is queued; 5. the replica gets its final sync; 6. the database closes
}

// demoDatabase refuses to run the demo on a database with content that is
// not a demo's (DM-13.2); an empty one the demo seeds and marks.
func demoDatabase(ctx context.Context, db *sqlite.DB, on bool) error {
	if !on {
		return nil
	}
	isDemo, err := demo.IsDemo(ctx, db.R)
	if err != nil || isDemo {
		return err
	}
	empty, err := demo.Empty(ctx, db.R)
	if err != nil {
		return err
	}
	if !empty {
		return fmt.Errorf("-demo: %w; it holds content, so the demo would delete it at the next reset", demo.ErrNotDemo)
	}
	return nil
}

func running(up *atomic.Bool) func(context.Context) error {
	return func(context.Context) error {
		if !up.Load() {
			return errors.New("not running")
		}
		return nil
	}
}

// MaxHeaderBytes is the most of a request's headers the server reads (431
// beyond). A page sends 10 KB at most: a list's 4 KB query, also as Referer.
const MaxHeaderBytes = 32 << 10

// loopback refuses a metrics address that is not on loopback: the
// numbers are for the host's Prometheus, not for the public.
func loopback(addr string) error {
	if addr == "" {
		return nil
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("-metrics %q: %w", addr, err)
	}
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return fmt.Errorf("-metrics %q: serve metrics on a loopback address only", addr)
	}
	return nil
}

// inFlight caps the requests open at once, one count for the pages, the
// static files, the API and MCP. People behind one address share its part,
// and a browser asks for up to 100 files at once over HTTP/2, so it is well
// over the streams one address may hold.
func inFlight(streams int) *edge.InFlight {
	return &edge.InFlight{Max: streams + 500, PerClient: 16 * web.MaxStreamsPerAddr}
}

// metricsListener is the socket that systemd passes as "metrics"
// (deploy/tickit-metrics.socket), else one on addr, or nil without either.
func metricsListener(addr string) (net.Listener, error) {
	if ln, err := edge.Inherited("metrics"); ln != nil || err != nil || addr == "" {
		return ln, err
	}
	return net.Listen("tcp", addr)
}

// tickSeconds are the render loop's ticks (NFR-35): the time from a
// commit to its frame is the wait for the next tick plus one of these.
var tickSeconds = prometheus.NewHistogram(prometheus.HistogramOpts{Namespace: "tickit", Name: "tick_seconds",
	Help:    "How long each tick that rendered views took.",
	Buckets: []float64{0.001, 0.002, 0.005, 0.01, 0.02, 0.03, 0.05, 0.075, 0.1, 0.2, 0.5}})

// debugHandlers adds pprof to the metrics listener in a binary built with
// -tags pprof (pprof.go), for load tests; never in the deployed one.
var debugHandlers func(*http.ServeMux)

// metricsServer serves Prometheus' text format at /metrics: the Go
// runtime, the process, lith's writer, hub, stream budget, event store and
// runner, the replica's (tickit_backup_*, enabled 0 without replication,
// attached 0 until the first sync)
// and tickit's own numbers (NFR-76).
func metricsServer(w *writer.Writer, hub *live.Hub, runner *events.Runner, store *events.Store, site *web.Server, replicas *backup.Manager, att *attachment, log *slog.Logger) *http.Server {
	reg := prometheus.NewRegistry()
	reg.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		prom.New("tickit", prom.Sources{Writer: w, Hub: hub, Events: runner, Store: store}),
		tickSeconds,
		replicas.Collector("tickit"),
		prometheus.NewGaugeFunc(prometheus.GaugeOpts{
			Namespace: "tickit", Name: "backup_attached", Help: "1 once the database replicates, 0 while its first sync fails or runs.",
		}, func() float64 {
			if att.attached.Load() {
				return 1
			}
			return 0
		}),
		prometheus.NewGaugeFunc(prometheus.GaugeOpts{
			Namespace: "tickit", Name: "build_info", Help: "1, labelled with the running version.",
			ConstLabels: prometheus.Labels{"version": buildVersion()},
		}, func() float64 { return 1 }),
	)
	reg.MustRegister(site.Collectors()...)
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{ErrorLog: slog.NewLogLogger(log.Handler(), slog.LevelWarn)}))
	if debugHandlers != nil {
		debugHandlers(mux)
	}
	return metricsHTTP(mux)
}

// metricsWrite is how long the metrics server takes to answer one request;
// a binary built with -tags pprof lifts it for profiles of any length.
var metricsWrite = 30 * time.Second

// metricsHTTP is the metrics listener's server: a scrape that does not
// arrive or is not read holds no connection for long.
func metricsHTTP(h http.Handler) *http.Server {
	return &http.Server{Handler: h, ReadTimeout: 5 * time.Second, WriteTimeout: metricsWrite, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: MaxHeaderBytes}
}

// sweep keeps the tables that grow bounded, every hour: the rows of tabs
// gone for 3 days, expired login sessions, the old security log, old
// notifications (FR-117), old views (FR-59.1), old op ids, long expired
// API tokens and the API's kept answers (FR-151.9); it stores the tokens'
// last uses (FR-151.14).
func sweep(ctx context.Context, w *writer.Writer, auth *tokens.Auth, log *slog.Logger) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		now := time.Now()
		for _, cmd := range []writer.Command{tabs.Sweep{At: now}, people.Sweep{At: now}, notify.Sweep{At: now}, recent.Sweep{At: now}, demo.SweepBlocks{At: now}, tokens.Sweep{At: now}, auth.Uses(), writer.PruneOnce(24 * time.Hour), api.Prune(now)} {
			if err := w.Do(ctx, cmd); err != nil && ctx.Err() == nil {
				log.Warn("sweep", "err", err)
			}
		}
	}
}

// backupCopy writes a consistent copy of the database (VACUUM INTO, safe while
// the server runs), checks it, and deletes the oldest copies beyond -keep.
// A copy that fails the check is kept as .bad, and no copy is deleted.
func backupCopy(args []string) error {
	f := flags("backup")
	dbPath := f.String("db", "data/tickit.db", "the SQLite database")
	dir := f.String("backups", "data/backups", "the directory of the copies")
	keep := f.Int("keep", 30, "how many copies to keep")
	if err := parse(f, args); err != nil {
		return err
	}
	if *keep < 1 {
		return errors.New("-keep must be 1 or more")
	}
	if _, err := os.Stat(*dbPath); err != nil {
		return err // sqlite.Open would create an empty database
	}
	if err := os.MkdirAll(*dir, 0o700); err != nil {
		return err
	}
	ctx := context.Background()
	db, err := sqlite.Open(ctx, *dbPath, sqlite.Options{Readers: 1, ReadOnly: true}) // no write connection beside the server's
	if err != nil {
		return err
	}
	defer db.Close()
	to := filepath.Join(*dir, "tickit-"+time.Now().UTC().Format("20060102T150405Z")+".db")
	if err := db.Backup(ctx, to); err != nil {
		return err
	}
	if err := checkCopy(ctx, to); err != nil {
		return errors.Join(fmt.Errorf("backup %s: %w", to, err), os.Rename(to, to+".bad"))
	}
	copies, err := filepath.Glob(filepath.Join(*dir, "tickit-*.db"))
	if err != nil {
		return err
	}
	slices.Sort(copies) // oldest first: the names hold the time
	for _, old := range copies[:max(0, len(copies)-*keep)] {
		if err := os.Remove(old); err != nil {
			return err
		}
	}
	slog.Info("backup", "to", to, "copies", min(len(copies), *keep))
	return nil
}

// listen opens host:port, or unix:/path: a Unix socket for a proxy that runs
// as another user, for the socket's group only (0660), in a directory that
// decides who may enter.
func listen(addr string) (net.Listener, error) {
	path, ok := strings.CutPrefix(addr, "unix:")
	if !ok {
		return net.Listen("tcp", addr)
	}
	os.Remove(path) // left by a process that did not exit cleanly
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o660); err != nil {
		ln.Close()
		return nil, err
	}
	return ln, nil
}

func flags(name string) *flag.FlagSet {
	f := flag.NewFlagSet(name, flag.ExitOnError)
	f.Usage = func() {
		fmt.Fprintf(f.Output(), "usage: tickit %s [flags]\n\nEach flag can also be set in the environment, -db as TICKIT_DB.\n\n", name)
		f.PrintDefaults()
	}
	return f
}

// parse reads the flags, then takes each one the command line left out from
// the environment: -addr from TICKIT_ADDR, -db from TICKIT_DB.
func parse(f *flag.FlagSet, args []string) error {
	if err := f.Parse(args); err != nil {
		return err
	}
	given := map[string]bool{}
	f.Visit(func(fl *flag.Flag) { given[fl.Name] = true })
	var errs []error
	f.VisitAll(func(fl *flag.Flag) {
		key := "TICKIT_" + strings.ToUpper(strings.ReplaceAll(fl.Name, "-", "_"))
		if v, ok := os.LookupEnv(key); ok && !given[fl.Name] {
			if err := fl.Value.Set(v); err != nil {
				errs = append(errs, fmt.Errorf("%s=%q: %w", key, v, err))
			}
		}
	})
	return errors.Join(errs...)
}

// buildVersion is version, or else the commit the binary was built from.
func buildVersion() string {
	if version != "" {
		return version
	}
	rev, dirty := "dev", ""
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, s := range bi.Settings {
			switch {
			case s.Key == "vcs.revision" && len(s.Value) >= 12:
				rev = s.Value[:12]
			case s.Key == "vcs.modified" && s.Value == "true":
				dirty = "-dirty"
			}
		}
	}
	return rev + dirty
}
