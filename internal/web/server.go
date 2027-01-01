// Package web serves tickit: its pages, the one stream of every tab, and
// the actions under POST /cmd/. Each area registers its routes and views
// in a file of its own (routes_<area>.go), with the helpers of action.go
// (actions), render.go (pages) and stream.go (views and presence).
// Handler puts the edge around them.
package web

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/zweiundeins/lith/datastar"
	"github.com/zweiundeins/lith/edge"
	"github.com/zweiundeins/lith/events"
	"github.com/zweiundeins/lith/live"
	"github.com/zweiundeins/lith/minify"
	"github.com/zweiundeins/lith/sqlite"
	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/api"
	"github.com/zweiundeins/tickit/internal/demo"
	"github.com/zweiundeins/tickit/internal/demo/words"
	"github.com/zweiundeins/tickit/internal/mcp"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tokens"
	"github.com/zweiundeins/tickit/internal/ui"
)

//go:embed static
var staticFiles embed.FS

// Config is what the server serves and how.
type Config struct {
	DB    *sqlite.DB
	W     *writer.Writer
	Hub   *live.Hub
	Store *events.Store // the event store of every domain's parts
	Log   *slog.Logger
	// Dev serves the static files as written, not minified.
	Dev bool
	// Secure is for HTTPS: a __Host- cookie and HSTS.
	Secure bool
	// SessionTTL is how long a login lasts (FR-124.1), 24 hours when zero.
	SessionTTL time.Duration
	// Projectors are the events runner's stats, which the demo's reset
	// waits on (demo.Config.Projectors); nil without a runner.
	Projectors func() events.Stats
	// Demo runs tickit as the public demo (DM-12): guests, the nightly
	// reset and "Reset now", moderation, reports, the word list, the
	// caps, the demo notice and the demo's privacy page. Without it every
	// page needs a login (DM-14) and those parts are not registered.
	Demo bool
	// Operator is who runs an instance without the demo, with a contact:
	// the login and privacy pages name them (DM-12.6).
	Operator string
	// StreamWait is how long an action waits for its tab's stream to open
	// before it answers 409 (DefaultStreamWait when zero, negative: no
	// wait): a page posts some actions as it loads, while its stream opens.
	StreamWait time.Duration
	// MaxStreams is the hub's live.Options.MaxStreams. Streams of people
	// without a login share a part of it (guestPool), so that accounts
	// keep the rest; zero leaves them the hub's cap alone.
	MaxStreams int
	// API serves the JSON API under /api/v1/ and /mcp (FR-151, FR-154)
	// outside the session, and the personal tokens on /account and their
	// revocation on /admin (FR-153); without it /api/ and /mcp answer 404.
	API bool
	// APITokens checks the API's bearer tokens; the server's personal
	// tokens (Tokens) when nil.
	APITokens api.Checker
	// APIConfig changes the API's config before it is built, for tests.
	APIConfig func(*api.Config)
	// Version is the binary's version, MCP's serverInfo.version.
	Version string
	// MCPInstructions end the MCP server's instructions (FR-157.6).
	MCPInstructions string
	// BaseURL is the site's public URL (api.ParseBaseURL), which every
	// absolute URL of the API and MCP starts with (FR-151.15); the
	// request's Host when empty.
	BaseURL string
}

// DefaultStreamWait is Config.StreamWait when it is zero.
const DefaultStreamWait = 2 * time.Second

// Server holds what the handlers share.
type Server struct {
	db       *sqlite.DB
	w        *writer.Writer
	hub      *live.Hub
	store    *events.Store
	log      *slog.Logger
	static   *edge.Static
	files    fs.FS    // the embedded static files, before edge.Static
	fonts    []string // URLs of the fonts a page preloads
	sessions edge.Sessions
	secure   bool
	ttl      time.Duration
	wait     time.Duration // Config.StreamWait

	limits   *limits         // the rate limits of actions (DM-04)
	signIn   *edge.Limiter   // logins and logouts per address (NFR-09.1)
	streams  *streamLimits   // streams opened per address (NFR-41)
	pacing   *paceLimits     // /pace, /ack and /alive (pace.go, alive.go)
	open     *openStreams    // the open streams (alive.go)
	guests   *guestPool      // the streams of guests and visitors (stream.go)
	aliveFor time.Duration   // AliveTimeout as the server started
	loginGap time.Duration   // LoginCheck as the server started
	lockout  *people.Lockout // failed logins per email and address (NFR-09.2)
	metrics  *metrics
	projects *projectsCache // the home page's projects and open counts
	counts   *countsCache   // the dashboards' counts by status and day
	lists    *listsCache    // the issue lists on pages (routes_embed.go)

	mux     *http.ServeMux
	probes  []string // a URL of every GET route, for the test that GET never writes (NFR-06)
	actions []string // the pattern of every action, for the security tests (NFR-01, NFR-03)
	views   *ViewRegistry
	demo    *demo.Demo   // the reset, caps and blocks (routes_demo.go); nil without the demo
	api     *api.Handler // Config.API, nil without
	apiH    http.Handler // /api/, outside the session (FR-151.2)
	mcpH    http.Handler // /mcp, outside the session (FR-154)
	tokens  *tokens.Auth
	app     *appFiles // the manifest, the service worker and the offline page (pwa.go)
	// demoOn: the server runs the demo's parts (Config.Demo).
	demoOn   bool
	operator string
}

// New returns the server of cfg's database, writer and hub, with every
// area's routes and views registered.
func New(cfg Config) (*Server, error) {
	if cfg.DB == nil || cfg.W == nil || cfg.Hub == nil {
		return nil, errors.New("web: a server needs a database, a writer and a hub")
	}
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	if cfg.SessionTTL <= 0 {
		cfg.SessionTTL = people.DefaultSessionTTL
	}
	if cfg.StreamWait == 0 {
		cfg.StreamWait = DefaultStreamWait
	}
	files, err := fs.Sub(staticFiles, "static")
	if err != nil {
		return nil, err
	}
	var opts []edge.StaticOption
	if !cfg.Dev {
		opts = append(opts, edge.Minify(minify.Bytes))
	}
	static, err := edge.NewStatic(files, "/static/", opts...)
	if err != nil {
		return nil, err
	}
	// Datastar with Rocket, lith's build of Starbase's patches.
	static.Add("vendor/datastar-rocket.js", datastar.JS())
	// lith's newest-frame.js, which the page loads after Datastar.
	js, err := fs.ReadFile(live.Scripts, live.NewestFrame)
	if err != nil {
		return nil, err
	}
	static.Add("lith/"+live.NewestFrame, js)
	// The one stylesheet of every page and the favicon (docs/design-system.md).
	css, err := BundleCSS(files, static.URL)
	if err != nil {
		return nil, fmt.Errorf("web: the stylesheet bundle: %w", err)
	}
	static.Add(Bundle, css)
	static.Add(Mark, []byte(ui.MarkSVG()))
	app, err := newAppFiles(static, cfg.Dev)
	if err != nil {
		return nil, fmt.Errorf("web: the installed app's files: %w", err)
	}
	var fonts []string
	for _, f := range Fonts {
		fonts = append(fonts, static.URL(f))
	}
	s := &Server{
		db: cfg.DB, w: cfg.W, hub: cfg.Hub, store: cfg.Store, log: cfg.Log, static: static, files: files, fonts: fonts,
		sessions: edge.Sessions{Secure: cfg.Secure},
		secure:   cfg.Secure,
		ttl:      cfg.SessionTTL,
		wait:     max(0, cfg.StreamWait),
		limits:   newLimits(),
		signIn:   edge.NewLimiter(0.5, 10), // 30 a minute, 10 at once
		streams:  newStreamLimits(),
		pacing:   newPaceLimits(),
		open:     newOpenStreams(),
		guests:   newGuestPool(cfg.MaxStreams, cfg.Demo),
		aliveFor: AliveTimeout,
		loginGap: LoginCheck,
		lockout:  people.NewLockout(),
		metrics:  newMetrics(cfg.DB),
		projects: newProjectsCache(cfg.Hub),
		counts:   newCountsCache(cfg.Hub),
		lists:    &listsCache{hub: cfg.Hub},
		mux:      http.NewServeMux(),
		views:    newViewRegistry(),
		tokens:   tokens.NewAuth(cfg.DB.R, cfg.Demo),
		apiH:     api.Off(),
		mcpH:     api.Off(),
		demoOn:   cfg.Demo,
		operator: cfg.Operator,
		app:      app,
	}
	if cfg.API {
		var check api.Checker = s.tokens
		if cfg.APITokens != nil {
			check = cfg.APITokens
		}
		c := api.Config{DB: cfg.DB, W: cfg.W, Tokens: check, Log: cfg.Log, Demo: cfg.Demo, BaseURL: cfg.BaseURL, Secure: cfg.Secure}
		if cfg.APIConfig != nil {
			cfg.APIConfig(&c)
		}
		if s.api, err = api.New(c); err != nil {
			return nil, err
		}
		s.apiH = s.api
		s.mcpH = mcp.Handler(s.api.Service(), s.api.Gate(), mcp.APIGuard(s.api.Guard()),
			mcp.Options{Version: cfg.Version, Logger: cfg.Log, MaxBody: api.MaxBody, Secure: cfg.Secure, Instructions: cfg.MCPInstructions, BaseURL: cfg.BaseURL})
	}
	// DM-06.4 is the demo's. The switch is process-wide, since commands in tracker, wiki and people call words.Blocked.
	words.Use(cfg.Demo)
	if cfg.Demo {
		if s.demo, err = demo.New(demo.Config{DB: cfg.DB, W: cfg.W, Log: cfg.Log, Changed: cfg.Hub.Changed, MarkAll: cfg.Hub.MarkAll,
			Projectors: cfg.Projectors, OnReset: s.metrics.reset}); err != nil {
			return nil, err
		}
	}
	s.register()
	return s, nil
}

// Tokens resolves the API's bearer tokens (api.Authenticator) and limits
// an address's failures; cmd/tickit's sweep stores its last uses.
func (s *Server) Tokens() *tokens.Auth { return s.tokens }

// API is the JSON API's routes, nil without Config.API: /mcp shares
// their Service, Guard and Gate.
func (s *Server) API() *api.Handler { return s.api }

// Demo is the demo's reset, caps and blocks: cmd/tickit runs its schedule.
// It is nil without the demo.
func (s *Server) Demo() *demo.Demo { return s.demo }

// DemoOn reports whether the server runs the demo's parts (Config.Demo).
func (s *Server) DemoOn() bool { return s.demoOn }

// moderates reports whether p moderates: a demo's part (DM-12.5).
func (s *Server) moderates(p people.Person) bool {
	return s.demoOn && access.SiteCan(p, access.Moderate)
}

// register calls every area's registration, each in its own file, so that
// areas add routes and views without touching another's file.
func (s *Server) register() {
	s.routesCore()
	s.routesTracker()
	s.routesBoard()
	s.routesIssues()
	s.routesSearch()
	s.routesWiki()
	s.routesSpace()
	s.routesExport()
	s.routesEditor()
	s.routesInline()
	s.routesEmbed()
	s.routesDescription()
	s.routesImages()
	s.routesNotify()
	s.routesPeople()
	s.routesDashboards()
	s.routesAdmin()
	if s.demoOn { // gone, not hidden, without the demo (DM-12.3)
		s.routesModeration()
		s.routesDemo()
	}
	s.routesDesign()
	s.routesApp()
	if s.api != nil {
		s.routesTokens()
	}
}

// get registers a GET route. probes are URLs that reach it, for the test
// that GET never writes (NFR-06); a pattern without wildcards is its own.
func (s *Server) get(pattern string, h http.Handler, probes ...string) {
	path, ok := strings.CutPrefix(pattern, "GET ")
	if !ok {
		panic("web: " + pattern + " is no GET pattern")
	}
	if len(probes) == 0 {
		if strings.Contains(strings.ReplaceAll(path, "{$}", ""), "{") {
			panic("web: " + pattern + " needs a probe URL")
		}
		probes = []string{strings.ReplaceAll(path, "{$}", "")}
	}
	s.mux.Handle(pattern, h)
	s.probes = append(s.probes, probes...)
}

// post registers an action. Every change is a POST under /cmd/, where the
// edge's CSRF check wants Datastar's header (NFR-02, NFR-03).
func (s *Server) post(pattern string, h http.HandlerFunc) {
	if !strings.HasPrefix(pattern, "POST /cmd/") {
		panic("web: " + pattern + " is no action: POST /cmd/...")
	}
	s.mux.HandleFunc(pattern, h)
	s.actions = append(s.actions, pattern)
}

// Routes returns the handlers without the edge.
func (s *Server) Routes() http.Handler { return s.mux }

// Probes are a URL of every GET route, for the test that GET never writes.
func (s *Server) Probes() []string { return s.probes }

// Actions are the patterns of every action, as registered with post.
func (s *Server) Actions() []string { return slices.Clone(s.actions) }

// Handler returns the routes behind the edge: the session, the actor,
// the CSRF check, the security headers, compression, recovery and the log
// of requests. The static files skip the session and the actor: their
// answers are public and immutable, and a cookie on one would go to
// everyone a shared cache gives it to. /healthz and /readyz stay outside
// it (cmd/tickit). The manifest, the service worker and the offline page
// skip them as /static/ does (FR-160.6). /api/ and /mcp skip them too, and the CSRF check: they
// take a bearer token alone, never a cookie (NFR-03.2).
func (s *Server) Handler() http.Handler {
	// Recovery inside the actor's middleware: the error page's shell is theirs.
	h := s.recoverPages(s.mux)
	if !s.demoOn {
		h = s.loginGate(h)
	}
	h = people.Middleware(s.db, s.log, s.demoOn)(h)
	h = s.sessions.Handler(h) // inside CSRF: a refused request gets no cookie
	h = edge.CSRF{Datastar: []string{"POST /cmd/", "POST /pace", "POST /ack", "POST /alive"}}.Handler(h)
	h = edge.SecurityHeaders{CSP: csp(), HSTS: s.secure}.Handler(h)
	h = noIndex(h)
	h = edge.Compress(h)
	h = edge.Recover(requestLog(s.log), h)
	h = edge.LogRequests(requestLog(s.log), h)

	static := noIndex(edge.SecurityHeaders{CSP: csp(), HSTS: s.secure}.Handler(s.static))
	static = edge.LogRequests(requestLog(s.log), edge.Recover(requestLog(s.log), static))
	apiH := noIndex(edge.SecurityHeaders{CSP: csp(), HSTS: s.secure}.Handler(s.apiH))
	// No compression: it would weaken the issues' ETags (FR-151.7).
	apiH = edge.LogRequests(requestLog(s.log), edge.Recover(requestLog(s.log), apiH))
	mux := http.NewServeMux()
	mux.Handle("GET /static/", static) // precompressed by edge.Static
	// The installed app's files are as public as /static/ (FR-160.6).
	for path, f := range map[string]http.Handler{ManifestPath: s.app.manifest, WorkerPath: s.app.worker, OfflinePath: s.app.offline} {
		app := edge.Compress(noIndex(edge.SecurityHeaders{CSP: csp(), HSTS: s.secure}.Handler(f)))
		mux.Handle("GET "+path, edge.LogRequests(requestLog(s.log), edge.Recover(requestLog(s.log), app)))
	}
	mux.Handle("/api/", apiH)
	mux.Handle("/api", apiH)
	mcpH := noIndex(edge.SecurityHeaders{CSP: csp(), HSTS: s.secure}.Handler(s.mcpH))
	mux.Handle("/mcp", edge.LogRequests(requestLog(s.log), edge.Recover(requestLog(s.log), mcpH)))
	mux.Handle("/", h)
	return mux
}

// Static is the static files, for cmd/tickit's readiness check
// (edge.Static.Warmed).
func (s *Server) Static() *edge.Static { return s.static }

// noIndex keeps search engines out of what visitors write (DM-09.1).
func noIndex(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		next.ServeHTTP(w, r)
	})
}
