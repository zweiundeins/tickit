package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/browsertest"
	"github.com/zweiundeins/tickit/internal/demo"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tabs"
	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/tracker/trackertest"
	"github.com/zweiundeins/tickit/internal/web/webtest"
	"github.com/zweiundeins/tickit/internal/wiki"
)

// longSummaries are like a real board's: long, with section marks, paths
// and URLs that have no place to break.
var longSummaries = []string{
	"Deploy §123 pricing and billing increments (CP v43 to v48) to prod",
	"Settle /develop/libretto/internal/pricing/increments/v48/migrations/0042_billing_cycle_backfill.sql",
	"https://example.com/a/very/long/link/that/never/breaks/anywhere/at/all?with=query&and=more",
	"Get counsel answers for §127 Disposition (Q-12, Q-18, Q-23, Q-24, Q-25) and run the follow-ups",
	"Fahrzeugausweisdatenerfassungsautomatisierungsprojektabschlussbericht",
}

// libBoard makes a project like the owner's LIB: every issue in To Do, the
// column before it empty, long summaries and a long epic.
func libBoard(t *testing.T, e *webtest.Env, key string, n int) {
	t.Helper()
	pr := trackertest.Board(t, e.W, key, 1)
	ctx := context.Background()
	lead := people.Seeded[0]
	at := time.Now().Add(-time.Minute)
	op := 0
	create := func(c tracker.CreateIssue) string {
		op++
		c.By = tabs.By{Actor: lead, Op: fmt.Sprintf("lib-%s-%d", key, op), At: at.Add(time.Duration(op) * time.Millisecond)}
		c.Project = pr.ID
		b, err := e.W.DoValue(ctx, func(tx *writer.Tx) ([]byte, error) { return c.ApplyResult(tx) })
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]string
		json.Unmarshal(b, &m)
		return m["id"]
	}
	epic := create(tracker.CreateIssue{Type: tracker.Epic, Summary: "Pricing and billing increments for the fleet plan (§123, §124)", Status: tracker.StatusToDo})
	for i := range n {
		create(tracker.CreateIssue{Type: tracker.Task, Summary: longSummaries[i%len(longSummaries)], Status: tracker.StatusToDo, Parent: epic, Labels: []string{"a-rather-long-label-name"}})
	}
}

// wider is an expression: the elements past the viewport's right edge,
// those inside a region that scrolls sideways (the board, a tab row, a
// table's region) left out.
const wider = `[...document.querySelectorAll('main *, header *')].filter((el) => {
	const r = el.getBoundingClientRect()
	if (r.width === 0 || r.right <= innerWidth + 1) return false
	for (let p = el.parentElement; p; p = p.parentElement) {
		const s = getComputedStyle(p)
		if ((s.overflowX === 'auto' || s.overflowX === 'scroll' || s.overflowX === 'hidden' || s.overflowX === 'clip') && p.getBoundingClientRect().right <= innerWidth + 1) return false
	}
	return getComputedStyle(el).position !== 'fixed'
}).slice(0, 5).map((el) => el.tagName.toLowerCase() + '.' + [...el.classList].join('.') + ' ' + Math.round(el.getBoundingClientRect().right))`

// cardsWider is an expression: the cards wider than their lane.
const cardsWider = `[...document.querySelectorAll('#board-lanes .tk-card')].filter((c) => {
	const r = c.getBoundingClientRect(), l = c.closest('.tk-lane').getBoundingClientRect()
	return r.left < l.left - 0.5 || r.right > l.right + 0.5
}).map((c) => c.id + ' ' + Math.round(c.getBoundingClientRect().width) + '/' + Math.round(c.closest('.tk-lane').getBoundingClientRect().width))`

// NFR-56.2: on a phone a lane is nearly the board's width with the next
// one peeking in, the board snaps per lane, an empty lane is narrow, a
// long lane scrolls under its head within the screen, and no card is
// wider than its lane; at a desktop's width no card is either.
func TestPhoneBoard(t *testing.T) {
	noTouchInFirefox(t)
	e := webtest.Start(t)
	libBoard(t, e, "LIB", 40)
	b := browsertest.Start(t)
	url := e.URL + "/projects/LIB/board"

	d := boardPage(t, b, url, 1400, 900)
	var over []string
	d.Eval(t, cardsWider, &over)
	if len(over) > 0 {
		t.Errorf("at 1400 px cards are wider than their lane: %v", over)
	}
	d.Close(t)

	p := touchPage(t, b, 390, 844)
	p.Navigate(t, url)
	ready(t, p, `document.getElementById('board-lanes').dataset.rev !== ''`)
	p.Eval(t, cardsWider, &over)
	if len(over) > 0 {
		t.Errorf("at 390 px cards are wider than their lane: %v", over)
	}
	p.Eval(t, wider, &over)
	if len(over) > 0 {
		t.Errorf("at 390 px these pass the screen's edge: %v", over)
	}
	var m struct {
		Snap                 string
		Todo, Empty, Inner   float64
		TodoH, InnerH        float64
		Scrolls, PageScrollW float64
	}
	p.Eval(t, `(() => {
		const todo = document.querySelector('.tk-lane[data-lane="todo"]'), empty = document.querySelector('.tk-lane[data-lane="selected"]'), list = todo.querySelector('.tk-lane__cards')
		return {snap: getComputedStyle(document.querySelector('.tk-board')).scrollSnapType, todo: todo.getBoundingClientRect().width, empty: empty.getBoundingClientRect().width,
			inner: innerWidth, todoH: todo.getBoundingClientRect().height, innerH: innerHeight, scrolls: list.scrollHeight - list.clientHeight, pageScrollW: document.documentElement.scrollWidth}
	})()`, &m)
	if !strings.Contains(m.Snap, "x") || !strings.Contains(m.Snap, "mandatory") {
		t.Errorf("the board snaps %q", m.Snap)
	}
	if m.Todo < 0.8*m.Inner || m.Todo >= m.Inner {
		t.Errorf("To Do is %.0f px wide in %.0f", m.Todo, m.Inner)
	}
	if m.Empty >= m.Todo*0.7 {
		t.Errorf("the empty lane is %.0f px wide, To Do %.0f", m.Empty, m.Todo)
	}
	if m.TodoH > m.InnerH || m.Scrolls <= 0 {
		t.Errorf("To Do is %.0f px tall in %.0f and scrolls by %.0f", m.TodoH, m.InnerH, m.Scrolls)
	}
	if m.PageScrollW > m.Inner {
		t.Errorf("the page scrolls sideways: %.0f", m.PageScrollW)
	}
	// A scroll that stops between two lanes snaps to one of them.
	p.Eval(t, `document.querySelector('.tk-board').scrollTo({left: 150, behavior: 'instant'}), true`, nil)
	p.Wait(t, `(() => { const b = document.querySelector('.tk-board'), pad = parseFloat(getComputedStyle(b).paddingLeft), x = b.getBoundingClientRect().left + pad
		return [...b.querySelectorAll('.tk-board__lanes > .tk-lane')].some((l) => Math.abs(l.getBoundingClientRect().left - x) < 2) })()`, 3*time.Second)
	// NFR-56.1: a card dragged by its grip onto the next lane's peek lands
	// there.
	p.Eval(t, `document.querySelector('.tk-board').scrollTo({left: document.querySelector('.tk-lane[data-lane="todo"]').offsetLeft - 16, behavior: 'instant'}), true`, nil)
	time.Sleep(300 * time.Millisecond)
	var r struct{ X, Y, TX, TY float64 }
	p.Eval(t, `(() => { const c = document.querySelector('.tk-lane[data-lane="todo"] .tk-card'), l = document.querySelector('.tk-lane[data-lane="todo"]').nextElementSibling
		const box = c.getBoundingClientRect(), lb = l.getBoundingClientRect()
		return {x: box.left + 7, y: box.top + box.height / 2, tx: (Math.max(lb.left, 0) + Math.min(lb.right, innerWidth)) / 2, ty: lb.top + 40} })()`, &r)
	var key, to string
	p.Eval(t, `document.querySelector('.tk-lane[data-lane="todo"] .tk-card').id.slice(2)`, &key)
	p.Eval(t, `document.querySelector('.tk-lane[data-lane="todo"]').nextElementSibling.dataset.lane`, &to)
	if r.TX >= 390 || r.TX <= r.X+100 {
		t.Fatalf("no peek of %s: at %v", to, r.TX)
	}
	// As in TestBoardTouchDrag: not while a view transition of the lanes
	// runs, when the browser hit-tests around them.
	p.Wait(t, `document.elementFromPoint(`+jsNum(r.X)+`, `+jsNum(r.Y)+`)?.closest('#c-`+key+`')`, 3*time.Second)
	touch(t, p, "touchStart", r.X, r.Y)
	p.Wait(t, `!document.querySelector('.tk-bd__ghost').hidden`, 2*time.Second)
	for i := 1; i <= 10; i++ {
		f := float64(i) / 10
		touch(t, p, "touchMove", r.X+(r.TX-r.X)*f, r.Y+(r.TY-r.Y)*f)
		time.Sleep(16 * time.Millisecond)
	}
	touch(t, p, "touchEnd", 0, 0)
	p.Wait(t, laneOf(key)+` === '`+to+`' && !document.querySelector('#c-`+key+`').dataset.state`, 3*time.Second)
	staffAxe(t, p)
	noErrors(t, p)
}

// NFR-56.3: on a phone the projects page's tables fit: no table scrolls
// sideways and nothing passes the screen's edge.
func TestPhoneProjects(t *testing.T) {
	e := webtest.Start(t)
	libBoard(t, e, "LIB", 2)
	trackertest.Board(t, e.W, "WEB", 4)
	b := browsertest.Start(t)
	p := b.NewPage(t, 390, 844)
	p.Navigate(t, e.URL+"/projects")
	ready(t, p, `document.querySelector('.tk-projects__row')`)
	var over []string
	p.Eval(t, `[...document.querySelectorAll('.tk-table-wrap')].filter((w) => w.scrollWidth > w.clientWidth + 1).map((w) => w.scrollWidth + '/' + w.clientWidth)`, &over)
	if len(over) > 0 {
		t.Errorf("tables scroll sideways: %v", over)
	}
	p.Eval(t, wider, &over)
	if len(over) > 0 {
		t.Errorf("these pass the screen's edge: %v", over)
	}
	staffAxe(t, p)
	noErrors(t, p)
}

// FR-01.4, NFR-56.4: Board, Backlog, Issues and Activity all show the
// project's tabs with their own current, its whole tab in sight, on a
// phone and a desktop; the Issues tab is the list filtered to the project
// under the project's name, and a filter that names no project or several
// takes the project's head away as it changes.
func TestProjectTabs(t *testing.T) {
	e := webtest.Start(t)
	libBoard(t, e, "LIB", 3)
	trackertest.Board(t, e.W, "WEB", 4)
	b := browsertest.Start(t)
	for _, w := range []int{390, 1280} {
		p := b.NewPage(t, w, 844)
		p.Navigate(t, e.URL+"/projects/LIB/board")
		for _, tab := range []string{"Board", "Backlog", "Issues", "Activity"} {
			if tab != "Board" {
				p.Eval(t, `[...document.querySelectorAll('.tk-tabnav a')].find((a) => a.textContent.trim() === '`+tab+`').click(), true`, nil)
			}
			ready(t, p, `document.querySelector('.tk-tabnav [aria-current=page]')?.textContent.trim() === '`+tab+`'`)
			var got struct {
				Eyebrow string
				InSight bool
				Over    []string
			}
			p.Eval(t, `(() => { const nav = document.querySelector('.tk-tabnav'), a = nav.querySelector('[aria-current=page]'), n = nav.getBoundingClientRect(), r = a.getBoundingClientRect()
				return {eyebrow: document.querySelector('main .tk-eyebrow')?.textContent.trim(), inSight: r.left >= n.left - 1 && r.right <= n.right + 1} })()`, &got)
			p.Eval(t, wider, &got.Over)
			if got.Eyebrow != "LIB · "+tab || !got.InSight || len(got.Over) > 0 {
				t.Errorf("at %d px %s: eyebrow %q, its tab in sight %t, past the edge %v", w, tab, got.Eyebrow, got.InSight, got.Over)
			}
		}
		// On the Issues tab the tabs sit right under the heading, as on the
		// board, the list's actions under them; on a phone the table fits.
		p.Navigate(t, e.URL+"/issues?project=LIB")
		ready(t, p, `document.querySelector('#list-tabs .tk-tabnav') && document.querySelector('.list-table')`)
		var lay struct{ Gap, Below, Scroll, Client float64 }
		p.Eval(t, `(() => { const h = document.querySelector('#list-head').getBoundingClientRect(), n = document.querySelector('#list-tabs .tk-tabnav').getBoundingClientRect(), a = document.querySelector('.list-actions').getBoundingClientRect(), w = document.querySelector('.list-region .tk-table-wrap')
			return {gap: n.top - h.bottom, below: a.top - n.bottom, scroll: w.scrollWidth, client: w.clientWidth} })()`, &lay)
		if lay.Gap < 0 || lay.Gap > 40 || lay.Below < 0 {
			t.Errorf("at %d px the tabs are %.0f px under the heading and the actions %.0f px under the tabs", w, lay.Gap, lay.Below)
		}
		if w < 600 && lay.Scroll > lay.Client+1 {
			t.Errorf("at %d px the issue table scrolls sideways: %.0f in %.0f", w, lay.Scroll, lay.Client)
		}
		var over []string
		p.Eval(t, wider, &over)
		if len(over) > 0 {
			t.Errorf("at %d px on the Issues tab these pass the screen's edge: %v", w, over)
		}
		// Off the Issues tab: no project in the filter, so no project's head.
		p.Navigate(t, e.URL+"/issues?project=LIB")
		ready(t, p, `document.querySelector('#list-tabs .tk-tabnav')`)
		p.Eval(t, `document.querySelector('.list-chips__clear').click(), true`, nil)
		p.Wait(t, `!document.querySelector('#list-tabs .tk-tabnav') && document.querySelector('#list-head h1')?.textContent.trim() === 'Issues'`, 5*time.Second)
		p.Navigate(t, e.URL+"/issues?project=LIB&project=WEB")
		ready(t, p, `document.querySelector('#list-head h1')`)
		var h1 string
		p.Eval(t, `document.querySelector('#list-head h1').textContent.trim() + (document.querySelector('#list-tabs .tk-tabnav') ? ' with tabs' : '')`, &h1)
		if h1 != "Issues" {
			t.Errorf("at %d px two projects' list is %q", w, h1)
		}
		noErrors(t, p)
		p.Close(t)
	}
}

// swipe drags a finger from x, y by dx, dy in twelve steps.
func swipe(t *testing.T, p *browsertest.Page, x, y, dx, dy float64) {
	t.Helper()
	touch(t, p, "touchStart", x, y)
	for i := 1; i <= 12; i++ {
		f := float64(i) / 12
		touch(t, p, "touchMove", x+dx*f, y+dy*f)
		time.Sleep(16 * time.Millisecond)
	}
	touch(t, p, "touchEnd", 0, 0)
	time.Sleep(600 * time.Millisecond)
}

// swipesPage swipes vertically over what sel finds and fails unless the
// page scrolled: back up when it has room above, else down. bottom first
// scrolls the page to its end, else to the end of what sel finds.
func swipesPage(t *testing.T, p *browsertest.Page, name, sel string, bottom bool) {
	swipesPageAt(t, p, name, sel, map[bool]string{true: `scrollTo(0, 1e7)`, false: `el.scrollIntoView({block: 'end', behavior: 'instant'})`}[bottom])
}

// swipesPageAt is swipesPage after pre, a statement with el, places the
// page.
func swipesPageAt(t *testing.T, p *browsertest.Page, name, sel, pre string) {
	t.Helper()
	var at struct{ X, Y, ScrollY, H float64 }
	p.Eval(t, `(() => { const el = document.querySelector('`+sel+`')
		`+pre+`
		const r = el.getBoundingClientRect(), top = Math.max(r.top, 60), end = Math.min(r.bottom, innerHeight)
		return {x: r.left + Math.min(r.width / 2, 120), y: (top + end) / 2, scrollY: scrollY, h: innerHeight} })()`, &at)
	time.Sleep(200 * time.Millisecond)
	p.Eval(t, `scrollY`, &at.ScrollY)
	dy := 250.0
	if at.ScrollY < 100 {
		dy = -250
	}
	dy = max(min(dy, at.H-10-at.Y), 10-at.Y)
	// Not while a view transition runs, when the browser hit-tests around
	// the lanes.
	p.Wait(t, `document.elementFromPoint(`+jsNum(at.X)+`, `+jsNum(at.Y)+`)?.closest('`+sel+`')`, 3*time.Second)
	swipe(t, p, at.X, at.Y, 0, dy)
	var after float64
	p.Eval(t, `scrollY`, &after)
	if dy > 0 && after >= at.ScrollY || dy < 0 && after <= at.ScrollY {
		t.Errorf("%s: a swipe by %.0f px over %s left the page at %.0f (from %.0f)", name, dy, sel, after, at.ScrollY)
	}
}

// NFR-56.5: on a phone a vertical swipe scrolls the page wherever the
// finger lands: a card, a column's head, an empty column, the tab row, a
// table, a feed at the page's end and a wiki page's comments at its end; a
// sideways swipe over the board scrolls the board.
func TestPhoneSwipes(t *testing.T) {
	noTouchInFirefox(t)
	e := webtest.Start(t)
	libBoard(t, e, "LIB", 30)
	for _, k := range []string{"WEB", "APP", "OPS", "DOC", "API", "CMS", "SHOP", "MAIL"} {
		trackertest.Board(t, e.W, k, 2)
	}
	d := webtest.Start(t)
	if _, err := demo.Seed(context.Background(), d.W, d.Server.Demo().Content(), time.Now(), 1); err != nil {
		t.Fatal(err)
	}
	var page string
	if err := d.DB.R.QueryRow(`SELECT id FROM pages WHERE title = 'Deploy to production'`).Scan(&page); err != nil {
		t.Fatal(err)
	}
	b := browsertest.Start(t)
	p := touchPage(t, b, 390, 844)

	p.Navigate(t, e.URL+"/projects/LIB/board")
	ready(t, p, `document.getElementById('board-lanes').dataset.rev !== ''`)
	// Over a card the lane at its top hands the swipe to the page.
	swipesPageAt(t, p, "board", `.tk-lane[data-lane="todo"] .tk-card__title`, `el.closest('.tk-lane__cards').scrollTop = 0; scrollTo(0, el.closest('.tk-lane').getBoundingClientRect().top + scrollY - 120)`)
	swipesPage(t, p, "board", `.tk-lane[data-lane="todo"] .tk-lane__head`, false)
	swipesPage(t, p, "board", `.tk-lane[data-lane="selected"]`, false)
	swipesPage(t, p, "board", `.tk-tabnav`, false)
	var r struct{ X, Y, Left float64 }
	p.Eval(t, `(() => { const c = document.querySelector('.tk-lane[data-lane="todo"] .tk-card__title'); c.scrollIntoView({block: 'center', behavior: 'instant'}); const b = c.getBoundingClientRect()
		return {x: Math.min(b.left + b.width / 2, 330), y: b.top + b.height / 2, left: document.querySelector('.tk-board').scrollLeft} })()`, &r)
	swipe(t, p, r.X, r.Y, -200, 0)
	var left float64
	p.Eval(t, `document.querySelector('.tk-board').scrollLeft`, &left)
	if left == r.Left {
		t.Errorf("a sideways swipe left the board at %.0f", left)
	}

	// A short screen, so that the projects' table is longer than it.
	s := touchPage(t, b, 390, 480)
	s.Navigate(t, e.URL+"/projects")
	ready(t, s, `document.querySelector('.tk-projects__row')`)
	swipesPage(t, s, "projects", `.tk-table-wrap`, false)
	noErrors(t, s)
	s.Close(t)

	p.Navigate(t, d.URL+"/spaces/ENG")
	ready(t, p, `document.querySelector('.tk-vfeed__list')`)
	time.Sleep(500 * time.Millisecond)
	swipesPage(t, p, "space, at its end", `.tk-vfeed__list`, true)

	p.Navigate(t, d.URL+wiki.PageURL("ENG", page, "Deploy to production"))
	ready(t, p, `document.querySelector('.wk-comments')`)
	swipesPage(t, p, "page, at its end", `.wk-comments`, true)
	noErrors(t, p)
}

// NFR-56.3: on a phone an activity entry wraps onto a second line rather
// than cut its issue chip at the box's edge.
func TestPhoneFeed(t *testing.T) {
	d := webtest.Start(t)
	if _, err := demo.Seed(context.Background(), d.W, d.Server.Demo().Content(), time.Now(), 1); err != nil {
		t.Fatal(err)
	}
	b := browsertest.Start(t)
	p := b.NewPage(t, 390, 844)
	p.Navigate(t, d.URL+"/")
	ready(t, p, `document.querySelector('.tk-vfeed__text > .issue-chip')`)
	var cut []string
	p.Eval(t, `[...document.querySelectorAll('.tk-vfeed__text > :is(.issue-chip, .tk-lozenge)')].filter((c) => { const r = c.getBoundingClientRect(), t = c.parentElement.getBoundingClientRect()
		return r.width > 0 && (r.right > t.right + 0.5 || r.bottom > t.bottom + 0.5) }).map((c) => c.textContent.trim().slice(0, 30))`, &cut)
	if len(cut) > 0 {
		t.Errorf("cut at the feed's edge: %q", cut)
	}
	noErrors(t, p)
}

// NFR-56.3: on a phone an issue's head takes the screen's width (the faces
// sit beside the type and key, not in a column of their own), its details
// keep most of the box for their values, and the tracker's and wiki's
// pages pass no edge; on a touch screen the header's controls are the
// larger size.
func TestPhoneIssue(t *testing.T) {
	e, _ := seededDemo(t)
	var page string
	if err := e.DB.R.QueryRow(`SELECT '/spaces/' || s.key || '/pages/' || p.id FROM pages p JOIN spaces s ON s.id = p.space_id WHERE p.state = 'current' AND p.home = 0 LIMIT 1`).Scan(&page); err != nil {
		t.Fatal(err)
	}
	b := browsertest.Start(t)
	p := staffPage(t, e, b, "ada@example.com", 390)
	p.Navigate(t, e.URL+"/WEB-12")
	ready(t, p, `document.querySelector('#issue-main[data-pid]') && document.querySelector('#issue-side .tk-props') && document.querySelector('.tk-issue__presence .tk-presence__item')`)
	// The details start folded (FR-13.2): open them to measure a value.
	p.Eval(t, `(document.querySelector('#issue-side .tk-issue__fold').click(), true)`, nil)
	p.Wait(t, `document.querySelector('#issue-side .tk-props').checkVisibility()`, time.Second)
	var got struct{ Title, Head, Key, Faces, Value, Box float64 }
	p.Eval(t, `(() => { const r = (s) => document.querySelector(s).getBoundingClientRect()
		const dd = [...document.querySelectorAll('#issue-side .tk-props dd')].find((d) => d.checkVisibility())
		return {title: r('.tk-issue__titlerow').width, head: r('.tk-issue__head').width, key: r('.tk-issue__key').top, faces: r('.tk-issue__presence').top,
			value: dd.getBoundingClientRect().width, box: r('#issue-side').width} })()`, &got)
	if got.Title < 0.95*got.Head {
		t.Errorf("the summary takes %.0f of the head's %.0f px", got.Title, got.Head)
	}
	if got.Faces > got.Key+40 || got.Faces < got.Key-40 {
		t.Errorf("the faces sit at %.0f, the key's line at %.0f", got.Faces, got.Key)
	}
	if got.Value < 0.6*got.Box {
		t.Errorf("a detail's value has %.0f of the box's %.0f px", got.Value, got.Box)
	}
	for _, path := range []string{"/WEB-12", "/", "/projects/WEB/board", "/projects/WEB/backlog", "/issues?project=WEB", "/search?q=checkout", page, "/account"} {
		p.Navigate(t, e.URL+path)
		ready(t, p, "")
		var over []string
		p.Eval(t, wider, &over)
		if len(over) > 0 {
			t.Errorf("%s: these pass the screen's edge at 390 px: %v", path, over)
		}
	}
	noErrors(t, p)
	// A finger gets the header's larger controls.
	if browsertest.Engine() == "firefox" {
		return
	}
	tp := touchPage(t, b, 390, 844)
	tp.Navigate(t, e.URL+"/")
	ready(t, tp, "")
	var small []string
	tp.Eval(t, `[...document.querySelectorAll('.tk-header .tk-btn')].filter((b) => b.checkVisibility() && !b.closest('[popover]') && b.getBoundingClientRect().height < 40).map((b) => b.className)`, &small)
	if len(small) > 0 {
		t.Errorf("header controls under 40 px on a touch screen: %v", small)
	}
}
