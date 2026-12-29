package web_test

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tabs"
	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/web/webtest"
	"github.com/zweiundeins/tickit/internal/wiki"
)

// DM-07.1: a moderator hides a page's version, which leaves its history
// and compare for everyone but staff, and an image, which every open page
// that shows it replaces within two ticks.
func TestModerateVersionsAndImages(t *testing.T) {
	e := seededEnv(t)
	e.Account(t, "mo@example.com", "correct horse battery", people.Moderator)
	mo, g := webtest.Client(t), webtest.Client(t)
	e.Login(t, mo, "mo@example.com", "correct horse battery")
	webtest.Get(t, g, e.URL+"/")

	// A seeded page whose newest version shows an image of the library.
	var page, key, title, body string
	if err := e.DB.R.QueryRow(`SELECT p.id, s.key, p.title, v.doc FROM pages p JOIN spaces s ON s.id = p.space_id
		JOIN page_versions v ON v.page_id = p.id AND v.number = (SELECT max(number) FROM page_versions WHERE page_id = p.id)
		WHERE v.doc LIKE '%"imageId"%' ORDER BY p.id LIMIT 1`).Scan(&page, &key, &title, &body); err != nil {
		t.Fatalf("no seeded page with an image: %v", err)
	}
	img := regexp.MustCompile(`"imageId":"([^"]+)"`).FindStringSubmatch(body)[1]
	reader := webtest.Listen(t, g, e.URL+"/stream?tab=gtab&v=pagedoc:"+page, nil)
	webtest.Next(t, reader, "/img/lib/"+img)
	start := time.Now()
	if code, b := webtest.Post(t, mo, e.URL+"/cmd/moderation/act", `{"tab":"tab1","op":"m1","action":"hide","kind":"image","id":"`+img+`","reason":"not here"}`); code != http.StatusNoContent {
		t.Fatalf("hide the image: %d %s", code, b)
	}
	frame := webtest.Next(t, reader, "Image hidden by a moderator")
	if took := time.Since(start); took > time.Second {
		t.Errorf("the hidden image left the open page after %s", took)
	}
	if strings.Contains(frame, "/img/lib/"+img+`"`) {
		t.Error("the frame still shows the hidden image")
	}
	if code, _ := webtest.Get(t, g, e.URL+"/img/lib/"+img); code != http.StatusNotFound {
		t.Errorf("the hidden image is served: %d", code)
	}
	if code, page := webtest.Get(t, mo, e.URL+"/moderation"); code != http.StatusOK || !strings.Contains(page, `data-id="`+img+`"`) {
		t.Errorf("the moderation page lists no hidden image: %d", code)
	}
	webtest.Post(t, mo, e.URL+"/cmd/moderation/act", `{"tab":"tab1","op":"m2","action":"restore","kind":"image","id":"`+img+`"}`)
	webtest.Next(t, reader, "/img/lib/"+img)

	// A version: the newest of a seeded page with at least three.
	var vpage, vkey, vtitle string
	var n int
	if err := e.DB.R.QueryRow(`SELECT v.page_id, s.key, p.title, max(v.number) FROM page_versions v JOIN pages p ON p.id = v.page_id
		JOIN spaces s ON s.id = p.space_id GROUP BY v.page_id HAVING max(v.number) >= 3 ORDER BY v.page_id LIMIT 1`).Scan(&vpage, &vkey, &vtitle, &n); err != nil {
		t.Fatalf("no seeded page with three versions: %v", err)
	}
	history := wiki.PageURL(vkey, vpage, vtitle)
	history = strings.TrimSuffix(history, "/"+wiki.Slug(vtitle)) + "/history"
	v2 := wiki.VersionURL(vkey, vpage, 2)
	if _, h := webtest.Get(t, g, e.URL+history); !strings.Contains(h, `href="`+v2+`"`) {
		t.Fatalf("the history does not list version 2")
	}
	hist := webtest.Listen(t, g, e.URL+"/stream?tab=htab&v=history:"+vpage, nil)
	webtest.Next(t, hist, `href="`+v2+`"`)
	if code, b := webtest.Post(t, mo, e.URL+"/cmd/moderation/act", `{"tab":"tab1","op":"m3","action":"hide","kind":"version","id":"`+vpage+`.2","reason":"spam"}`); code != http.StatusNoContent {
		t.Fatalf("hide the version: %d %s", code, b)
	}
	if o := outcome(t, e, people.Person{}, "m3"); !o.OK {
		t.Fatalf("hide the version: %+v", o)
	}
	if ev := webtest.Next(t, hist, `id="`+"page-history"); strings.Contains(ev, `href="`+v2+`"`) {
		t.Error("the open history still lists the hidden version")
	}
	if _, h := webtest.Get(t, g, e.URL+history); strings.Contains(h, `href="`+v2+`"`) {
		t.Error("the history lists the hidden version")
	}
	if code, _ := webtest.Get(t, g, e.URL+v2); code != http.StatusNotFound {
		t.Errorf("a guest opens the hidden version: %d", code)
	}
	compare := strings.TrimSuffix(v2, "/versions/2") + "/compare?from=1&to=2"
	if code, _ := webtest.Get(t, g, e.URL+compare); code != http.StatusNotFound {
		t.Errorf("a guest compares the hidden version: %d", code)
	}
	if code, h := webtest.Get(t, mo, e.URL+history); code != http.StatusOK || !strings.Contains(h, `href="`+v2+`"`) || !strings.Contains(h, "hidden by a moderator") {
		t.Errorf("the moderator's history: %d", code)
	}
	if code, _ := webtest.Get(t, mo, e.URL+v2); code != http.StatusOK {
		t.Errorf("the moderator opens the hidden version: %d", code)
	}
	if code, _ := webtest.Post(t, mo, e.URL+"/cmd/moderation/act", `{"tab":"tab1","op":"m4","action":"hide","kind":"version","id":"`+vpage+`.`+strconv.Itoa(n)+`"}`); code != http.StatusNoContent {
		t.Errorf("hide the newest version: %d", code)
	}
	if o := outcome(t, e, people.Person{}, "m4"); o.OK {
		t.Error("the newest version was hidden")
	}
}

// DM-08: any visitor reports something with a reason; moderators see the
// open reports first, and hiding the thing or dismissing settles them.
func TestReports(t *testing.T) {
	e := seededEnv(t)
	e.Account(t, "mo@example.com", "correct horse battery", people.Moderator)
	mo, g := webtest.Client(t), webtest.Client(t)
	e.Login(t, mo, "mo@example.com", "correct horse battery")
	webtest.Get(t, g, e.URL+"/")
	me := guest(t, e, g)
	issue := guestIssue(t, e, me, "Buy cheap watches")
	var page, key, title string
	if err := e.DB.R.QueryRow(`SELECT p.id, s.key, p.title FROM pages p JOIN spaces s ON s.id = p.space_id WHERE p.home = 0 ORDER BY p.id LIMIT 1`).Scan(&page, &key, &title); err != nil {
		t.Fatal(err)
	}
	if _, html := webtest.Get(t, g, e.URL+wiki.PageURL(key, page, title)); !strings.Contains(html, `data-report-kind="page"`) || !strings.Contains(html, `id="report"`) {
		t.Error("the page offers no Report")
	}
	code, _ := webtest.Post(t, g, e.URL+"/cmd/report", `{"tab":"tab1","op":"r0","kind":"page","id":"`+page+`","reason":"  "}`)
	if o := outcome(t, e, people.Person{}, "r0"); code != http.StatusNoContent || o.OK || o.Field != "reason" {
		t.Errorf("a report without a reason: %d %+v", code, o)
	}
	for op, body := range map[string]string{
		"r1": `{"tab":"tab1","op":"r1","kind":"page","id":"` + page + `","reason":"Wrong figures"}`,
		"r2": `{"tab":"tab1","op":"r2","kind":"issue","id":"` + issue + `","reason":"Spam"}`,
	} {
		if code, b := webtest.Post(t, g, e.URL+"/cmd/report", body); code != http.StatusNoContent {
			t.Fatalf("report %s: %d %s", op, code, b)
		}
	}
	stream := webtest.Listen(t, mo, e.URL+"/stream?tab=mt&v=moderation:", nil)
	frame := webtest.Next(t, stream, "Open reports")
	if i, j := strings.Index(frame, "Open reports"), strings.Index(frame, "Newest from visitors"); i < 0 || j < i || !strings.Contains(frame, "Wrong figures") || !strings.Contains(frame, "Spam") {
		t.Errorf("the open reports do not come first: %d %d", i, j)
	}
	if code, _ := webtest.Post(t, mo, e.URL+"/cmd/moderation/act", `{"tab":"mt","op":"m1","action":"hide","kind":"issue","id":"`+issue+`","reason":"spam"}`); code != http.StatusNoContent {
		t.Fatalf("hide: %d", code)
	}
	var report int64
	e.DB.R.QueryRow(`SELECT id FROM reports WHERE kind = 'page' AND closed_at IS NULL`).Scan(&report)
	if code, _ := webtest.Post(t, mo, e.URL+"/cmd/moderation/dismiss", `{"tab":"mt","op":"m2","report":`+strconv.FormatInt(report, 10)+`}`); code != http.StatusNoContent {
		t.Fatalf("dismiss: %d", code)
	}
	for outcome, n := range map[string]int{"acted": 1, "dismissed": 1} {
		if got := rowCount(t, e, `SELECT count(*) FROM reports WHERE outcome = ? AND closed_at IS NOT NULL`, outcome); got != n {
			t.Errorf("%d reports %s", got, outcome)
		}
	}
	if code, _ := webtest.Post(t, g, e.URL+"/cmd/moderation/dismiss", `{"tab":"tab1","op":"r3","report":1}`); code != http.StatusForbidden {
		t.Errorf("a guest dismisses a report: %d", code)
	}
}

// US-134, US-137: a visitor's page comment is in the moderation queue,
// linked to its page, and hiding it writes the comment, not its id, into
// the security log.
func TestModerationQueuePageComments(t *testing.T) {
	e := seededEnv(t)
	e.Account(t, "mo@example.com", "correct horse battery", people.Moderator)
	mo, g := webtest.Client(t), webtest.Client(t)
	e.Login(t, mo, "mo@example.com", "correct horse battery")
	webtest.Get(t, g, e.URL+"/")
	var page string
	if err := e.DB.R.QueryRow(`SELECT id FROM pages WHERE home = 0 ORDER BY id LIMIT 1`).Scan(&page); err != nil {
		t.Fatal(err)
	}
	if code, body := act(t, e, g, "/cmd/pages/comment", "tab1", map[string]any{"page": page, "body": "Buy cheap watches"}); code != http.StatusNoContent {
		t.Fatalf("comment: %d %s", code, body)
	}
	var id string
	if err := e.DB.R.QueryRow(`SELECT id FROM comments WHERE subject = 'page' AND subject_id = ?`, page).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, html := webtest.Get(t, mo, e.URL+"/moderation"); !strings.Contains(html, "Buy cheap watches") || !strings.Contains(html, `href="/pages/`+page+`"`) || !strings.Contains(html, `data-id="`+id+`"`) {
		t.Fatal("the moderation page does not list the page comment")
	}
	if code, b := webtest.Post(t, mo, e.URL+"/cmd/moderation/act", `{"tab":"mt","op":"m1","action":"hide","kind":"comment","id":"`+id+`","reason":"spam"}`); code != http.StatusNoContent {
		t.Fatalf("hide: %d %s", code, b)
	}
	var detail string
	if err := e.DB.R.QueryRow(`SELECT detail FROM security_log WHERE kind = ? ORDER BY id DESC LIMIT 1`, people.EventModeration).Scan(&detail); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(detail, id) || !strings.Contains(detail, "Buy cheap watches") {
		t.Errorf("the security log says %q", detail)
	}
}

// US-135, DM-07.1, DM-07.4: a moderator's Hide on a page moves it to the
// trash through moderation, with the reason in the log, and sends the tab
// where Move to trash does; a guest's open tab loses its text within two
// ticks and its page answers 404; the log offers Restore while the page is
// hidden, and Restore from the trash is logged too.
func TestModeratorHidesPage(t *testing.T) {
	e := seededEnv(t)
	e.Account(t, "mo@example.com", "correct horse battery", people.Moderator)
	mo, g := webtest.Client(t), webtest.Client(t)
	e.Login(t, mo, "mo@example.com", "correct horse battery")
	webtest.Get(t, g, e.URL+"/")
	var page, key, title, word string
	if err := e.DB.R.QueryRow(`SELECT p.id, s.key, p.title, p.title FROM pages p JOIN spaces s ON s.id = p.space_id
		WHERE p.home = 0 AND p.state = 'current' AND NOT EXISTS (SELECT 1 FROM pages c WHERE c.parent_id = p.id) ORDER BY p.id LIMIT 1`).Scan(&page, &key, &title, &word); err != nil {
		t.Fatal(err)
	}
	if _, html := webtest.Get(t, mo, e.URL+wiki.PageURL(key, page, title)); !strings.Contains(html, `commandfor="page-hide"`) || !strings.Contains(html, `id="page-hide"`) {
		t.Error("a moderator's page offers no Hide")
	}
	if _, html := webtest.Get(t, g, e.URL+wiki.PageURL(key, page, title)); strings.Contains(html, `id="page-hide"`) {
		t.Error("a guest's page offers Hide")
	}
	reader := webtest.Listen(t, g, e.URL+"/stream?tab=gtab&v=pagedoc:"+page, nil)
	webtest.Next(t, reader, `id="page-body"`)
	if code, _ := webtest.Post(t, g, e.URL+"/cmd/pages/hide", `{"tab":"gtab","op":"g1","page":"`+page+`","reason":"mine"}`); code != http.StatusForbidden {
		t.Errorf("a guest's Hide: %d", code)
	}
	code, body := webtest.Post(t, mo, e.URL+"/cmd/pages/hide", `{"tab":"tab1","op":"h1","page":"`+page+`","reason":"Spam"}`)
	if code != http.StatusOK || !strings.Contains(body, `"_goto"`) || !strings.Contains(body, "trashed="+page) {
		t.Fatalf("hide: %d %s", code, body)
	}
	frame := webtest.Next(t, reader, `id="page-body"`)
	if strings.Contains(frame, "<p") {
		t.Errorf("the guest's open tab still shows the text: %s", frame)
	}
	var action, kind, reason, state string
	if err := e.DB.R.QueryRow(`SELECT action, target_kind, reason, (SELECT state FROM pages WHERE id = ?) FROM moderation_log WHERE target_id = ?`, page, page).Scan(&action, &kind, &reason, &state); err != nil {
		t.Fatalf("the hide is not in the moderation log: %v", err)
	}
	if action != "hide" || kind != "page" || reason != "Spam" || state != "trashed" {
		t.Errorf("the log says %s %s %q, the page is %s", action, kind, reason, state)
	}
	if code, _ := webtest.Get(t, g, e.URL+wiki.PageURL(key, page, title)); code != http.StatusNotFound {
		t.Errorf("a guest's page of the hidden page: %d", code)
	}
	if _, html := webtest.Get(t, mo, e.URL+wiki.PageURL(key, page, title)); !strings.Contains(html, "A moderator hid this page") {
		t.Error("the moderator's page does not say it is hidden")
	}
	restore := `data-action="restore" data-attr:aria-busy="$_mod.op !== &#39;&#39; ? &#39;true&#39; : false" data-id="` + page + `" data-kind="page"`
	if _, html := webtest.Get(t, mo, e.URL+"/moderation"); !strings.Contains(html, restore) {
		t.Error("the moderation log offers no Restore of the hidden page")
	}
	if code, _ := webtest.Post(t, mo, e.URL+"/cmd/pages/restore", `{"tab":"tab1","op":"h2","page":"`+page+`"}`); code != http.StatusNoContent {
		t.Fatalf("restore from the trash: %d", code)
	}
	var n int
	e.DB.R.QueryRow(`SELECT count(*) FROM moderation_log WHERE target_id = ? AND action = 'restore'`, page).Scan(&n)
	if e.DB.R.QueryRow(`SELECT state FROM pages WHERE id = ?`, page).Scan(&state); state != "current" || n != 1 {
		t.Errorf("after the restore: %s, %d restores in the log", state, n)
	}
	if _, html := webtest.Get(t, mo, e.URL+"/moderation"); strings.Contains(html, restore) {
		t.Error("the log offers Restore of a page no longer hidden")
	}
}

// F7 (security scan), DM-07.1: an issue a moderator hid leaves the open
// tabs of everyone else, and its views and description versions answer
// 404 to them, as its page answers 410; moderators keep seeing it.
func TestHiddenIssueLeavesItsViews(t *testing.T) {
	e := seededEnv(t)
	e.Account(t, "mo@example.com", "correct horse battery", people.Moderator)
	mo, g, r := webtest.Client(t), webtest.Client(t), webtest.Client(t)
	e.Login(t, mo, "mo@example.com", "correct horse battery")
	webtest.Get(t, r, e.URL+"/")
	issue := guestIssue(t, e, guest(t, e, g), "Call 555 0199 for Jo")
	views := "issue:" + issue + ",issue-desc:" + issue + ",issue-at:" + issue + ".1"
	reader := webtest.Listen(t, r, e.URL+"/stream?tab=rtab&v="+views, nil)
	webtest.Next(t, reader, "Call 555 0199")
	if code, _ := webtest.Post(t, mo, e.URL+"/cmd/moderation/act", `{"tab":"mt","op":"m1","action":"hide","kind":"issue","id":"`+issue+`","reason":"doxxing"}`); code != http.StatusNoContent {
		t.Fatalf("hide: %d", code)
	}
	frame := webtest.Next(t, reader, "This issue was hidden")
	if strings.Contains(frame, "555 0199") || strings.Contains(frame, "doxxing") {
		t.Errorf("the reader's open tab still shows the hidden issue: %s", frame)
	}
	for _, url := range []string{"/stream?tab=rtab2&v=issue:" + issue, "/stream?tab=rtab3&v=issue-desc:" + issue,
		"/stream?tab=rtab4&v=issue-at:" + issue + ".1", "/issues/" + issue + "/description?v=1"} {
		if code, body := webtest.Get(t, r, e.URL+url); code != http.StatusNotFound || strings.Contains(body, "555 0199") {
			t.Errorf("a reader's %s: %d", url, code)
		}
	}
	webtest.Get(t, mo, e.URL+"/")
	stream := webtest.Listen(t, mo, e.URL+"/stream?tab=mtab&v=issue:"+issue, nil)
	if frame := webtest.Next(t, stream, `id="issue-main"`); !strings.Contains(frame, "555 0199") {
		t.Error("the moderator's view of the hidden issue shows no summary")
	}
}

// F8, F9, F12 (security scan), DM-07.1: a moderator hides a page its
// author trashed, and hides and deletes pages of an archived space; a
// hidden page leaves the space's trash and its address for everyone but
// staff, and the moderation page calls only those hidden.
func TestModeratorHidesTrashedAndArchivedPages(t *testing.T) {
	e := seededEnv(t)
	e.Account(t, "mo@example.com", "correct horse battery", people.Moderator)
	mo, g := webtest.Client(t), webtest.Client(t)
	e.Login(t, mo, "mo@example.com", "correct horse battery")
	me := guest(t, e, g)
	var space, key string
	if err := e.DB.R.QueryRow(`SELECT id, key FROM spaces ORDER BY key LIMIT 1`).Scan(&space, &key); err != nil {
		t.Fatal(err)
	}
	newPage := func(title string) string {
		id := tracker.NewID()
		by := tabs.By{Actor: me, Op: "create-" + id[:8], At: time.Now()}
		e.Do(t, tabs.Act{Session: "s-" + me.ID, Tab: "tabx", By: by, Cmd: wiki.CreatePage{By: by, ID: id, Space: space, Title: title}})
		return id
	}
	mod := func(op, action, id string) {
		t.Helper()
		if code, b := webtest.Post(t, mo, e.URL+"/cmd/moderation/act", `{"tab":"mt","op":"`+op+`","action":"`+action+`","kind":"page","id":"`+id+`","reason":"spam"}`); code != http.StatusNoContent {
			t.Fatalf("%s: %d %s", action, code, b)
		}
	}
	state := func(id string) (st, by string) {
		e.DB.R.QueryRow(`SELECT state, trashed_by FROM pages WHERE id = ?`, id).Scan(&st, &by)
		return st, by
	}

	title := "Jo lives at 1 Elm St"
	own := newPage(title)
	by := tabs.By{Actor: me, Op: "trash-own", At: time.Now()}
	e.Do(t, tabs.Act{Session: "s-" + me.ID, Tab: "tabx", By: by, Cmd: wiki.TrashPage{By: by, Page: own}})
	if _, html := webtest.Get(t, mo, e.URL+"/moderation"); strings.Contains(html, `<span class="tk-admin__status tk-admin__status--warn">Hidden</span>`) {
		t.Error("the moderation page calls a page its author trashed hidden")
	}
	mod("m1", "hide", own)
	if _, by := state(own); by == me.ID {
		t.Error("the moderator's hide of a trashed page changed nothing")
	}
	if code, _ := webtest.Get(t, g, e.URL+wiki.PageURL(key, own, title)); code != http.StatusNotFound {
		t.Errorf("a guest's page of the hidden page: %d", code)
	}
	href := wiki.PageURL(key, own, title)
	if _, html := webtest.Get(t, g, e.URL+"/spaces/"+key+"/trash"); strings.Contains(html, title) || strings.Contains(html, href) {
		t.Error("the guest's trash lists the hidden page")
	}
	if _, html := webtest.Get(t, mo, e.URL+"/spaces/"+key+"/trash"); !strings.Contains(html, href) {
		t.Error("the moderator's trash leaves out the hidden page")
	}

	hide, del := newPage("Spam one"), newPage("Spam two")
	e.Do(t, writer.Func(func(tx *writer.Tx) error { return access.SetArchived(tx, access.SpaceScope(space), true) }))
	mod("m2", "hide", hide)
	mod("m3", "delete", del)
	if st, _ := state(hide); st != "trashed" {
		t.Errorf("hidden in an archived space: %s", st)
	}
	if st, _ := state(del); st != "deleted" {
		t.Errorf("deleted in an archived space: %s", st)
	}
	if _, html := webtest.Get(t, g, e.URL+"/spaces/"+key+"/trash"); strings.Contains(html, "Spam one") {
		t.Error("the guest's trash lists a page the moderator hid")
	}
}
