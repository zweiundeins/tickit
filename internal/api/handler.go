package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/zweiundeins/lith/edge"
	"github.com/zweiundeins/lith/sqlite"
	"github.com/zweiundeins/lith/writer"
)

// The JSON routes of FR-151 under /api/v1/. web.Handler mounts them beside
// /static/, outside the session, the actor and the CSRF check (NFR-03.2):
// a request authenticates with its bearer token alone, gets no cookie and
// no CORS headers.

// Prefix is where the routes are.
const Prefix = "/api/v1/"

// MaxBody is how large a write's body may be.
const MaxBody = 1 << 20

// Config is what the routes serve.
type Config struct {
	DB *sqlite.DB
	W  *writer.Writer
	// Tokens checks bearer tokens (internal/tokens); nil authenticates
	// none.
	Tokens Checker
	// Service answers the calls; NewSvc of DB and W when nil.
	Service Service
	// Guard limits and keeps answers; NewGuard of DB and W when nil.
	Guard *Guard
	Log   *slog.Logger
	// Now is the clock, time.Now when nil.
	Now func() time.Time
	// Demo is SvcConfig.Demo, for the Service made here.
	Demo bool
	// BaseURL is the site's public URL (ParseBaseURL), the server of the
	// OpenAPI description (FR-151.15); none when empty.
	BaseURL string
	// Secure says the site is served over HTTPS, for the upload URLs
	// when BaseURL is empty.
	Secure bool
}

// Handler serves the routes.
type Handler struct {
	gate   *Gate
	svc    Service
	guard  *Guard
	log    *slog.Logger
	now    func() time.Time
	mux    *http.ServeMux
	routes []string
	// openapi is the description this Handler serves.
	openapi json.RawMessage
	baseURL string
	secure  bool
	uploads uploadLimits
}

// New returns the routes of cfg.
func New(cfg Config) (*Handler, error) {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	if cfg.Service == nil || cfg.Guard == nil {
		if cfg.DB == nil || cfg.W == nil {
			return nil, errors.New("api: the routes need a database and a writer")
		}
	}
	if cfg.Service == nil {
		cfg.Service = NewSvc(SvcConfig{DB: cfg.DB, W: cfg.W, Now: cfg.Now, Demo: cfg.Demo})
	}
	if cfg.Guard == nil {
		cfg.Guard = NewGuard(cfg.DB, cfg.W, cfg.Now)
	}
	h := &Handler{gate: NewGate(cfg.Tokens, cfg.Log, cfg.Now), svc: cfg.Service, guard: cfg.Guard, log: cfg.Log, now: cfg.Now, mux: http.NewServeMux(),
		openapi: openAPIAt(strings.TrimRight(cfg.BaseURL, "/")), baseURL: strings.TrimRight(cfg.BaseURL, "/"), secure: cfg.Secure, uploads: newUploadLimits()}
	h.register()
	return h, nil
}

// Guard is the routes' limits and idempotency, for the MCP tools.
func (h *Handler) Guard() *Guard { return h.guard }

// Service is the routes' Service, for the MCP tools.
func (h *Handler) Service() Service { return h.svc }

// Routes are the patterns of every route, as registered.
func (h *Handler) Routes() []string { return slices.Clone(h.routes) }

func (h *Handler) register() {
	h.mux.HandleFunc("GET "+Prefix+"openapi.json", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, h.openapi)
	})
	h.routes = append(h.routes, "GET "+Prefix+"openapi.json")
	h.read("GET "+Prefix+"me", h.me)
	h.read("GET "+Prefix+"projects", h.projects)
	h.read("GET "+Prefix+"projects/{key}/people", h.people)
	h.read("GET "+Prefix+"projects/{key}/sprints", h.sprints)
	h.read("GET "+Prefix+"projects/{key}/components", h.components)
	h.read("GET "+Prefix+"issues", h.issues)
	h.read("GET "+Prefix+"issues/{key}", h.issue)
	h.read("GET "+Prefix+"issues/{key}/comments", h.comments)
	h.read("GET "+Prefix+"issues/{key}/history", h.history)
	h.read("GET "+Prefix+"activity", h.activity)
	h.write("POST "+Prefix+"projects", ClassCreate, h.createProject)
	h.write("POST "+Prefix+"issues", ClassCreate, h.createIssue)
	h.write("PATCH "+Prefix+"issues/{key}", ClassWrite, h.updateIssue)
	h.write("POST "+Prefix+"issues/{key}/transitions", ClassWrite, h.transition)
	h.write("POST "+Prefix+"issues/{key}/comments", ClassWrite, h.addComment)
	h.write("POST "+Prefix+"issues/{key}/links", ClassWrite, h.link)
	h.write("DELETE "+Prefix+"issues/{key}/links", ClassWrite, h.unlink)
	h.write("PUT "+Prefix+"projects/{key}/issues/by-ref/{ref...}", ClassWrite, h.upsertIssue) // FR-157.4
	h.registerPages()
	h.registerCategories() // FR-159.4
	h.registerStatuses()   // FR-157.10
	h.registerImages()     // FR-151.16
}

// read registers a read: authenticated, limited by ClassRead.
func (h *Handler) read(pattern string, fn func(http.ResponseWriter, *http.Request, Caller)) {
	h.routes = append(h.routes, routeName(pattern))
	h.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		c, ok := h.caller(w, r)
		if !ok {
			return
		}
		if e := h.guard.Limit(c.Token, ClassRead); e != nil {
			h.fail(w, e)
			return
		}
		fn(w, r, c)
	})
}

// write registers a write: authenticated, refused to a read-only token
// before anything runs (FR-151.3), limited by its class, its body read
// whole and run through Guard.Once with the Idempotency-Key.
func (h *Handler) write(pattern string, class Class, fn func(context.Context, *http.Request, Caller, []byte) Reply) {
	h.writeWith(pattern, class, true, fn)
}

// writeWith is write; with keep false the answer is never kept and
// Idempotency-Key is ignored, for an answer that holds a secret.
func (h *Handler) writeWith(pattern string, class Class, keep bool, fn func(context.Context, *http.Request, Caller, []byte) Reply) {
	h.routes = append(h.routes, routeName(pattern))
	h.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		c, ok := h.caller(w, r)
		if !ok {
			return
		}
		if !c.Token.Write {
			h.fail(w, &Error{Status: http.StatusForbidden, Code: CodeForbidden, Message: "This token may only read."})
			return
		}
		if e := h.guard.Limit(c.Token, class); e != nil {
			h.fail(w, e)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxBody))
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				h.fail(w, &Error{Status: http.StatusRequestEntityTooLarge, Code: CodeInvalid, Message: "The body is too large."})
				return
			}
			h.fail(w, invalid("", "The body did not arrive."))
			return
		}
		route := r.Method + " " + r.URL.EscapedPath()
		c.Op = r.Header.Get("Idempotency-Key")
		if !keep {
			c.Op = ""
		}
		req := Request{Route: route, Body: body, IfMatch: r.Header.Get("If-Match")}
		reply, err := h.guard.Once(r.Context(), c, req, func(ctx context.Context, c Caller) Reply {
			return fn(ctx, r, c, body)
		})
		if err != nil {
			h.fail(w, err)
			return
		}
		if reply.Replayed {
			w.Header().Set("Idempotent-Replayed", "true")
		}
		h.send(w, reply)
	})
}

// routeName is a pattern as the OpenAPI document names its path: {ref...}
// is {ref}.
func routeName(pattern string) string { return strings.ReplaceAll(pattern, "...}", "}") }

// ServeHTTP answers every path under /api/: an unknown one 404, a known
// one with another method 405.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if _, pattern := h.mux.Handler(r); pattern == "" {
		var allow []string
		for _, m := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
			probe := r.Clone(r.Context())
			probe.Method = m
			if _, p := h.mux.Handler(probe); p != "" {
				allow = append(allow, m)
			}
		}
		if len(allow) > 0 {
			w.Header().Set("Allow", strings.Join(allow, ", "))
			sendError(w, &Error{Status: http.StatusMethodNotAllowed, Code: CodeInvalid, Message: "This route takes " + strings.Join(allow, ", ") + "."})
			return
		}
		sendError(w, notFound("The route"))
		return
	}
	h.mux.ServeHTTP(w, r)
}

// Off answers every path under /api/ with 404: the API without -api
// (FR-151.1).
func Off() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sendError(w, notFound("The route"))
	})
}

// unauthorized is the one answer to a call without a valid token
// (FR-151.2).
var unauthorized = &Error{Status: http.StatusUnauthorized, Code: CodeUnauthorized, Message: "A valid bearer token is required."}

// MaxToken is how long a bearer token may be before it is not one.
const MaxToken = 256

// Checker authenticates a bearer token sent from a client address and
// limits the address's failures (FR-153.8): a valid token passes, a bad
// one is ErrUnauthorized counted against the address, or ErrBlocked while
// it waits. *tokens.Auth is one.
type Checker interface {
	Check(ctx context.Context, bearer, addr string, now time.Time) (Token, error)
}

// ErrBlocked is a Checker's answer to a bad token from an address that
// failed too often.
var ErrBlocked = errors.New("api: too many failed authentications from this address")

// BlockedWait is the Retry-After of a blocked address: people.Lockout's
// wait, as the tokens use it.
const BlockedWait = 15 * time.Minute

// Gate authenticates a request by its bearer token and nothing else
// (FR-151.2): a cookie never counts. The JSON routes and /mcp share one.
type Gate struct {
	tokens Checker
	log    *slog.Logger
	now    func() time.Time
}

// NewGate returns the gate of a Checker; tokens nil authenticates none,
// now nil is time.Now.
func NewGate(tokens Checker, log *slog.Logger, now func() time.Time) *Gate {
	if tokens == nil {
		tokens = noTokens{}
	}
	if log == nil {
		log = slog.Default()
	}
	if now == nil {
		now = time.Now
	}
	return &Gate{tokens: tokens, log: log, now: now}
}

type noTokens struct{}

func (noTokens) Check(context.Context, string, string, time.Time) (Token, error) {
	return Token{}, ErrUnauthorized
}

// Caller is who calls with r: the 401 or 429 to answer (an *Error,
// for WriteError) when the token does not authenticate or the address
// waits.
func (g *Gate) Caller(r *http.Request) (Caller, error) {
	scheme, bearer, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	bearer = strings.TrimSpace(bearer)
	if !ok || !strings.EqualFold(scheme, "Bearer") || bearer == "" || len(bearer) > MaxToken {
		return Caller{}, unauthorized
	}
	now := g.now()
	t, err := g.tokens.Check(r.Context(), bearer, edge.ClientKey(r), now)
	switch {
	case errors.Is(err, ErrBlocked):
		return Caller{}, &Error{Status: http.StatusTooManyRequests, Code: CodeRateLimited, Message: "Too many requests with tokens that do not authenticate.", RetryAfter: BlockedWait}
	case errors.Is(err, ErrUnauthorized):
		return Caller{}, unauthorized
	case err != nil:
		return Caller{}, fmt.Errorf("api: authenticate: %w", err)
	}
	return Caller{Token: t, At: now}, nil
}

// Gate is the routes' gate, for /mcp.
func (h *Handler) Gate() *Gate { return h.gate }

func (h *Handler) caller(w http.ResponseWriter, r *http.Request) (Caller, bool) {
	c, err := h.gate.Caller(r)
	if err != nil {
		h.fail(w, err)
		return Caller{}, false
	}
	return c, true
}

// WriteError answers an error as FR-151.8 says: an *Error with its
// status, code and headers (WWW-Authenticate, Retry-After), any other
// error as a bare 500.
func WriteError(w http.ResponseWriter, err error) { sendError(w, asError(err)) }

// fail answers an error (FR-151.8); one that is no *Error is logged and
// answered 500.
func (h *Handler) fail(w http.ResponseWriter, err error) {
	var e *Error
	if !errors.As(err, &e) {
		if !errors.Is(err, context.Canceled) {
			h.log.Error("api", "err", err)
		}
	}
	sendError(w, asError(err))
}

// send answers a reply, with the ETag of an issue it holds.
func (h *Handler) send(w http.ResponseWriter, r Reply) {
	if r.Status >= 500 {
		h.log.Error("api: a write failed", "status", r.Status, "err", r.Err)
	}
	if r.RetryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int((r.RetryAfter+time.Second-1)/time.Second)))
	}
	if v := versionOf(r.Body); v != "" && r.Status < 300 {
		w.Header().Set("ETag", `"`+v+`"`)
	}
	writeRaw(w, r.Status, r.Body)
}

// versionOf is the version of the issue a body holds, "" for none.
func versionOf(body []byte) string {
	var v struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(body, &v) != nil {
		return ""
	}
	return v.Version
}

func sendError(w http.ResponseWriter, e *Error) {
	if e.Status == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", "Bearer")
	}
	if e.RetryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int((e.RetryAfter+time.Second-1)/time.Second)))
	}
	writeRaw(w, e.Status, errorBody(e))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		sendError(w, asError(err))
		return
	}
	writeRaw(w, status, b)
}

func writeRaw(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	w.Write(body)
}

// answer answers a read's result or its error.
func (h *Handler) answer(w http.ResponseWriter, v any, err error) {
	if err != nil {
		h.fail(w, err)
		return
	}
	if i, ok := v.(Issue); ok {
		w.Header().Set("ETag", `"`+i.Version+`"`)
	}
	writeJSON(w, http.StatusOK, v)
}

// The reads.

func (h *Handler) projects(w http.ResponseWriter, r *http.Request, c Caller) {
	list, err := h.svc.Projects(r.Context(), c, ProjectQuery{Repo: r.URL.Query().Get("repo"), Category: r.URL.Query().Get("category")})
	h.answer(w, struct {
		Projects []Project `json:"projects"`
	}{list}, err)
}

func (h *Handler) me(w http.ResponseWriter, r *http.Request, c Caller) {
	m, err := h.svc.Me(r.Context(), c)
	h.answer(w, m, err)
}

func (h *Handler) people(w http.ResponseWriter, r *http.Request, c Caller) {
	list, err := h.svc.People(r.Context(), c, r.PathValue("key"))
	h.answer(w, struct {
		People []Person `json:"people"`
	}{list}, err)
}

func (h *Handler) sprints(w http.ResponseWriter, r *http.Request, c Caller) {
	list, err := h.svc.Sprints(r.Context(), c, r.PathValue("key"))
	h.answer(w, struct {
		Sprints []Sprint `json:"sprints"`
	}{list}, err)
}

func (h *Handler) components(w http.ResponseWriter, r *http.Request, c Caller) {
	list, err := h.svc.Components(r.Context(), c, r.PathValue("key"))
	h.answer(w, struct {
		Components []Component `json:"components"`
	}{list}, err)
}

func (h *Handler) issues(w http.ResponseWriter, r *http.Request, c Caller) {
	q := IssueQuery{Params: url.Values{}}
	for k, v := range r.URL.Query() {
		switch k {
		case "limit":
			n, err := strconv.Atoi(v[0])
			if err != nil || n < 1 {
				h.fail(w, invalid("limit", "The limit is a number from 1 to 100."))
				return
			}
			q.Limit = n
		case "cursor":
			q.Cursor = v[0]
		default:
			q.Params[k] = v
		}
	}
	page, err := h.svc.Issues(r.Context(), c, q)
	h.answer(w, page, err)
}

func (h *Handler) issue(w http.ResponseWriter, r *http.Request, c Caller) {
	o := DefaultIssue
	for _, p := range []struct {
		name string
		n    *int
	}{{"comments", &o.Comments}, {"history", &o.History}} {
		name, n := p.name, p.n
		if v := r.URL.Query().Get(name); v != "" {
			i, err := strconv.Atoi(v)
			if err != nil {
				h.fail(w, invalid(name, name+" is a number from 0 to 50."))
				return
			}
			*n = i
		}
	}
	i, err := h.svc.Issue(r.Context(), c, r.PathValue("key"), o)
	h.answer(w, i, err)
}

func (h *Handler) comments(w http.ResponseWriter, r *http.Request, c Caller) {
	page, err := h.svc.Comments(r.Context(), c, r.PathValue("key"), r.URL.Query().Get("cursor"))
	h.answer(w, page, err)
}

func (h *Handler) history(w http.ResponseWriter, r *http.Request, c Caller) {
	page, err := h.svc.History(r.Context(), c, r.PathValue("key"), r.URL.Query().Get("cursor"))
	h.answer(w, page, err)
}

func (h *Handler) activity(w http.ResponseWriter, r *http.Request, c Caller) {
	v := r.URL.Query()
	q := ActivityQuery{Cursor: v.Get("cursor"), Project: v.Get("project")}
	if s := v.Get("since"); s != "" {
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			h.fail(w, invalid("since", "since is a time in RFC 3339, such as 2026-12-01T00:00:00Z."))
			return
		}
		q.Since = t
	}
	page, err := h.svc.Activity(r.Context(), c, q)
	h.answer(w, page, err)
}

// The writes: each parses its body into the contract's type and calls
// the Service in Guard.Once.

// decode reads a JSON object into v, unknown fields refused.
func decode(body []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(body))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		var typed *json.UnmarshalTypeError
		switch {
		case errors.As(err, &typed) && typed.Field == "":
			return invalid("", "The body is not a JSON object.")
		case errors.As(err, &typed):
			return invalid(typed.Field, fmt.Sprintf("%s has the wrong type.", typed.Field))
		case strings.HasPrefix(err.Error(), "json: unknown field "):
			f := strings.Trim(strings.TrimPrefix(err.Error(), "json: unknown field "), `"`)
			return invalid(f, "There is no field "+f+".")
		}
		return invalid("", "The body is not a JSON object.")
	}
	if _, err := d.Token(); err != io.EOF {
		return invalid("", "The body holds more than one JSON value.")
	}
	return nil
}

func (h *Handler) createProject(ctx context.Context, r *http.Request, c Caller, body []byte) Reply {
	var in NewProject
	if err := decode(body, &in); err != nil {
		return ReplyOf(0, nil, err)
	}
	p, err := h.svc.CreateProject(ctx, c, in)
	return ReplyOf(http.StatusCreated, p, err)
}

func (h *Handler) createIssue(ctx context.Context, r *http.Request, c Caller, body []byte) Reply {
	var in NewIssue
	if err := decode(body, &in); err != nil {
		return ReplyOf(0, nil, err)
	}
	i, err := h.svc.CreateIssue(ctx, c, in)
	return ReplyOf(http.StatusCreated, i, err)
}

func (h *Handler) updateIssue(ctx context.Context, r *http.Request, c Caller, body []byte) Reply {
	var fields map[string]json.RawMessage
	if err := decode(body, &fields); err != nil || fields == nil {
		return ReplyOf(0, nil, invalid("", "The body is a JSON object of the fields to change."))
	}
	in := IssuePatch{Fields: map[string]json.RawMessage{}, IfMatch: r.Header.Get("If-Match")}
	for k, v := range fields {
		switch {
		case k == "description_replace":
			if err := json.Unmarshal(v, &in.DescriptionReplace); err != nil {
				return ReplyOf(0, nil, invalid(k, "description_replace is true or false."))
			}
		case slices.Contains(PatchFields, k):
			in.Fields[k] = v
		default:
			return ReplyOf(0, nil, invalid(k, "There is no field "+k+" to change."))
		}
	}
	i, err := h.svc.UpdateIssue(ctx, c, r.PathValue("key"), in)
	return ReplyOf(http.StatusOK, i, err)
}

func (h *Handler) transition(ctx context.Context, r *http.Request, c Caller, body []byte) Reply {
	var in TransitionIn
	if err := decode(body, &in); err != nil {
		return ReplyOf(0, nil, err)
	}
	in.IfMatch = r.Header.Get("If-Match")
	i, err := h.svc.Transition(ctx, c, r.PathValue("key"), in)
	return ReplyOf(http.StatusOK, i, err)
}

func (h *Handler) addComment(ctx context.Context, r *http.Request, c Caller, body []byte) Reply {
	var in CommentIn
	if err := decode(body, &in); err != nil {
		return ReplyOf(0, nil, err)
	}
	cm, err := h.svc.AddComment(ctx, c, r.PathValue("key"), in)
	return ReplyOf(http.StatusCreated, cm, err)
}

func (h *Handler) link(ctx context.Context, r *http.Request, c Caller, body []byte) Reply {
	var in LinkIn
	if err := decode(body, &in); err != nil {
		return ReplyOf(0, nil, err)
	}
	i, err := h.svc.Link(ctx, c, r.PathValue("key"), in)
	return ReplyOf(http.StatusCreated, i, err)
}

func (h *Handler) unlink(ctx context.Context, r *http.Request, c Caller, body []byte) Reply {
	var in LinkIn
	if err := decode(body, &in); err != nil {
		return ReplyOf(0, nil, err)
	}
	i, err := h.svc.Unlink(ctx, c, r.PathValue("key"), in)
	return ReplyOf(http.StatusOK, i, err)
}
