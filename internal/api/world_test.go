package api_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zweiundeins/lith/sqlite"
	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/api"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tabs"
	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/web/webtest"
)

// fakeAuth maps bearer strings to tokens: the tests' Authenticator.
type fakeAuth struct {
	mu     sync.Mutex
	tokens map[string]api.Token
	calls  int
}

func (f *fakeAuth) Authenticate(_ context.Context, bearer string, _ time.Time) (api.Token, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	t, ok := f.tokens[bearer]
	if !ok {
		return api.Token{}, api.ErrUnauthorized
	}
	return t, nil
}

// fakeFailures counts failures per address and makes one wait once told.
type fakeFailures struct {
	mu    sync.Mutex
	fails map[string]int
	wait  time.Duration
}

func (f *fakeFailures) Wait(addr string, _ time.Time) time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fails[addr] >= 3 {
		return f.wait
	}
	return 0
}

func (f *fakeFailures) Fail(addr string, _ time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fails[addr]++
}

// world is a server with the API on and its data: a closed project SEC
// of owner's, with member as Member; an open project OPN of owner's; and
// other, an account without a role, who reads OPN alone.
type world struct {
	t       *testing.T
	e       *webtest.Env
	h       *api.Handler
	auth    *fakeAuth
	fails   *fakeFailures
	p       map[string]people.Person
	ids     map[string]string
	options worldOptions
}

type worldOptions struct {
	now     func() time.Time
	service func(*api.Svc) api.Service
}

const (
	tokOwner    = "tk_owner"
	tokMember   = "tk_member"
	tokOther    = "tk_other"
	tokReadOnly = "tk_readonly"
)

func newWorld(t *testing.T, o worldOptions) *world {
	t.Helper()
	w := &world{t: t, auth: &fakeAuth{tokens: map[string]api.Token{}}, fails: &fakeFailures{fails: map[string]int{}, wait: 15 * time.Minute},
		p: map[string]people.Person{}, ids: map[string]string{}, options: o}
	w.e = webtest.StartWith(t, webtest.Options{API: func(db *sqlite.DB, wr *writer.Writer, log *slog.Logger) http.Handler {
		cfg := api.Config{DB: db, W: wr, Auth: w.auth, Failures: w.fails, Log: log, Now: o.now}
		if o.service != nil {
			cfg.Service = o.service(api.NewSvc(api.SvcConfig{DB: db, W: wr, Now: o.now}))
		}
		h, err := api.New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		w.h = h
		return h
	}})
	at := time.Now().Add(-time.Hour)
	for _, name := range []string{"owner", "member", "other"} {
		id := people.NewAccountID()
		w.e.Do(t, people.CreateAccount{ID: id, Email: name + "@example.com", Username: name, FullName: "The " + name, Role: people.NoRole,
			PasswordHash: hash(), At: at})
		w.p[name] = people.Person{ID: id, Kind: people.Account, Name: "The " + name, Role: people.NoRole}
	}
	w.auth.tokens[tokOwner] = api.Token{ID: "t1", Person: w.p["owner"], Write: true}
	w.auth.tokens[tokMember] = api.Token{ID: "t2", Person: w.p["member"], Write: true}
	w.auth.tokens[tokOther] = api.Token{ID: "t3", Person: w.p["other"], Write: true}
	w.auth.tokens[tokReadOnly] = api.Token{ID: "t4", Person: w.p["owner"]}
	by := w.by("owner")
	w.e.Do(t, tracker.CreateProject{By: by, ID: w.nid("sec"), Key: "SEC", Name: "Secret", Lead: w.p["owner"].ID})
	w.e.Do(t, writer.Func(func(tx *writer.Tx) error {
		return access.SetMember(tx, access.ProjectScope(w.ids["sec"]), w.p["member"].ID, access.Member, w.p["owner"].ID, at)
	}))
	w.e.Do(t, tracker.CreateProject{By: by, ID: w.nid("opn"), Key: "OPN", Name: "Open", Lead: w.p["owner"].ID, Open: true})
	w.e.Do(t, tracker.CreateIssue{By: by, ID: w.nid("sec1"), Project: w.ids["sec"], Type: tracker.Task, Summary: "A secret"})
	w.e.Do(t, tracker.CreateIssue{By: by, ID: w.nid("epic"), Project: w.ids["opn"], Type: tracker.Epic, Summary: "The epic"})
	w.e.Do(t, tracker.CreateIssue{By: by, ID: w.nid("story"), Project: w.ids["opn"], Type: tracker.Story, Summary: "The story",
		Description: tracker.PlainDoc("Some text"), Parent: w.ids["epic"], Assignee: w.p["owner"].ID, Labels: []string{"api"}})
	w.e.Do(t, tracker.LinkIssues{By: by, Issue: w.ids["story"], Type: tracker.RelatesTo, Other: w.ids["sec1"]})
	w.e.Do(t, tracker.LinkIssues{By: by, Issue: w.ids["story"], Type: tracker.Blocks, Other: w.ids["epic"]})
	w.e.Do(t, tracker.AddComment{By: w.by("other"), ID: w.nid("comment"), Issue: w.ids["story"], Body: tracker.PlainDoc("A comment")})
	return w
}

// hash is one argon2id hash for every account of the tests.
var hash = sync.OnceValue(func() string {
	h, err := people.HashPassword("correct horse battery")
	if err != nil {
		panic(err)
	}
	return h
})

func (w *world) nid(name string) string {
	w.ids[name] = tracker.NewID()
	return w.ids[name]
}

func (w *world) by(name string) tabs.By {
	return tabs.By{Actor: w.p[name], Op: tracker.NewID(), At: time.Now()}
}

// call sends a request with a bearer token ("" for none) and returns the
// answer and its body.
func (w *world) call(method, path, token, body string, header ...string) (*http.Response, string) {
	w.t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, w.e.URL+path, r)
	if err != nil {
		w.t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		w.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

// get reads a JSON answer into v and fails unless its status is want.
func (w *world) get(path, token string, want int, v any) http.Header {
	w.t.Helper()
	res, body := w.call("GET", path, token, "")
	if res.StatusCode != want {
		w.t.Fatalf("GET %s: %d %s", path, res.StatusCode, body)
	}
	if v != nil {
		if err := json.Unmarshal([]byte(body), v); err != nil {
			w.t.Fatalf("GET %s: %v in %s", path, err, body)
		}
	}
	return res.Header
}

// errorOf is the error of an answer's body (FR-151.8).
func errorOf(t *testing.T, body string) api.Error {
	t.Helper()
	var e struct {
		Error api.Error `json:"error"`
	}
	if err := json.Unmarshal([]byte(body), &e); err != nil {
		t.Fatalf("%v in %s", err, body)
	}
	return e.Error
}
