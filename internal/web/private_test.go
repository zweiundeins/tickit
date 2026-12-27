package web_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tabs"
	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/web"
	"github.com/zweiundeins/tickit/internal/web/webtest"
)

// startPrivate serves tickit without the demo (DM-12).
func startPrivate(t *testing.T) *webtest.Env {
	return webtest.StartWith(t, webtest.Options{Private: true})
}

// demoOnly are the actions and pages that only the demo has (DM-12.3).
var demoOnly = []string{
	"POST /cmd/moderation/act", "POST /cmd/moderation/block", "POST /cmd/moderation/unblock", "POST /cmd/moderation/dismiss",
	"POST /cmd/report", "POST /cmd/admin/reset", "POST /cmd/pages/hide",
}

var demoPages = []string{"/moderation", "/admin/guests", "/admin/demo", "/comments/x/hidden"}

// DM-12.3: without the demo its routes are not registered: the actions,
// the pages and the views of moderation, reports and the reset are gone,
// for a site admin too, and every other action is the demo's.
func TestPrivateRoutes(t *testing.T) {
	d, p := webtest.Start(t), startPrivate(t)
	demo, private := d.Server.Actions(), p.Server.Actions()
	for _, a := range demoOnly {
		if !slices.Contains(demo, a) {
			t.Errorf("the demo has no %s", a)
		}
		if slices.Contains(private, a) {
			t.Errorf("without the demo, %s is registered", a)
		}
	}
	for _, a := range private {
		if !slices.Contains(demo, a) {
			t.Errorf("%s is registered without the demo alone", a)
		}
	}
	if len(private) != len(demo)-len(demoOnly) {
		t.Errorf("%d actions without the demo, %d with it", len(private), len(demo))
	}
	for _, kind := range []string{"moderation", "admin-demo"} {
		if slices.Contains(p.Server.Views().Kinds(), kind) {
			t.Errorf("without the demo, the view kind %s is registered", kind)
		}
	}
	for _, u := range p.Server.Probes() {
		for _, page := range demoPages {
			if strings.HasPrefix(u, page) {
				t.Errorf("without the demo, %s has a probe", u)
			}
		}
	}
	p.Account(t, "ada@example.com", "correct horse battery", people.Admin)
	c := webtest.Client(t)
	p.Login(t, c, "ada@example.com", "correct horse battery")
	for _, page := range demoPages {
		if code, _ := webtest.Get(t, c, p.URL+page); code != http.StatusNotFound {
			t.Errorf("%s for a site admin: %d", page, code)
		}
	}
	// DM-12.9: /admin names the mode and whether the database is a demo's.
	_, body := webtest.Get(t, c, p.URL+"/admin")
	for _, want := range []string{"Runs without the demo, on a database that is not a demo&#39;s.", `href="/admin/stats"`} {
		if !strings.Contains(body, want) {
			t.Errorf("/admin lacks %q", want)
		}
	}
	for _, unwanted := range []string{`href="/admin/guests"`, `href="/admin/demo"`, `value="moderator"`, `role:moderator`, `id="demo-notice"`, `id="report"`} {
		if strings.Contains(body, unwanted) {
			t.Errorf("/admin without the demo holds %q", unwanted)
		}
	}
	d.Account(t, "ada@example.com", "correct horse battery", people.Admin)
	dc := webtest.Client(t)
	d.Login(t, dc, "ada@example.com", "correct horse battery")
	if _, body := webtest.Get(t, dc, d.URL+"/admin"); !strings.Contains(body, "Runs as the public demo, on a demo&#39;s database.") {
		t.Error("/admin of the demo does not say so")
	}
}

var patternArg = regexp.MustCompile(`\{[^}]*\}`)

// DM-14.1, DM-14.2: without the demo, a visitor without a login gets 303
// to the login page for every document, a frame that loads the page
// again for every stream of every view kind, and 401 for every action;
// only the login and privacy pages, robots.txt (HEAD too), the static files and the
// installed app's files (FR-160.6) answer. Nothing is written, no guest's row the least.
func TestPrivateVisitor(t *testing.T) {
	e := startPrivate(t)
	c := webtest.Client(t)
	before := e.Fingerprint(t)
	public := map[string]bool{"/login": true, "/login?next=/projects": true, "/privacy": true, "/robots.txt": true,
		web.ManifestPath: true, web.WorkerPath: true, web.OfflinePath: true}
	for _, u := range e.Server.Probes() {
		res, err := c.Get(e.URL + u)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		switch {
		case public[u], strings.HasPrefix(u, "/static/"):
			if res.StatusCode == http.StatusSeeOther || res.StatusCode == http.StatusUnauthorized {
				t.Errorf("GET %s: %d", u, res.StatusCode)
			}
			head, err := c.Head(e.URL + u)
			if err != nil {
				t.Fatal(err)
			}
			head.Body.Close()
			if head.StatusCode != res.StatusCode {
				t.Errorf("HEAD %s: %d, GET %d", u, head.StatusCode, res.StatusCode)
			}
		case strings.HasPrefix(u, "/stream"):
			// below
		default:
			if loc := res.Header.Get("Location"); res.StatusCode != http.StatusSeeOther || !strings.HasPrefix(loc, "/login?next=") {
				t.Errorf("GET %s: %d to %q", u, res.StatusCode, loc)
			}
		}
	}
	if res, err := c.Get(e.URL + "/projects?x=1"); err != nil || res.Header.Get("Location") != "/login?next=%2Fprojects%3Fx%3D1" {
		t.Errorf("the way back: %v %v", res.Header.Get("Location"), err)
	}
	for _, kind := range e.Server.Views().Kinds() {
		if kind == "public" {
			continue
		}
		code, body := webtest.Get(t, c, e.URL+"/stream?tab=t1&v="+kind+":x")
		if code != http.StatusOK || !strings.Contains(body, `"_revoked":true`) {
			t.Errorf("stream of %s: %d %q", kind, code, body)
		}
	}
	for _, a := range e.Server.Actions() {
		path := patternArg.ReplaceAllString(strings.TrimPrefix(a, "POST "), "x")
		if a == "POST /cmd/login" {
			continue // below: its refusal is the tab's outcome
		}
		if code, _ := webtest.Post(t, c, e.URL+path, `{"tab":"t1","op":"o1"}`); code != http.StatusUnauthorized {
			t.Errorf("%s: %d", a, code)
		}
	}
	if e.Fingerprint(t) != before {
		t.Error("a visitor's requests wrote")
	}
	if code, _ := webtest.Post(t, c, e.URL+"/cmd/login", `{"tab":"t1","op":"o1"}`); code != http.StatusNoContent {
		t.Errorf("a login without an email: %d", code)
	}
	var n int
	e.DB.R.QueryRow(`SELECT count(*) FROM people`).Scan(&n)
	if n != 0 {
		t.Errorf("%d people after a visitor's login form", n)
	}
}

// DM-12.6, DM-14.3, FR-122: the login and privacy pages name the
// operator; a login reaches the pages, and a page whose login ended gets
// the frame that leads to the login page at its next stream.
func TestPrivateLogin(t *testing.T) {
	e := startPrivate(t)
	c := webtest.Client(t)
	for _, page := range []string{"/login", "/privacy"} {
		code, body := webtest.Get(t, c, e.URL+page)
		if code != http.StatusOK || !strings.Contains(body, webtest.Operator) {
			t.Errorf("%s does not name the operator: %d", page, code)
		}
		for _, unwanted := range []string{"public demo", "nightly reset", "a demo of lith", `id="demo-notice"`, `id="first-visit"`, `id="report"`} {
			if strings.Contains(body, unwanted) {
				t.Errorf("%s holds %q", page, unwanted)
			}
		}
	}
	e.Account(t, "ada@example.com", "correct horse battery", people.NoRole)
	e.Login(t, c, "ada@example.com", "correct horse battery")
	code, body := webtest.Get(t, c, e.URL+"/projects")
	if code != http.StatusOK {
		t.Fatalf("/projects after the login: %d", code)
	}
	if strings.Contains(body, "a demo of lith") || !strings.Contains(body, "tickit, built on lith.") {
		t.Errorf("the footer of a private instance calls tickit a demo")
	}
	demo := webtest.Start(t)
	if _, body := webtest.Get(t, webtest.Client(t), demo.URL+"/projects"); !strings.Contains(body, "tickit, a demo of lith.") {
		t.Errorf("the demo's footer does not say it is a demo")
	}
	if code, _ := webtest.Post(t, c, e.URL+"/cmd/logout", ``); code != http.StatusOK {
		t.Fatalf("logout: %d", code)
	}
	if code, body := webtest.Get(t, c, e.URL+"/stream?tab=t2&v=projects:"); code != http.StatusOK || !strings.Contains(body, `"_revoked":true`) {
		t.Errorf("the stream after the logout: %d %q", code, body)
	}
}

// DM-12.5, DM-06.4: without the demo a moderator acts with no site role,
// an admin gives none or admin alone, and the word list is off.
func TestPrivateRoles(t *testing.T) {
	e := startPrivate(t)
	e.Account(t, "ada@example.com", "correct horse battery", people.Admin)
	mo := e.Account(t, "mo@example.com", "correct horse battery", people.Moderator)
	c := webtest.Client(t)
	e.Login(t, c, "ada@example.com", "correct horse battery")
	webtest.Post(t, c, e.URL+"/cmd/admin/role", `{"tab":"a1","op":"r1","account":"`+mo+`","role":"moderator"}`)
	webtest.Post(t, c, e.URL+"/cmd/admin/create", `{"tab":"a1","op":"r2","email":"x@example.com","username":"x","role":"moderator","password":"correct horse battery"}`)
	var n int
	e.DB.R.QueryRow(`SELECT count(*) FROM accounts WHERE email = 'x@example.com'`).Scan(&n)
	if n != 0 {
		t.Error("an account was created as a moderator")
	}
	m := webtest.Client(t)
	e.Login(t, m, "mo@example.com", "correct horse battery")
	if _, body := webtest.Get(t, m, e.URL+"/projects"); strings.Contains(body, `href="/moderation"`) {
		t.Error("a moderator's header links moderation")
	}
	if code, _ := webtest.Post(t, m, e.URL+"/cmd/people/rename", `{"tab":"m1","op":"n1","name":"Cheap V1agra"}`); code != http.StatusNoContent {
		t.Errorf("rename: %d", code)
	}
	var name string
	e.DB.R.QueryRow(`SELECT display_name FROM people WHERE id = ?`, mo).Scan(&name)
	if name != "Cheap V1agra" {
		t.Errorf("the word list held without the demo: %q", name)
	}
}

// DM-14.5: without the demo the assignee picker offers every active
// account that may read the project, and nobody else: no seeded person,
// no deactivated account.
func TestPrivatePickers(t *testing.T) {
	e := startPrivate(t)
	ada := e.Account(t, "ada@example.com", "correct horse battery", people.NoRole)
	bob := e.Account(t, "bob@example.com", "correct horse battery", people.NoRole)
	cat := e.Account(t, "cat@example.com", "correct horse battery", people.NoRole)
	off := e.Account(t, "off@example.com", "correct horse battery", people.NoRole)
	e.Do(t, people.SeedPeople{At: time.Now()})
	e.Do(t, writer.Func(func(tx *writer.Tx) error {
		_, err := tx.Exec(`UPDATE accounts SET status = 'inactive' WHERE person_id = ?`, off)
		return err
	}))
	ctx := context.Background()
	who, err := people.Get(ctx, e.DB.R, ada)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[bool]string{}
	for _, open := range []bool{false, true} {
		key := map[bool]string{false: "PRV", true: "OPN"}[open]
		e.Do(t, writer.Func(func(tx *writer.Tx) error {
			b, err := tracker.CreateProject{By: tabs.By{Actor: who, Op: "p" + key, At: time.Now()}, Key: key, Name: key, Open: open}.ApplyResult(tx)
			var m map[string]string
			json.Unmarshal(b, &m)
			ids[open] = m["id"]
			return err
		}))
	}
	e.Do(t, writer.Func(func(tx *writer.Tx) error {
		return access.SetMember(tx, access.ProjectScope(ids[false]), cat, access.Viewer, ada, time.Now())
	}))
	for open, want := range map[bool][]string{false: {ada, cat}, true: {ada, bob, cat}} {
		list, err := e.Server.Assignable(ctx, ids[open])
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, p := range list {
			got = append(got, p.ID)
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("open %v: %v, want %v", open, got, want)
		}
	}
}

// DM-12.4: a class's limit per address holds on the demo, where guests
// share an address, and not without it, where a login is a person; the
// limit per person holds in both.
func TestPrivateAddressLimit(t *testing.T) {
	for _, private := range []bool{false, true} {
		e := webtest.StartWith(t, webtest.Options{Private: private})
		limited := 0
		for i := range 5 {
			email := fmt.Sprintf("p%d@example.com", i)
			e.Account(t, email, "correct horse battery", people.NoRole)
			c := webtest.Client(t)
			e.Login(t, c, email, "correct horse battery")
			for j := range 3 { // two projects a day each (DM-04.1), eight tries an address
				body := fmt.Sprintf(`{"tab":"t%d","op":"o%d","name":"P %d %d","key":"K%d%c"}`, i, j, i, j, i, 'A'+j)
				if code, _ := webtest.Post(t, c, e.URL+"/cmd/projects/create", body); code == http.StatusTooManyRequests {
					limited++
				}
			}
		}
		if want := map[bool]int{false: 9, true: 5}[private]; limited != want {
			t.Errorf("private %v: %d of 15 limited, want %d", private, limited, want)
		}
	}
}

// DM-14.5, FR-67: without the demo, the mention picker of an issue offers
// the accounts that may read its project, and nothing for an issue it
// names that the asker may not read.
func TestPrivateMentionPicker(t *testing.T) {
	e := startPrivate(t)
	ada := e.Account(t, "ada@example.com", "correct horse battery", people.NoRole)
	cat := e.Account(t, "cat@example.com", "correct horse battery", people.NoRole)
	dan := e.Account(t, "dan@example.com", "correct horse battery", people.NoRole)
	who, err := people.Get(context.Background(), e.DB.R, ada)
	if err != nil {
		t.Fatal(err)
	}
	var issue string
	e.Do(t, writer.Func(func(tx *writer.Tx) error {
		b, err := tracker.CreateProject{By: tabs.By{Actor: who, Op: "p1", At: time.Now()}, Key: "PRV", Name: "Private"}.ApplyResult(tx)
		if err != nil {
			return err
		}
		var m map[string]string
		json.Unmarshal(b, &m)
		if err := access.SetMember(tx, access.ProjectScope(m["id"]), cat, access.Viewer, ada, time.Now()); err != nil {
			return err
		}
		b, err = tracker.CreateIssue{By: tabs.By{Actor: who, Op: "i1", At: time.Now()}, Project: m["id"], Type: tracker.Task, Summary: "Secret"}.ApplyResult(tx)
		json.Unmarshal(b, &m)
		issue = m["id"]
		return err
	}))
	a, d := webtest.Client(t), webtest.Client(t)
	e.Login(t, a, "ada@example.com", "correct horse battery")
	e.Login(t, d, "dan@example.com", "correct horse battery")
	_, body := webtest.Get(t, a, e.URL+"/wiki/pick?kind=person&in="+issue+"&q=a")
	if !strings.Contains(body, `data-id="`+cat+`"`) || strings.Contains(body, `data-id="`+dan+`"`) {
		t.Errorf("the picker of a closed project's issue: %s", body)
	}
	if _, body := webtest.Get(t, d, e.URL+"/wiki/pick?kind=person&in="+issue+"&q=a"); strings.Contains(body, `data-id="`) {
		t.Errorf("an outsider's picker of the issue: %s", body)
	}
}
