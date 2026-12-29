package web_test

import (
	"context"
	"database/sql"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/zweiundeins/lith/sqlite"

	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tabs"
	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/views"
	"github.com/zweiundeins/tickit/internal/web"
	"github.com/zweiundeins/tickit/internal/web/webtest"
)

// FR-36, FR-37, FR-43: an admin changes the workflow in the settings, and
// the other tabs follow within a tick: a guest's board gets the rules
// and the new columns, its card menu the columns, the issue's status
// menu only the allowed moves, and a forbidden move is refused in words.
func TestWorkflowLive(t *testing.T) {
	e, pr := boardEnv(t, 16)
	e.Account(t, "ada@example.com", "correct horse battery", people.Admin)
	admin := webtest.Client(t)
	e.Login(t, admin, "ada@example.com", "correct horse battery")
	code, page := webtest.Get(t, admin, e.URL+"/projects/WEB/settings")
	if code != http.StatusOK || !strings.Contains(page, `id="`+views.WorkflowID+`"`) || !strings.Contains(page, `data-status="inreview"`) {
		t.Fatalf("the settings show no workflow: %d", code)
	}
	settings := webtest.Listen(t, admin, e.URL+"/stream?tab=adm&v=settings:WEB", nil)
	webtest.Next(t, settings, `id="`+views.WorkflowID+`"`)

	guest, _, board := onBoard(t, e, "g1", "")
	key := pr.Keys[1] // in To Do
	issue := pr.IDs[key]
	_, ipage := webtest.Get(t, guest, e.URL+"/"+key)
	if !statusOffers(ipage, "done") {
		t.Fatal("the status menu does not offer Done before the rule")
	}
	issueView := webtest.Listen(t, guest, e.URL+"/stream?tab=g2&v=issue:"+issue, nil)
	webtest.Next(t, issueView, `id="issue-main"`)

	post := func(c *http.Client, path, body string) {
		t.Helper()
		if code, msg := webtest.Post(t, c, e.URL+path, body); code != http.StatusNoContent {
			t.Fatalf("%s: %d %s", path, code, msg)
		}
	}
	post(admin, "/cmd/projects/status/rule", `{"tab":"adm","op":"r1","project":"WEB","status":"done","from":["inreview"]}`)
	webtest.Next(t, settings, `"r1":{"ok":true`)
	f := webtest.Next(t, board, `data-rules=`)
	if !strings.Contains(f, `&#34;todo&#34;:[&#34;selected&#34;,&#34;todo&#34;,&#34;inprogress&#34;,&#34;inreview&#34;,&#34;blocked&#34;]`) {
		t.Errorf("the board's rules: %.400s", f[strings.Index(f, "data-rules="):])
	}
	f = webtest.Next(t, issueView, `id="issue-main"`)
	if statusOffers(f, "done") || !statusOffers(f, "inreview") {
		t.Error("FR-37.1: the issue's menu still offers Done")
	}
	// FR-37.1, FR-41.3: the board refuses the move in words.
	post(guest, "/cmd/board/move", `{"tab":"g1","op":"m1","issue":"`+key+`","column":"done","before":"","after":"","seen":1}`)
	webtest.Next(t, board, `"m1":{"ok":false,"msg":"Done can only follow In Review.","field":"move"}`)
	// FR-58: the menu's change goes through the same decider.
	post(guest, "/cmd/issues/"+issue+"/status", `{"tab":"g2","op":"s1","seen":1,"value":"done"}`)
	webtest.Next(t, issueView, `"s1":{"ok":false,"msg":"Done can only follow In Review."`)

	// FR-36.1, FR-36.3: a new status with its column, live on the board's
	// lanes, its card menu and the settings.
	post(admin, "/cmd/projects/status", `{"tab":"adm","op":"a1","project":"WEB","name":"In QA","category":"inprogress"}`)
	webtest.Next(t, settings, `data-status="in-qa"`)
	webtest.Next(t, board, `id="card-menu-lanes"`) // the head's frame
	// FR-36.2: a removal moves the status's issues, in their history.
	blocked := ""
	for _, k := range pr.Keys {
		var st string
		e.DB.R.QueryRow(`SELECT status FROM issues WHERE key = ?`, k).Scan(&st)
		if st == tracker.StatusBlocked {
			blocked = k
		}
	}
	post(admin, "/cmd/projects/status/remove", `{"tab":"adm","op":"x1","project":"WEB","status":"blocked"}`)
	webtest.Next(t, settings, `"x1":{"ok":false,"msg":"Pick the status its 2 issues move to.","field":"move_to"}`)
	post(admin, "/cmd/projects/status/remove", `{"tab":"adm","op":"x2","project":"WEB","status":"blocked","move_to":"inprogress"}`)
	f = webtest.Next(t, settings, `"x2":{"ok":true`)
	_, hist := webtest.Get(t, guest, e.URL+"/"+blocked)
	if !strings.Contains(hist, "changed the status from Blocked to In Progress") {
		t.Error("the moved issue's history has no entry of the move")
	}
	if _, s := webtest.Get(t, admin, e.URL+"/projects/WEB/settings"); strings.Contains(s, `data-status="blocked"`) || strings.Contains(s, `data-column="blocked"`) {
		t.Error("Blocked and its column are still in the settings")
	}
	// FR-43.1: a column of two statuses, renamed, with a limit.
	post(admin, "/cmd/projects/status/column", `{"tab":"adm","op":"c1","project":"WEB","status":"in-qa","column":"inreview"}`)
	post(admin, "/cmd/projects/column/edit", `{"tab":"adm","op":"c2","project":"WEB","column":"inreview","name":"Review and QA","limit":1}`)
	webtest.Next(t, settings, `"c2":{"ok":true`)
	_, bpage := webtest.Get(t, guest, e.URL+"/projects/WEB/board")
	i := strings.Index(bpage, `data-lane="inreview"`)
	if i < 0 || !strings.Contains(bpage[i:i+400], "Review and QA") || !strings.Contains(bpage[i:i+800], "Over limit of 1") {
		t.Errorf("the column of two statuses: %.800s", bpage[max(i, 0):])
	}
	// The column In QA came with stays, empty, until it is removed.
	_, s := webtest.Get(t, admin, e.URL+"/projects/WEB/settings")
	col := regexp.MustCompile(`data-column="(c[0-9]+)"`).FindStringSubmatch(s)
	if col == nil || !strings.Contains(s, "No status: cards cannot go here") {
		t.Fatal("no empty column in the settings")
	}
	post(admin, "/cmd/projects/column/remove", `{"tab":"adm","op":"c3","project":"WEB","column":"`+col[1]+`"}`)
	webtest.Next(t, settings, `"c3":{"ok":true`)
	if _, bpage = webtest.Get(t, guest, e.URL+"/projects/WEB/board"); strings.Contains(bpage, `data-lane="`+col[1]+`"`) {
		t.Error("the removed column is still on the board")
	}
}

// FR-44, NFR-37.1: the board groups cards in rows by epic or assignee,
// chosen in the page's URL; each grouping is a view of its own, and a
// frame of a hundred cards in rows stays within 60 KB.
func TestBoardSwimlanes(t *testing.T) {
	e, pr := boardEnv(t, 100)
	ctx := context.Background()
	for _, g := range []string{views.LanesEpic, views.LanesAssignee} {
		var frame []byte
		err := e.DB.View(ctx, func(tx *sql.Tx) error {
			l, err := web.ReadLanes(ctx, sqlite.Querier(tx), pr.ID, tracker.Filter{}, g)
			if err != nil {
				return err
			}
			frame, err = web.LanesFrame(ctx, l)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		cards, rows := strings.Count(string(frame), `class="tk-card"`), strings.Count(string(frame), `class="tk-swim"`)
		t.Logf("by %s: %d cards in %d rows, a frame of %d bytes", g, cards, rows, len(frame))
		if cards != 100 || rows < 2 {
			t.Errorf("by %s: %d cards in %d rows", g, cards, rows)
		}
		if len(frame) > 60_000 {
			t.Errorf("by %s: the frame has %d bytes", g, len(frame))
		}
	}
	c := webtest.Client(t)
	_, page := webtest.Get(t, c, e.URL+"/projects/WEB/board?lanes=epic")
	arg := regexp.MustCompile(`data-arg="([^"]+)"`).FindStringSubmatch(page)[1]
	if arg != "WEB.ge" || !strings.Contains(page, `aria-label="`+pr.Keys[0]+` Board v1"`) || !strings.Contains(page, `aria-label="No epic"`) {
		t.Errorf("the board by epic: %s", arg)
	}
	events := webtest.Listen(t, c, e.URL+"/stream?tab=t1&v=board:"+arg, nil)
	webtest.Next(t, events, `tk-board--swim`)
	if code, _ := webtest.Get(t, c, e.URL+"/stream?tab=t2&v=board:WEB.gx"); code != http.StatusBadRequest {
		t.Errorf("a board view of unknown swimlanes: %d", code)
	}
	// A move in a row keeps the card in it.
	key := pr.Keys[1]
	if code, msg := webtest.Post(t, c, e.URL+"/cmd/board/move", `{"tab":"t1","op":"m1","issue":"`+key+`","column":"inprogress","before":"","after":"","seen":`+strconv.FormatInt(versionOf(page, key), 10)+`}`); code != http.StatusNoContent {
		t.Fatalf("the move: %d %s", code, msg)
	}
	webtest.Next(t, events, `"m1":{"ok":true`)
}

// FR-58.2, FR-37.1: a bulk status change goes through each issue's
// decider: the issue the rule forbids is refused with the rule's
// sentence, the allowed one changes; the bulk menu offers the statuses
// the visible projects' workflows hold (FR-36.1).
func TestBulkStatusRule(t *testing.T) {
	e := newList(t)
	e.Do(t, tracker.SetTransitionRule{By: e.by(e.ada), Project: e.web, Status: tracker.StatusDone, From: []string{tracker.StatusInReview}})
	e.Do(t, tracker.AddStatus{By: e.by(e.ada), Project: e.web, Name: "In QA", Category: tracker.InProgress})
	c := webtest.Client(t)
	_, page := webtest.Get(t, c, e.URL+"/issues")
	if i := strings.Index(page, `id="bulk-status"`); i < 0 || !strings.Contains(page[i:], "In QA") {
		t.Error("the bulk menu does not offer the new status")
	}
	me := e.open(t, c, "tab1", "")
	if code := e.bulk(t, me, "op1", "status", tracker.StatusDone, "", "WEB-1", "WEB-2"); code != http.StatusNoContent {
		t.Fatalf("the bulk edit: %d", code)
	}
	o := webtest.Next(t, me.events, `"op1":{`)
	if !strings.Contains(o, `"op1":{"ok":true,"msg":"1 issue changed. 1 was not:\nWEB-1: Done can only follow In Review."`) {
		t.Errorf("the outcome: %s", o)
	}
	if d := e.detail(t, "WEB-2"); d.Status != tracker.StatusDone {
		t.Errorf("WEB-2 is in %s", d.Status)
	}
	if d := e.detail(t, "WEB-1"); d.Status != tracker.StatusToDo {
		t.Errorf("WEB-1 is in %s", d.Status)
	}
}

// statusOffers says whether the issue's status menu in page offers status.
func statusOffers(page, status string) bool {
	_, menu, ok := strings.Cut(page, `<sb-dropdown id="issue-status"`)
	menu, _, _ = strings.Cut(menu, `</sb-dropdown>`)
	return ok && strings.Contains(menu, `<button slot="item" type="button" value="`+status+`">`)
}

// The workflow's "needs attention" flag: an Admin sets it on Blocked in
// the settings, and Blocked then shows with the warning lozenge and its
// "!" marker on the board's lane, in the list, on the issue, in its
// status menu and in its chips.
func TestStatusAttention(t *testing.T) {
	e, pr := boardEnv(t, 16)
	e.Account(t, "ada@example.com", "correct horse battery", people.Admin)
	admin := webtest.Client(t)
	e.Login(t, admin, "ada@example.com", "correct horse battery")
	settings := webtest.Listen(t, admin, e.URL+"/stream?tab=adm&v=settings:WEB", nil)
	webtest.Next(t, settings, `id="`+views.WorkflowID+`"`)
	blocked := ""
	for _, k := range pr.Keys {
		var st string
		e.DB.R.QueryRow(`SELECT status FROM issues WHERE key = ?`, k).Scan(&st)
		if st == tracker.StatusBlocked {
			blocked = k
		}
	}
	if blocked == "" {
		t.Fatal("no issue in Blocked")
	}
	guest, _, board := onBoard(t, e, "g1", "")
	if _, page := webtest.Get(t, guest, e.URL+"/"+blocked); strings.Contains(page, `data-cat="attention"`) {
		t.Fatal("Blocked needs attention before anyone said so")
	}

	if code, msg := webtest.Post(t, admin, e.URL+"/cmd/projects/status/attention", `{"tab":"adm","op":"a1","project":"WEB","status":"blocked","attention":true}`); code != http.StatusNoContent {
		t.Fatalf("attention: %d %s", code, msg)
	}
	f := webtest.Next(t, settings, `id="wf-att-blocked"`)
	if !regexp.MustCompile(`id="wf-att-blocked"[^>]* checked`).MatchString(f) {
		t.Error("the settings' box of Blocked is not checked")
	}
	f = webtest.Next(t, board, `data-lane="blocked"`)
	i := strings.Index(f, `data-lane="blocked"`)
	if j := strings.LastIndex(f[:i], "<section"); j < 0 || !strings.Contains(f[j:i], `data-cat="attention"`) {
		t.Error("the board's Blocked lane has no warning marker")
	}
	_, page := webtest.Get(t, guest, e.URL+"/"+blocked)
	if !strings.Contains(page, `value="blocked"><span part="hue lozenge status-attention"`) {
		t.Error("the issue's status menu shows Blocked without the warning lozenge")
	}
	if _, list := webtest.Get(t, guest, e.URL+"/issues?project=WEB&status=blocked"); !strings.Contains(list, `data-cat="attention"`) {
		t.Error("the list's Blocked has no warning lozenge")
	}
	// Unset, it is a lozenge of its category again.
	webtest.Post(t, admin, e.URL+"/cmd/projects/status/attention", `{"tab":"adm","op":"a2","project":"WEB","status":"blocked","attention":false}`)
	webtest.Next(t, settings, `"a2":{"ok":true`)
	if _, page := webtest.Get(t, guest, e.URL+"/"+blocked); strings.Contains(page, `data-cat="attention"`) {
		t.Error("Blocked still needs attention")
	}
}

// FR-157.10: Won't Do is dropped from the start, and an issue in it shows
// with the neutral lozenge on the issue, in its status menu and in the
// list; an Admin unsets and sets the flag in the settings, which refuse
// it on a status outside Done.
func TestStatusDropped(t *testing.T) {
	e, pr := boardEnv(t, 8)
	e.Account(t, "ada@example.com", "correct horse battery", people.Admin)
	admin := webtest.Client(t)
	e.Login(t, admin, "ada@example.com", "correct horse battery")
	settings := webtest.Listen(t, admin, e.URL+"/stream?tab=adm&v=settings:WEB", nil)
	f := webtest.Next(t, settings, `id="`+views.WorkflowID+`"`)
	if !regexp.MustCompile(`id="wf-drop-wont-do"[^>]* checked`).MatchString(f) || regexp.MustCompile(`id="wf-drop-done"[^>]* checked`).MatchString(f) {
		t.Error("the settings' Dropped boxes: Won't Do unchecked or Done checked")
	}
	// Datastar's data-attr:disabled overrules the attribute in the browser.
	if !regexp.MustCompile(`id="wf-drop-blocked"[^>]* disabled[^>]* data-attr:disabled="\(true\)`).MatchString(f) {
		t.Error("the Dropped box of Blocked, an In Progress status, is enabled")
	}
	if !regexp.MustCompile(`id="wf-drop-done"[^>]* data-attr:disabled="\(false\)`).MatchString(f) {
		t.Error("the Dropped box of Done is disabled")
	}
	key := pr.Keys[1]
	e.Do(t, tracker.SetStatus{By: tabs.By{Actor: people.Seeded[0], Op: "wd", At: time.Now()}, Issue: pr.IDs[key], Seen: 1 << 40, Status: tracker.StatusWontDo})
	guest := webtest.Client(t)
	_, page := webtest.Get(t, guest, e.URL+"/"+key)
	if !strings.Contains(page, `value="wont-do"><span part="hue lozenge status-dropped"`) {
		t.Error("the issue's status menu shows Won't Do without the neutral lozenge")
	}
	if _, list := webtest.Get(t, guest, e.URL+"/issues?project=WEB&status=wont-do"); !strings.Contains(list, `<span class="tk-lozenge" data-cat="dropped">`) {
		t.Error("the list's Won't Do has no neutral lozenge")
	}

	webtest.Post(t, admin, e.URL+"/cmd/projects/status/dropped", `{"tab":"adm","op":"d1","project":"WEB","status":"wont-do","dropped":false}`)
	webtest.Next(t, settings, `"d1":{"ok":true`)
	if _, page := webtest.Get(t, guest, e.URL+"/"+key); !strings.Contains(page, `value="wont-do"><span part="hue lozenge status-done"`) {
		t.Error("Won't Do unset is not a Done lozenge")
	}
	webtest.Post(t, admin, e.URL+"/cmd/projects/status/dropped", `{"tab":"adm","op":"d2","project":"WEB","status":"blocked","dropped":true}`)
	if f := webtest.Next(t, settings, `"d2":`); !strings.Contains(f, `Only a status of the Done category`) {
		t.Errorf("the refusal on Blocked: %s", f)
	}
}

// F32, DM-04: a status's category change and its removal write an event
// on every issue of the status, and a component's removal on every issue
// of the component, so each is a bulk edit's class: 3 at once a session.
func TestFanOutLimits(t *testing.T) {
	e, _ := boardEnv(t, 4)
	e.Account(t, "ada@example.com", "correct horse battery", people.Admin)
	admin := webtest.Client(t)
	e.Login(t, admin, "ada@example.com", "correct horse battery")
	webtest.Get(t, admin, e.URL+"/projects/WEB/settings")
	settings := webtest.Listen(t, admin, e.URL+"/stream?tab=adm&v=settings:WEB", nil)
	webtest.Next(t, settings, `id="`+views.WorkflowID+`"`)
	for i, cat := range []string{"todo", "inprogress", "todo"} {
		body := `{"tab":"adm","op":"c` + strconv.Itoa(i) + `","project":"WEB","status":"blocked","category":"` + cat + `"}`
		if code, msg := webtest.Post(t, admin, e.URL+"/cmd/projects/status/category", body); code != http.StatusNoContent {
			t.Fatalf("change %d: %d %s", i, code, msg)
		}
	}
	for _, x := range []struct{ path, body string }{
		{"/cmd/projects/status/category", `{"tab":"adm","op":"c3","project":"WEB","status":"blocked","category":"inprogress"}`},
		{"/cmd/projects/status/remove", `{"tab":"adm","op":"c4","project":"WEB","status":"blocked","move_to":"todo"}`},
		{"/cmd/projects/component/remove", `{"tab":"adm","op":"c5","project":"WEB","name":"core"}`},
	} {
		if code, _ := webtest.Post(t, admin, e.URL+x.path, x.body); code != http.StatusTooManyRequests {
			t.Errorf("%s after three at once: %d", x.path, code)
		}
	}
}
