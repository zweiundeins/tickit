package web_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/api"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/web/webtest"
)

var tokenRe = regexp.MustCompile(`"secret":"(tk_[A-Za-z0-9_-]{43})"`)

// postFull is webtest.Post with the answer's headers.
func postFull(t *testing.T, c *http.Client, url, body string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest("POST", url, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Datastar-Request", "true")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	webtest.IDs(req, []byte(body))
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

// FR-153.1: without -api, no page offers tokens and their actions are not
// there.
func TestTokensNeedAPI(t *testing.T) {
	e := webtest.Start(t)
	e.Account(t, "ada@example.com", "a long password 1", people.Admin)
	ada := webtest.Client(t)
	e.Login(t, ada, "ada@example.com", "a long password 1")
	if _, page := webtest.Get(t, ada, e.URL+"/account"); strings.Contains(page, "API tokens") {
		t.Error("/account offers tokens without -api")
	}
	if _, page := webtest.Get(t, ada, e.URL+"/admin"); strings.Contains(page, "Revoke API tokens") {
		t.Error("/admin offers tokens without -api")
	}
	for _, path := range []string{"/cmd/tokens/create", "/cmd/tokens/revoke", "/cmd/admin/tokens"} {
		if code, _ := webtest.Post(t, ada, e.URL+path, `{"tab":"tab1","op":"x1","name":"s","expiry":"90"}`); code != http.StatusNotFound && code != http.StatusMethodNotAllowed {
			t.Errorf("%s without -api: %d", path, code)
		}
	}
}

// FR-153.1 to FR-153.4, FR-153.7, NFR-11: an account creates a token on
// /account; the answer to the create action alone carries it, with
// Cache-Control: no-store, no-transform; the tab's row, the tables and
// the log never hold it; the same op sent again says to revoke it if it
// was not copied; the list shows it; it authenticates as the account
// until revoked; guests see no tokens.
func TestTokensOnAccountPage(t *testing.T) {
	e := webtest.StartWith(t, webtest.Options{API: true, Private: true}) // the API runs without the demo alone (FR-151.1)
	adaID := e.Account(t, "ada@example.com", "a long password 1", people.NoRole)
	ada := webtest.Client(t)
	e.Login(t, ada, "ada@example.com", "a long password 1")
	me := people.Person{ID: adaID, Kind: people.Account}

	visitor := webtest.Client(t)
	visitor.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if code, page := webtest.Get(t, visitor, e.URL+"/account"); code != http.StatusSeeOther || strings.Contains(page, "API tokens") {
		t.Errorf("a visitor's /account: %d", code)
	}
	if code, _ := webtest.Post(t, visitor, e.URL+"/cmd/tokens/create", `{"tab":"tab1","op":"g1","name":"x","expiry":"90"}`); code != http.StatusUnauthorized {
		t.Errorf("a visitor's create: %d", code)
	}

	code, page := webtest.Get(t, ada, e.URL+"/account")
	if code != http.StatusOK || !strings.Contains(page, "API tokens") || !strings.Contains(page, "No tokens yet.") || !strings.Contains(page, "api-tokens:") {
		t.Fatalf("/account: %d", code)
	}

	// A refusal is the op's outcome, at its field.
	if code, _ := webtest.Post(t, ada, e.URL+"/cmd/tokens/create", `{"tab":"tab1","op":"r1","name":"  ","expiry":"90"}`); code != http.StatusNoContent {
		t.Errorf("an empty name: %d", code)
	}
	if o := outcome(t, e, me, "r1"); o.OK || o.Field != "name" {
		t.Errorf("an empty name: %+v", o)
	}
	if code, _ := webtest.Post(t, ada, e.URL+"/cmd/tokens/create", `{"tab":"tab1","op":"r2","name":"x","expiry":"7"}`); code != http.StatusNoContent {
		t.Errorf("7 days: %d", code)
	}
	if o := outcome(t, e, me, "r2"); o.OK || o.Field != "expiry" {
		t.Errorf("7 days: %+v", o)
	}

	events := webtest.Listen(t, ada, e.URL+"/stream?tab=tab2&v=api-tokens:", nil)
	webtest.Next(t, events, "No tokens yet.")
	body := `{"tab":"tab1","op":"c1","name":"release script","write":true,"expiry":"90"}`
	res, answer := postFull(t, ada, e.URL+"/cmd/tokens/create", body)
	m := tokenRe.FindStringSubmatch(answer)
	if res.StatusCode != http.StatusOK || m == nil {
		t.Fatalf("create: %d %s", res.StatusCode, answer)
	}
	token := m[1]
	webtest.Secret(token)
	if cc := res.Header.Get("Cache-Control"); cc != "no-store, no-transform" {
		t.Errorf("FR-153.3: Cache-Control %q", cc)
	}
	if res.Header.Get("Content-Encoding") != "" || res.Uncompressed {
		t.Errorf("the token's answer is compressed: %s", res.Header.Get("Content-Encoding"))
	}
	if o := outcome(t, e, me, "c1"); !o.OK || strings.Contains(o.Msg+string(o.Data), token) {
		t.Errorf("the outcome %+v", o)
	}
	frame := webtest.Next(t, events, "release script")
	if !strings.Contains(frame, "Read and write") || !strings.Contains(frame, "last used never") || strings.Contains(frame, token) {
		t.Errorf("the list's frame: %s", frame)
	}

	// The same op again: no second token, no token, the words of FR-153.3.
	res, again := postFull(t, ada, e.URL+"/cmd/tokens/create", body)
	if res.StatusCode != http.StatusOK || strings.Contains(again, "tk_") || !strings.Contains(again, `"again":true`) {
		t.Errorf("the op again: %d %s", res.StatusCode, again)
	}
	var n int
	e.DB.R.QueryRow(`SELECT count(*) FROM api_tokens WHERE person_id = ?`, adaID).Scan(&n)
	if n != 1 {
		t.Errorf("%d tokens after the op twice", n)
	}

	// NFR-11: no table holds the token; the log is searched by webtest.
	var hits int
	e.DB.R.QueryRow(`SELECT (SELECT count(*) FROM tab_state WHERE state LIKE '%' || ? || '%') + (SELECT count(*) FROM security_log WHERE detail LIKE '%' || ? || '%') + (SELECT count(*) FROM lith_results WHERE CAST(result AS TEXT) LIKE '%' || ? || '%')`,
		token[3:], token[3:], token[3:]).Scan(&hits)
	if hits != 0 {
		t.Error("NFR-11: a table holds the token")
	}

	ctx := context.Background()
	got, err := e.Server.Tokens().Authenticate(ctx, token, time.Now())
	if err != nil || got.Person.ID != adaID || !got.Write {
		t.Fatalf("authenticate: %+v %v", got, err)
	}
	_, page = webtest.Get(t, ada, e.URL+"/account")
	if !strings.Contains(page, "release script") || strings.Contains(page, token) || !strings.Contains(page, "last used "+time.Now().In(zurich()).Truncate(time.Hour).Format("2 Jan 2006, 15:00")) {
		t.Errorf("FR-153.4: /account lists no token with its last use")
	}

	// Revoke: the next call answers 401.
	var id string
	e.DB.R.QueryRow(`SELECT id FROM api_tokens WHERE person_id = ?`, adaID).Scan(&id)
	if code, _ := webtest.Post(t, ada, e.URL+"/cmd/tokens/revoke", `{"tab":"tab1","op":"v1","token":`+id+`}`); code != http.StatusNoContent {
		t.Fatalf("revoke: %d", code)
	}
	if o := outcome(t, e, me, "v1"); !o.OK {
		t.Errorf("revoke: %+v", o)
	}
	webtest.Next(t, events, "No tokens yet.")
	if _, err := e.Server.Tokens().Authenticate(ctx, token, time.Now()); !errors.Is(err, api.ErrUnauthorized) {
		t.Errorf("a revoked token: %v", err)
	}
	var logged int
	e.DB.R.QueryRow(`SELECT count(*) FROM security_log WHERE kind = 'api_token' AND person_id = ? AND detail IN ('created "release script", read and write', 'revoked "release script", read and write')`, adaID).Scan(&logged)
	if logged != 2 {
		t.Errorf("FR-153.7: %d entries in the security log", logged)
	}
}

// FR-153.7: a site admin revokes every token of an account from /admin,
// and the security log shows them.
func TestAdminRevokesTokens(t *testing.T) {
	e := webtest.StartWith(t, webtest.Options{API: true, Private: true})
	e.Account(t, "root@example.com", "a long password 1", people.Admin)
	boID := e.Account(t, "bo@example.com", "a long password 2", people.NoRole)
	root, bo := webtest.Client(t), webtest.Client(t)
	e.Login(t, root, "root@example.com", "a long password 1")
	e.Login(t, bo, "bo@example.com", "a long password 2")
	_, answer := webtest.Post(t, bo, e.URL+"/cmd/tokens/create", `{"tab":"tab1","op":"c1","name":"bot","expiry":"none"}`)
	m := tokenRe.FindStringSubmatch(answer)
	if m == nil {
		t.Fatalf("create: %s", answer)
	}
	webtest.Secret(m[1])
	if _, page := webtest.Get(t, root, e.URL+"/admin"); !strings.Contains(page, "Revoke API tokens") {
		t.Error("/admin offers no revoke of tokens")
	}
	if code, _ := webtest.Post(t, bo, e.URL+"/cmd/admin/tokens", `{"tab":"tab1","op":"a0","account":"`+boID+`"}`); code != http.StatusForbidden {
		t.Errorf("an account without the role: %d", code)
	}
	if code, _ := webtest.Post(t, root, e.URL+"/cmd/admin/tokens", `{"tab":"tab1","op":"a1","account":"`+boID+`"}`); code != http.StatusNoContent {
		t.Fatalf("revoke all: %d", code)
	}
	if _, err := e.Server.Tokens().Authenticate(context.Background(), m[1], time.Now()); !errors.Is(err, api.ErrUnauthorized) {
		t.Errorf("after the admin's revoke: %v", err)
	}
	_, sec := webtest.Get(t, root, e.URL+"/admin/security?kind=api_token")
	if !strings.Contains(sec, "API token") || !strings.Contains(sec, "revoked &#34;bot&#34;, read") || strings.Contains(sec, m[1]) {
		t.Error("the security log does not show the revoke")
	}
}

func zurich() *time.Location {
	l, err := time.LoadLocation("Europe/Zurich")
	if err != nil {
		return time.UTC
	}
	return l
}
