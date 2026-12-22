package web_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zweiundeins/lith/edge"
	"github.com/zweiundeins/lith/live"
	"github.com/zweiundeins/lith/sqlite"
	"github.com/zweiundeins/lith/sse"
	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/views"
	"github.com/zweiundeins/tickit/internal/web"
	"github.com/zweiundeins/tickit/internal/web/webtest"
)

// personName is the name the page's header shows.
var personName = regexp.MustCompile(`<span class="tk-me__label" id="tk-me-label">([^<]*)</span>`)

// nameTag is the person's name in the header, as the page and the person
// view render it.
func nameTag(name string) string {
	return `<span class="tk-me__label" id="tk-me-label">` + name + `</span>`
}

// The document and its stream: the person's name, the demo notice, the
// tab's outcomes; FR-120.1: one guest in every tab of a browser.
func TestPageAndStream(t *testing.T) {
	e := webtest.Start(t)
	c := webtest.Client(t)
	code, page := webtest.Get(t, c, e.URL+"/")
	if code != http.StatusOK || !strings.Contains(page, `<html lang="en" `) || !strings.Contains(page, `<div id="stream" hidden data-init=`) ||
		!strings.Contains(page, "Public demo. Everything you write is visible to everyone and deleted at the nightly reset (next in ") {
		t.Fatalf("the home page: %d\n%s", code, page)
	}
	m := personName.FindStringSubmatch(page)
	if m == nil {
		t.Fatalf("no name in the header:\n%s", page)
	}
	if _, again := webtest.Get(t, c, e.URL+"/privacy"); !strings.Contains(again, ">"+m[1]+"</span>") {
		t.Errorf("another page names another guest")
	}
	events := webtest.Listen(t, c, e.URL+"/stream?tab=tab1", nil)
	var frames []string
	for _, want := range []string{nameTag(m[1]), `id="demo-notice"`, `"_stale":false`, `"_outcomes":{}`} {
		frames = append(frames, webtest.Next(t, events, want))
	}
	// FR-120.2: the session id shows nowhere.
	if sid := cookie(c, e.URL); sid == "" || strings.Contains(page, sid) || strings.Contains(strings.Join(frames, ""), sid) {
		t.Errorf("the session id %q shows", sid)
	}
	// FR-120.3: another browser is another guest.
	_, other := webtest.Get(t, webtest.Client(t), e.URL+"/")
	if me, them := guestID.FindStringSubmatch(page), guestID.FindStringSubmatch(other); me == nil || them == nil || me[1] == them[1] {
		t.Errorf("two browsers: %v and %v", me, them)
	}
}

// guestID is the person id the document marks as the viewer's.
var guestID = regexp.MustCompile(`<style>\.tk-presence>li\[data-who="(g-[a-z2-7]{20})"\]`)

// NFR-46: the page lets people zoom; FR-160.2: it draws under a notch.
func TestZoom(t *testing.T) {
	e := webtest.Start(t)
	_, page := webtest.Get(t, webtest.Client(t), e.URL+"/")
	if !strings.Contains(page, `<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">`) || strings.Contains(page, "maximum-scale") || strings.Contains(page, "user-scalable") {
		t.Errorf("the viewport: %s", page[:400])
	}
}

// MP-09: an action answers 204 and its outcome arrives on the tab's
// stream; a refusal brings its message and field; a retry of an op runs
// nothing; two quick actions both settle.
func TestOutcomesOnTheStream(t *testing.T) {
	e := webtest.Start(t)
	c := webtest.Client(t)
	webtest.Get(t, c, e.URL+"/")
	events := webtest.Listen(t, c, e.URL+"/stream?tab=tab1", nil)
	webtest.Next(t, events, `"_outcomes":{}`)

	rename := func(op, name string) {
		t.Helper()
		if code, body := webtest.Post(t, c, e.URL+"/cmd/people/rename", fmt.Sprintf(`{"tab":"tab1","op":%q,"name":%q}`, op, name)); code != http.StatusNoContent {
			t.Fatalf("rename %s: %d %s", op, code, body)
		}
	}
	rename("op1", "Ada Lovelace")
	webtest.Next(t, events, nameTag("Ada Lovelace"))
	webtest.Next(t, events, `"op1":{"ok":true,"msg":"","field":""}`)

	rename("op2", "A")
	webtest.Next(t, events, `"op2":{"ok":false,"msg":"A name has 2 to 30 characters.","field":"name"}`)
	rename("op2", "A") // a retry: the same answer, nothing new on the stream
	webtest.Silent(t, events, `"_outcomes"`, 200*time.Millisecond)

	var wg sync.WaitGroup
	for _, op := range []string{"op3", "op4"} {
		wg.Go(func() { rename(op, "Ada "+op) })
	}
	wg.Wait()
	for {
		ev := webtest.Next(t, events, `"_outcomes"`)
		if strings.Contains(ev, `"op3":{"ok":true`) && strings.Contains(ev, `"op4":{"ok":true`) {
			break
		}
	}
}

// MP-10, NFR-42: a deploy ends every stream with sse.Reconnect, which
// re-creates the stream's element, whose data-init opens it again.
func TestReconnect(t *testing.T) {
	e := webtest.Start(t)
	c := webtest.Client(t)
	events := webtest.Listen(t, c, e.URL+"/stream?tab=tab1", nil)
	webtest.Next(t, events, `"_outcomes"`)
	e.StopStreams()
	webtest.Next(t, events, `{"_stale":true,"_updating":true}`) // web.Stopping, before the reconnect
	webtest.Next(t, events, `document.getElementById(&#34;stream&#34;)`)
	if _, ok := <-events; ok {
		t.Error("the stream goes on after the reconnect")
	}
}

// A page that a former build rendered offers a reload as its stream opens
// after a deploy, in other words when it held input, and its build signal
// follows the views' frames, so the next reconnect refreshes nothing. The
// page reports its build and input as signals, which Datastar reads afresh
// on each reopen.
func TestRefreshAfterDeploy(t *testing.T) {
	e := webtest.Start(t)
	_, page := webtest.Get(t, webtest.Client(t), e.URL+"/")
	if !strings.Contains(page, "_build: &#34;"+webtest.Build+"&#34;") || !strings.Contains(page, "filterSignals: {include: /^_(build|dirty)$/, exclude: /(?!)/}") {
		t.Errorf("the page does not report its build:\n%s", page)
	}
	signals := func(s string) string { return "&datastar=" + url.QueryEscape(s) }
	for _, c := range []struct{ signals, want string }{
		{`{"_build":"old"}`, `{"_updated":"new"}`},
		{`{"_build":"old","_dirty":true}`, `{"_updated":"typed"}`},
	} {
		events := webtest.Listen(t, webtest.Client(t), e.URL+"/stream?tab=tab1"+signals(c.signals), nil)
		if first := webtest.Next(t, events, "event:"); !strings.Contains(first, c.want) {
			t.Errorf("%s: the stream's first event is %q", c.signals, first)
		}
		webtest.Next(t, events, `"_outcomes"`)
		webtest.Next(t, events, `{"_build":"`+webtest.Build+`"}`)
	}
	events := webtest.Listen(t, webtest.Client(t), e.URL+"/stream?tab=tab2"+signals(`{"_build":"`+webtest.Build+`"}`), nil)
	webtest.Next(t, events, `"_outcomes"`)
	webtest.Silent(t, events, `_updated`, 100*time.Millisecond)
}

// The page measures its link and asks for Chromium's network hints; a
// stream with Save-Data: on brings the same views.
func TestSlowLink(t *testing.T) {
	e := webtest.Start(t)
	res, err := http.Get(e.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if got := res.Header.Get("Accept-CH"); got != edge.NetworkHints {
		t.Errorf("Accept-CH: %q", got)
	}
	if !strings.Contains(string(page), "_slow: ((c, n) =&gt;") || !strings.Contains(string(page), "headers: $_slow ? {&#39;Save-Data&#39;: &#39;on&#39;} : {}") {
		t.Errorf("the page does not measure its link:\n%s", page)
	}
	events := webtest.Listen(t, webtest.Client(t), e.URL+"/stream?tab=tab1", http.Header{"Save-Data": {"on"}})
	webtest.Next(t, events, `"_outcomes"`)
}

// The page loads newest-frame.js after Datastar, with an import map that
// maps 'datastar' to Datastar's URL, and turns it on on its body.
func TestNewestFrame(t *testing.T) {
	e := webtest.Start(t)
	_, page := webtest.Get(t, webtest.Client(t), e.URL+"/")
	m := regexp.MustCompile(`<script type="importmap" nonce="[^"]+">(.*?)</script><script type="module" src="(/static/vendor/datastar-rocket\.[0-9a-f]{12}\.js)"></script><script type="module" src="(/static/lith/newest-frame\.[0-9a-f]{12}\.js)"></script>`).FindStringSubmatch(page)
	if m == nil || !strings.Contains(page, "<body data-newest-frame ") {
		t.Fatalf("the page does not load newest-frame.js after Datastar, or does not turn it on:\n%s", page)
	}
	var importMap struct{ Imports map[string]string }
	if err := json.Unmarshal([]byte(m[1]), &importMap); err != nil || importMap.Imports["datastar"] != m[2] {
		t.Errorf("import map %s (%v), Datastar at %s", m[1], err, m[2])
	}
	res, err := http.Get(e.URL + m[3])
	if err != nil {
		t.Fatal(err)
	}
	js, _ := io.ReadAll(res.Body)
	res.Body.Close()
	written, _ := fs.ReadFile(live.Scripts, live.NewestFrame) // the plugin's dist build, already minified
	if res.StatusCode != http.StatusOK || !strings.Contains(res.Header.Get("Cache-Control"), "immutable") || len(js) > len(written) {
		t.Errorf("%s: %d, %s, %d bytes of %d", m[3], res.StatusCode, res.Header.Get("Cache-Control"), len(js), len(written))
	}
}

// things registers view kinds for the tests: thing (with presence),
// secret (forbidden), missing (not found).
func things(e *webtest.Env) {
	vr := e.Server.Views()
	vr.RegisterWithPresence("thing", func(ctx context.Context, q sqlite.Querier, actor people.Person, arg string) (live.View, error) {
		return live.View{Key: "thing:" + arg, Topics: []string{"thing"}, Render: func(context.Context, *sql.Tx) (any, error) {
			return sse.PatchElements([]byte(`<p id="thing-` + arg + `">thing ` + arg + `</p>`)), nil
		}}, nil
	})
	vr.Register("secret", func(context.Context, sqlite.Querier, people.Person, string) (live.View, error) {
		return live.View{}, &access.Denial{Refusal: writer.Refusal{Msg: "no"}}
	})
	vr.Register("missing", func(context.Context, sqlite.Querier, people.Person, string) (live.View, error) {
		return live.View{}, access.ErrNotFound
	})
}

// A stream refuses views it cannot make, before it opens (NFR-16, NFR-01.2).
func TestStreamViews(t *testing.T) {
	e := webtest.Start(t)
	things(e)
	c := webtest.Client(t)
	for v, want := range map[string]int{
		"thing:1":      http.StatusOK,
		"nope:1":       http.StatusBadRequest,
		"thing:a b":    http.StatusBadRequest,
		"Thing:1":      http.StatusBadRequest,
		"secret:1":     http.StatusForbidden,
		"missing:1":    http.StatusNotFound,
		"thing:1,nope": http.StatusBadRequest,
		strings.Repeat("thing:1,", web.MaxViews) + "thing:2": http.StatusBadRequest,
	} {
		req, _ := http.NewRequestWithContext(t.Context(), "GET", e.URL+"/stream?tab=tab1&v="+v, nil)
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		res, err := c.Do(req.WithContext(ctx))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		cancel()
		if res.StatusCode != want {
			t.Errorf("v=%s: %d, want %d", v, res.StatusCode, want)
		}
	}
	for _, tab := range []string{"", "bad tab", strings.Repeat("x", 65)} {
		if code, _ := webtest.Get(t, c, e.URL+"/stream?tab="+tab); code != http.StatusBadRequest {
			t.Errorf("tab %q: %d", tab, code)
		}
	}
}

// MP-01, MP-02: one face per person, however many tabs, in the order they
// came, with the tab count in the tooltip; a face goes when its last tab
// closes.
func TestPresence(t *testing.T) {
	e := webtest.Start(t)
	things(e)
	ada, bob := webtest.Client(t), webtest.Client(t)
	_, page := webtest.Get(t, ada, e.URL+"/")
	adaName := personName.FindStringSubmatch(page)[1]
	_, page = webtest.Get(t, bob, e.URL+"/")
	bobName := personName.FindStringSubmatch(page)[1]
	row := `<ul id="` + views.PresenceID("thing:1") + `" class="tk-presence"`

	first := webtest.Listen(t, ada, e.URL+"/stream?tab=ada1&v=thing:1", nil)
	webtest.Next(t, first, `<p id="thing-1">thing 1</p>`)
	webtest.Next(t, first, row)
	bobs, closeBob := webtest.Open(t, bob, e.URL+"/stream?tab=bob1&v=thing:1", nil)
	webtest.Next(t, bobs, row)
	webtest.Listen(t, ada, e.URL+"/stream?tab=ada2&v=thing:1", nil)
	both := regexp.MustCompile(`data-who="(g-[a-z2-7]{20})".*?aria-label="` + regexp.QuoteMeta(adaName) + `, 2 tabs".*data-who="(g-[a-z2-7]{20})".*?aria-label="` + regexp.QuoteMeta(bobName) + `"`)
	for {
		ev := webtest.Next(t, first, row)
		if m := both.FindStringSubmatch(ev); m != nil {
			if strings.Count(ev, "data-who=") != 2 || strings.Contains(ev, "ada1") || strings.Contains(ev, "bob1") {
				t.Errorf("the row: %s", ev)
			}
			break
		}
	}
	bobID := guest(t, e, bob).ID
	closeBob()
	start := time.Now()
	for {
		ev := webtest.Next(t, first, row)
		if faceOf(ev, bobID) == "" {
			break
		}
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("bob's face went after %v", d) // MP-02.3
	}
}

// A side panel's view joins the open stream (POST /cmd/watch), comes back
// with a stream that reconnects, and leaves with POST /cmd/unwatch.
func TestWatch(t *testing.T) {
	e := webtest.Start(t)
	things(e)
	c := webtest.Client(t)
	webtest.Get(t, c, e.URL+"/")
	events := webtest.Listen(t, c, e.URL+"/stream?tab=tab1", nil)
	webtest.Next(t, events, `"_outcomes"`)
	watch := func(path, view string) int {
		t.Helper()
		code, _ := webtest.Post(t, c, e.URL+path, fmt.Sprintf(`{"tab":"tab1","view":%q}`, view))
		return code
	}
	if code := watch("/cmd/watch", "thing:2"); code != http.StatusNoContent {
		t.Fatalf("watch: %d", code)
	}
	webtest.Next(t, events, `<p id="thing-2">`)
	webtest.Next(t, events, views.PresenceID("thing:2"))

	again := webtest.Listen(t, c, e.URL+"/stream?tab=tab1", nil) // the page reconnects
	webtest.Next(t, again, `<p id="thing-2">`)
	if code := watch("/cmd/unwatch", "thing:2"); code != http.StatusNoContent {
		t.Fatalf("unwatch: %d", code)
	}
	third := webtest.Listen(t, c, e.URL+"/stream?tab=tab1", nil)
	webtest.Next(t, third, `"_outcomes"`)
	webtest.Silent(t, third, `thing-2`, 200*time.Millisecond)

	for view, want := range map[string]int{"secret:1": http.StatusForbidden, "missing:1": http.StatusNotFound, "nope:1": http.StatusBadRequest, "thing:1,thing:2": http.StatusBadRequest, "": http.StatusBadRequest} {
		if code := watch("/cmd/watch", view); code != want {
			t.Errorf("watch %q: %d, want %d", view, code, want)
		}
	}
}

// bare is a browser's cookie jar without webtest's streams: its actions
// come from tabs with no stream open unless the test opens one.
func bare(t *testing.T) *http.Client {
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Jar: jar}
}

// NFR-41, NFR-02.3: an action from a tab without an open stream answers
// 409 and writes nothing, its tab's row included: its outcome would reach
// no page, and every made-up tab id would be a row. Another person's
// stream with the same tab id does not count.
func TestActionNeedsAStream(t *testing.T) {
	e := webtest.Start(t)
	ada, bob := bare(t), bare(t)
	webtest.Get(t, ada, e.URL+"/")
	webtest.Get(t, bob, e.URL+"/")
	before := e.Fingerprint(t)
	for _, act := range []struct{ path, body string }{
		{"/cmd/people/rename", `{"tab":"made-up","op":"op1","name":"Ada"}`},
		{"/cmd/prefs", `{"tab":"made-up","op":"op2","key":"theme","value":"dark"}`},
		{"/cmd/watch", `{"tab":"made-up","view":"demo:"}`},
		{"/cmd/list/view", `{"tab":"made-up","view":"","query":"sort=updated"}`},
	} {
		if code, body := webtest.Post(t, ada, e.URL+act.path, act.body); code != http.StatusConflict || body != "" {
			t.Errorf("%s from a tab without a stream: %d %q", act.path, code, body)
		}
	}
	if e.Fingerprint(t) != before {
		t.Error("actions from a tab without a stream wrote")
	}
	events := webtest.Listen(t, bob, e.URL+"/stream?tab=tab1&v=", nil)
	webtest.Next(t, events, `"_outcomes"`)
	if code, _ := webtest.Post(t, ada, e.URL+"/cmd/people/rename", `{"tab":"tab1","op":"op3","name":"Ada"}`); code != http.StatusConflict {
		t.Errorf("an action from another person's tab id: %d", code)
	}
	if code, _ := webtest.Post(t, bob, e.URL+"/cmd/people/rename", `{"tab":"tab1","op":"op3","name":"Bob"}`); code != http.StatusNoContent {
		t.Errorf("an action from the person's own tab: %d", code)
	}
	webtest.Next(t, events, `"op3":{"ok":true`)
}

// NFR-02.2, NFR-02.3: the tab and op come from the Tab-Id and Op-Id
// headers alone. A request without them answers 400 and writes nothing,
// whatever its body says; a Tab-Id that names another person's tab
// reaches neither that tab's stream nor its row, and a body that names it
// is not read.
func TestTabFromTheHeaders(t *testing.T) {
	e := webtest.Start(t)
	ada, bob := bare(t), bare(t)
	webtest.Get(t, ada, e.URL+"/")
	webtest.Get(t, bob, e.URL+"/")
	adas := webtest.Listen(t, ada, e.URL+"/stream?tab=ada1&v=", nil)
	webtest.Next(t, adas, `"_outcomes"`)
	bobs := webtest.Listen(t, bob, e.URL+"/stream?tab=bob1&v=", nil)
	webtest.Next(t, bobs, `"_outcomes"`)
	post := func(c *http.Client, header map[string]string, body string) int {
		t.Helper()
		req, _ := http.NewRequest("POST", e.URL+"/cmd/people/rename", strings.NewReader(body))
		for k, v := range map[string]string{"Content-Type": "application/json", "Datastar-Request": "true", "Sec-Fetch-Site": "same-origin"} {
			req.Header.Set(k, v)
		}
		for k, v := range header {
			req.Header.Set(k, v)
		}
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	before := e.Fingerprint(t)
	if code := post(ada, nil, `{"tab":"ada1","op":"n1","name":"Ada"}`); code != http.StatusBadRequest {
		t.Errorf("an action without the headers: %d", code)
	}
	if e.Fingerprint(t) != before {
		t.Error("an action without the headers wrote")
	}
	// Ada forges Bob's tab in the header, her own in the body.
	if code := post(ada, map[string]string{"Tab-Id": "bob1", "Op-Id": "f1"}, `{"tab":"ada1","op":"f1","name":"Mallory"}`); code != http.StatusConflict {
		t.Errorf("an action with another person's Tab-Id: %d", code)
	}
	// Ada names Bob's tab in the body, her own in the header: hers it is.
	if code := post(ada, map[string]string{"Tab-Id": "ada1", "Op-Id": "f2"}, `{"tab":"bob1","op":"f2","name":"Ada Header"}`); code != http.StatusNoContent {
		t.Errorf("an action with Ada's own Tab-Id: %d", code)
	}
	webtest.Next(t, adas, `"f2":{"ok":true`)
	webtest.Silent(t, bobs, `"f`, 200*time.Millisecond)
}

// A page posts some actions as it loads (the editor's open, a notification
// seen), while its stream is still opening: the action waits for the
// stream (web.Config.StreamWait) and goes through once it opens.
func TestActionWaitsForItsStream(t *testing.T) {
	e := webtest.StartWith(t, webtest.Options{StreamWait: 2 * time.Second})
	c := bare(t)
	webtest.Get(t, c, e.URL+"/")
	code := make(chan int, 1)
	go func() {
		n, _ := webtest.Post(t, c, e.URL+"/cmd/people/rename", `{"tab":"tab1","op":"op1","name":"Ada"}`)
		code <- n
	}()
	time.Sleep(200 * time.Millisecond)
	events := webtest.Listen(t, c, e.URL+"/stream?tab=tab1&v=", nil)
	if n := <-code; n != http.StatusNoContent {
		t.Fatalf("an action whose stream opened 200 ms after it: %d", n)
	}
	webtest.Next(t, events, `"op1":{"ok":true`)
}

// NFR-42: once the hub stops, as on a deploy, an action waiting for its
// tab's stream answers 503 at once, which Datastar retries, rather than
// holding up the shutdown for the wait.
func TestActionAfterTheHubStops(t *testing.T) {
	e := webtest.StartWith(t, webtest.Options{StreamWait: 10 * time.Second})
	c := bare(t)
	webtest.Get(t, c, e.URL+"/")
	e.StopStreams()
	start := time.Now()
	if code, _ := webtest.Post(t, c, e.URL+"/cmd/people/rename", `{"tab":"tab1","op":"op1","name":"Ada"}`); code != http.StatusServiceUnavailable {
		t.Errorf("an action after the hub stopped: %d", code)
	}
	if took := time.Since(start); took > time.Second {
		t.Errorf("it answered after %v", took)
	}
}
