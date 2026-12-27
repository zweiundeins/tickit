// Package mcp is tickit's MCP endpoint (FR-154): the Model Context Protocol
// over streamable HTTP without sessions, whose tools call api.Service as
// the JSON routes of FR-151 do. Handler serves /mcp; web.New makes it
// beside /api/ when -api is on.
package mcp

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/zweiundeins/tickit/internal/api"
)

// Guard holds the per-token limits and the idempotency of FR-151.9 that
// the JSON routes use too.
type Guard interface {
	// Limit takes one call of class from the token's budget. Over the
	// limit it answers false and how long to wait.
	Limit(t api.Token, class api.Class) (wait time.Duration, ok bool)
	// Once runs fn for the caller's operation id (the idempotency key) at
	// most once per token: the same key with the same request answers the
	// kept successful answer, with another request an *api.Error with
	// CodeIdempotencyMismatch. fn gets a context the client's leaving does
	// not end.
	Once(ctx context.Context, c api.Caller, req api.Request, fn func(context.Context) api.Reply) (api.Reply, error)
}

// Authenticator turns a request's bearer token, the only credential
// (FR-151.2), into its caller, or the *api.Error to answer: 401, or 429
// with RetryAfter for an address that failed too often (FR-153.8).
// *api.Gate is one, shared with the JSON routes.
type Authenticator interface {
	Caller(r *http.Request) (api.Caller, error)
}

// Options configure Handler.
type Options struct {
	// BaseURL is the site's public URL, as api.ParseBaseURL answers it
	// (FR-151.15): every URL a tool answers starts with it, and an Origin
	// header must name its scheme and host. Without it, both take the
	// request's Host.
	BaseURL string
	// Version is the binary's version, sent as serverInfo.version.
	Version string
	// Secure says the site is served over HTTPS, for the issue URLs of
	// the write results when BaseURL is empty.
	Secure bool
	Logger *slog.Logger
	// Now is the clock, time.Now when nil.
	Now func() time.Time
	// MaxBody limits a request's body, 4 MiB when 0.
	MaxBody int64
	// Instructions are the instance's own, Markdown the operator wrote,
	// which the server's instructions end with (FR-157.6).
	Instructions string
}

// MaxInstructions is how long the instance's instructions may be.
const MaxInstructions = 8 << 10

// Instructions are the server's instructions with the instance's own
// under a heading "This instance", when there are any.
func Instructions(instance string) string {
	if instance = strings.TrimSpace(instance); instance == "" {
		return instructions + pageInstructions
	}
	return instructions + pageInstructions + "\n\n## This instance\n\n" + instance
}

type handler struct {
	svc   api.Service
	auth  Authenticator
	guard Guard
	opts  Options
	base  *url.URL
	// baseURL is BaseURL without a trailing slash.
	baseURL string
	inner   http.Handler
}

type tokenKey struct{}

// tokenExtra and siteExtra are where the token and the site's URL wait in
// auth.TokenInfo.Extra, the one value the SDK hands from the HTTP request
// to a tool handler.
const (
	tokenExtra = "tickit.token"
	siteExtra  = "tickit.site"
)

// Handler returns the handler of /mcp.
func Handler(svc api.Service, authn Authenticator, guard Guard, opts Options) http.Handler {
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.DiscardHandler)
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.MaxBody <= 0 {
		opts.MaxBody = sdk.DefaultMaxRequestBodyBytes
	}
	h := &handler{svc: svc, auth: authn, guard: guard, opts: opts}
	if opts.BaseURL != "" {
		if u, err := url.Parse(opts.BaseURL); err == nil && u.Host != "" {
			h.base = u
			h.baseURL = strings.TrimRight(opts.BaseURL, "/")
		}
	}
	read, full := h.server(false), h.server(true)
	stream := sdk.NewStreamableHTTPHandler(func(r *http.Request) *sdk.Server {
		if tok, _ := r.Context().Value(tokenKey{}).(api.Token); tok.Write {
			return full
		}
		return read
	}, &sdk.StreamableHTTPOptions{
		Stateless:    true,
		JSONResponse: true,
		// tickit runs behind a proxy on loopback; the Origin check and the
		// bearer token stand in for the SDK's Host check.
		DisableLocalhostProtection: true,
		MaxRequestBodyBytes:        opts.MaxBody,
		Logger:                     opts.Logger,
	})
	h.inner = auth.RequireBearerToken(func(_ context.Context, _ string, r *http.Request) (*auth.TokenInfo, error) {
		tok, ok := r.Context().Value(tokenKey{}).(api.Token)
		if !ok {
			return nil, auth.ErrInvalidToken
		}
		return &auth.TokenInfo{UserID: tok.Person.ID, Extra: map[string]any{tokenExtra: tok, siteExtra: h.site(r)}}, nil
	}, &auth.RequireBearerTokenOptions{AllowMissingExpiration: true})(stream)
	return h
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	if !h.sameSite(r) {
		writeError(w, &api.Error{Status: http.StatusForbidden, Code: api.CodeForbidden, Message: "Requests from other sites are refused."})
		return
	}
	c, err := h.auth.Caller(r)
	var e *api.Error
	if errors.As(err, &e) {
		if e.Status == http.StatusUnauthorized {
			w.Header().Set("WWW-Authenticate", "Bearer")
		}
		if e.RetryAfter > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(seconds(e.RetryAfter)))
		}
		writeError(w, e)
		return
	}
	if err != nil {
		h.opts.Logger.Error("mcp: authenticate", "err", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	tok := c.Token
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, h.opts.MaxBody))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		http.Error(w, "Request Entity Too Large", http.StatusRequestEntityTooLarge)
		return
	}
	if err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	// Batches, gone since 2025-06-18, would pass the edge's limit as one request.
	if b := bytes.TrimSpace(body); len(b) > 0 && b[0] == '[' {
		http.Error(w, "Batches are not supported.", http.StatusBadRequest)
		return
	}
	charge, err := chargesRead(body)
	if err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	if charge {
		if wait, ok := h.guard.Limit(tok, api.ClassRead); !ok {
			w.Header().Set("Retry-After", strconv.Itoa(seconds(wait)))
			writeError(w, rateLimited(wait))
			return
		}
	}
	r = r.WithContext(context.WithValue(r.Context(), tokenKey{}, tok))
	r.Body = io.NopCloser(bytes.NewReader(body))
	r.ContentLength = int64(len(body))
	h.inner.ServeHTTP(w, r)
}

// site is the site's URL: BaseURL with its path, else the request's host.
func (h *handler) site(r *http.Request) string {
	if h.base != nil {
		return h.baseURL
	}
	scheme := "http"
	if h.opts.Secure || r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// sameSite lets a request without Origin pass and one from this site.
func (h *handler) sameSite(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return true
	}
	u, err := url.Parse(o)
	if err != nil || u.Host == "" {
		return false
	}
	if h.base != nil {
		return strings.EqualFold(u.Scheme, h.base.Scheme) && strings.EqualFold(u.Host, h.base.Host)
	}
	return strings.EqualFold(u.Host, r.Host)
}

// errAmbiguous is a body whose method or id the limit and the SDK could
// read apart: a key twice, or in another case.
var errAmbiguous = errors.New("mcp: a key twice or in another case")

// chargesRead reports whether a body costs a read at the edge: every
// request but tools/call, whose tool takes its own class. Notifications
// and replies cost nothing. Its keys are read case-sensitively, as the
// SDK reads them, and a method or id key twice or in another case is
// errAmbiguous.
func chargesRead(body []byte) (bool, error) {
	d := json.NewDecoder(bytes.NewReader(body))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return false, nil // not an object: the SDK refuses it
	}
	seen := map[string]bool{}
	var method string
	var id bool
	for d.More() {
		t, err := d.Token()
		if err != nil {
			return false, nil
		}
		k, _ := t.(string)
		var v json.RawMessage
		if err := d.Decode(&v); err != nil {
			return false, nil
		}
		switch l := strings.ToLower(k); {
		case l != "method" && l != "id":
			continue
		case k != l || seen[l]:
			return false, errAmbiguous
		case l == "id":
			id = true
		default:
			json.Unmarshal(v, &method)
		}
		seen[k] = true
	}
	if method == "" || !id {
		return false, nil
	}
	return method != "tools/call", nil
}

func seconds(d time.Duration) int {
	return max(1, int(math.Ceil(d.Seconds())))
}

func rateLimited(wait time.Duration) *api.Error {
	return &api.Error{Status: http.StatusTooManyRequests, Code: api.CodeRateLimited,
		Message: "Too many requests. Try again in " + strconv.Itoa(seconds(wait)) + " s."}
}

// errorBody is the error of FR-151.8, with a conflict's issue beside it
// as get_issue gives it.
type errorBody struct {
	Error *api.Error `json:"error"`
	Issue *issueOut  `json:"issue,omitempty"`
}

var statusOf = map[string]int{
	api.CodeRefused:             http.StatusUnprocessableEntity,
	api.CodeConflict:            http.StatusConflict,
	api.CodeUnauthorized:        http.StatusUnauthorized,
	api.CodeForbidden:           http.StatusForbidden,
	api.CodeNotFound:            http.StatusNotFound,
	api.CodeIdempotencyMismatch: http.StatusUnprocessableEntity,
	api.CodeRateLimited:         http.StatusTooManyRequests,
	api.CodeInvalid:             http.StatusBadRequest,
}

// errorAnswer is errorAnswer with a failure of the server logged, as the
// client is told nothing of it.
func (h *handler) errorAnswer(req *sdk.CallToolRequest, err error) api.Reply {
	if !errors.As(err, new(*api.Error)) && !errors.Is(err, context.Canceled) {
		tok, _ := tokenOf(req)
		h.opts.Logger.Error("mcp: a tool failed", "tool", req.Params.Name, "token", tok.ID, "err", err)
	}
	return errorAnswer(err)
}

// errorAnswer is the answer of an *api.Error; any other error is a
// failure no client is told about, status 500 without a body.
func errorAnswer(err error) api.Reply {
	var e *api.Error
	if !errors.As(err, &e) {
		return api.Reply{Status: http.StatusInternalServerError}
	}
	status := e.Status
	if status == 0 {
		status = statusOf[e.Code]
	}
	if status == 0 {
		status = http.StatusUnprocessableEntity
	}
	body := errorBody{Error: e}
	if e.Issue != nil {
		i := markupIssue(*e.Issue)
		body.Issue = &i
	}
	b, _ := json.Marshal(body)
	return api.Reply{Status: status, Body: b}
}

func writeError(w http.ResponseWriter, e *api.Error) {
	a := errorAnswer(e)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(a.Status)
	w.Write(a.Body)
}

// newOp is the operation id of a write without an idempotency key.
func newOp() string { return "mcp-" + rand.Text() }
