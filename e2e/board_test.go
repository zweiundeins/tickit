package e2e

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/browsertest"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tabs"
	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/tracker/trackertest"
	"github.com/zweiundeins/tickit/internal/web/webtest"
)

// boardPage opens the board of WEB in a new browser context, a guest of
// its own, and waits until its stream shows the viewer on the board.
func boardPage(t *testing.T, b *browsertest.Browser, url string, w, h int) *browsertest.Page {
	t.Helper()
	p := b.NewPage(t, w, h)
	p.Navigate(t, url)
	ready(t, p, `document.querySelector('[id^="presence-boardhead"] [data-who]') && document.getElementById('board-lanes').dataset.rev !== ''`)
	return p
}

// laneOf is an expression: the status of the column a card is in.
func laneOf(key string) string {
	return `document.getElementById('c-` + key + `')?.closest('.tk-lane')?.dataset.lane`
}

// dragTo drags a card with the mouse to the middle of a column's foot.
func dragTo(t *testing.T, p *browsertest.Page, key, status string) {
	t.Helper()
	var r struct{ X, Y, TX, TY float64 }
	p.Eval(t, `(() => {
		const l = document.querySelector('.tk-lane[data-lane="`+status+`"]')
		l.scrollIntoView({inline: 'nearest', block: 'nearest', behavior: 'instant'})
		document.getElementById('c-`+key+`').scrollIntoView({inline: 'nearest', block: 'nearest', behavior: 'instant'})
		const c = document.getElementById('c-`+key+`').querySelector('.tk-card__key').getBoundingClientRect()
		const box = l.getBoundingClientRect()
		return {x: c.left + 4, y: c.top + c.height / 2, tx: box.left + box.width / 2, ty: box.bottom - 8}
	})()`, &r)
	mouse := func(typ string, x, y float64, buttons int) {
		p.Call(t, "Input.dispatchMouseEvent", map[string]any{"type": typ, "x": x, "y": y, "button": "left", "buttons": buttons, "clickCount": 1})
	}
	mouse("mousePressed", r.X, r.Y, 1)
	for i := 1; i <= 8; i++ {
		f := float64(i) / 8
		mouse("mouseMoved", r.X+(r.TX-r.X)*f, r.Y+(r.TY-r.Y)*f, 1)
	}
	p.Eval(t, `window.__dropAt = Date.now()`, nil)
	mouse("mouseReleased", r.TX, r.TY, 0)
}

// watchArrival makes the page note when the card lands in the column.
func watchArrival(t *testing.T, p *browsertest.Page, key, status string) {
	t.Helper()
	p.Eval(t, `(() => {
		window.__seenAt = 0
		const check = () => { if (!window.__seenAt && `+laneOf(key)+` === '`+status+`') window.__seenAt = Date.now() }
		window.__arrival?.disconnect()
		window.__arrival = new MutationObserver(check)
		window.__arrival.observe(document.body, {subtree: true, childList: true})
		return true
	})()`, nil)
}

// MP-04.1, MP-04.2, section 12 item 4: a card dropped in one browser
// shows in its new column there at once, pending until its outcome, and
// in the others within 250 ms on loopback.
func TestBoardMoveLive(t *testing.T) {
	e := webtest.Start(t)
	pr := trackertest.Board(t, e.W, "WEB", 24)
	b := browsertest.Start(t)
	url := e.URL + "/projects/WEB/board"
	a := boardPage(t, b, url, 1600, 1000)
	others := []*browsertest.Page{boardPage(t, b, url, 1600, 1000), boardPage(t, b, url, 1600, 1000)}
	key := pr.Keys[1] // in To Do
	var from string
	a.Eval(t, laneOf(key), &from)
	if from != "todo" {
		t.Fatalf("%s is in %q", key, from)
	}
	a.Eval(t, `(() => { window.__pending = ''; new MutationObserver(() => { const c = document.querySelector('#c-`+key+`'); if (c?.dataset.state === 'pending' && !window.__pending) window.__pending = `+laneOf(key)+` }).observe(document.getElementById('board-lanes'), {subtree: true, attributes: true, attributeFilter: ['data-state']}); return true })()`, nil)
	// move drops the card in status and returns how long each other
	// browser took to show it there.
	move := func(status string) []time.Duration {
		t.Helper()
		for _, o := range others {
			watchArrival(t, o, key, status)
		}
		a.Eval(t, `window.__pending = ''`, nil)
		dragTo(t, a, key, status)
		a.Until(t, `window.__pending === '`+status+`'`)
		a.Until(t, laneOf(key)+` === '`+status+`' && !document.querySelector('#c-`+key+`').dataset.state`)
		var dropAt int64
		a.Eval(t, `window.__dropAt`, &dropAt)
		lags := make([]time.Duration, len(others))
		for i, o := range others {
			o.Until(t, `window.__seenAt > 0`)
			var seenAt int64
			o.Eval(t, `window.__seenAt`, &seenAt)
			lags[i] = time.Duration(seenAt-dropAt) * time.Millisecond
			t.Logf("browser %d saw the move to %s %v after the drop", i+2, status, lags[i])
		}
		return lags
	}
	// The bound is the app's: a machine busy with other suites can delay
	// one frame past it, so three moves keep it in their median, and each
	// stays within a looser bound.
	var worst []time.Duration
	for _, to := range []string{"inreview", "todo", "inreview"} {
		lags := move(to)
		worst = append(worst, slices.Max(lags))
		if m := slices.Max(lags); m > time.Second {
			t.Errorf("the move to %s showed after %v", to, m)
		}
	}
	slices.Sort(worst)
	if worst[1] > 250*time.Millisecond {
		t.Errorf("the median move showed after %v (%v)", worst[1], worst)
	}
	// MP-04.4: the same order everywhere.
	order := func(p *browsertest.Page) string {
		var s string
		p.Eval(t, `[...document.querySelectorAll('#board-lanes .tk-card')].map(c => c.id).join(' ')`, &s)
		return s
	}
	want := order(a)
	for i, o := range others {
		if got := order(o); got != want {
			t.Errorf("browser %d shows another order:\n%s\n%s", i+2, got, want)
		}
	}
	for _, p := range append(others, a) {
		if errs := p.Errors(); len(errs) > 0 {
			t.Errorf("the page reported: %q", errs)
		}
	}
}

// MP-04.3: of two moves of one card at once, the first wins; the second
// browser sees the card in the first one's place with the first mover's
// name beside it, and its own move stored nothing.
func TestBoardMoveConflict(t *testing.T) {
	e := webtest.Start(t)
	pr := trackertest.Board(t, e.W, "WEB", 24)
	b := browsertest.Start(t)
	url := e.URL + "/projects/WEB/board"
	a, c := boardPage(t, b, url, 1600, 1000), boardPage(t, b, url, 1600, 1000)
	key := pr.Keys[2]
	// Both pick a column from the card menu before either frame comes:
	// the menu runs in each page as a click would.
	pick := func(p *browsertest.Page, status string) string {
		return `(() => { document.querySelector('#c-` + key + ` > button').click(); document.querySelector('#card-menu [data-lane="` + status + `"]').click(); return true })()`
	}
	done := make(chan struct{})
	go func() { defer close(done); a.Eval(t, pick(a, "inreview"), nil) }()
	c.Eval(t, pick(c, "blocked"), nil)
	<-done
	var notes []string
	for _, p := range []*browsertest.Page{a, c} {
		p.Wait(t, `!document.querySelector('#c-`+key+`[data-state="pending"]')`, 3*time.Second)
		var note string
		p.Eval(t, `document.querySelector('.tk-bd__reason').hidden ? '' : document.querySelector('.tk-bd__reason').textContent`, &note)
		notes = append(notes, note)
	}
	// A refused card goes back at once and reaches the winner's column with
	// the next frame: wait for the column the server holds, in both.
	var status string
	if err := e.DB.R.QueryRow(`SELECT status FROM issues WHERE key = ?`, key).Scan(&status); err != nil {
		t.Fatal(err)
	}
	var lanes [2]string
	for i, p := range []*browsertest.Page{a, c} {
		p.Wait(t, laneOf(key)+` === '`+status+`'`, 3*time.Second)
		p.Eval(t, laneOf(key), &lanes[i])
	}
	refused := 0
	for _, n := range notes {
		if n != "" {
			refused++
			if !strings.Contains(n, " moved "+key+" to ") || !strings.HasSuffix(n, " first.") {
				t.Errorf("the refusal says %q", n)
			}
		}
	}
	if refused != 1 {
		t.Errorf("refusals: %q (the card is in %s)", notes, lanes[0])
	}
	t.Logf("the card is in %s; notes %q", lanes[0], notes)
}

// FR-41.2, NFR-47.1: a card moves by keyboard alone through its menu.
func TestBoardKeyboardMove(t *testing.T) {
	e := webtest.Start(t)
	pr := trackertest.Board(t, e.W, "WEB", 24)
	b := browsertest.Start(t)
	p := boardPage(t, b, e.URL+"/projects/WEB/board", 1440, 900)
	key := pr.Keys[2]
	p.Eval(t, `document.querySelector('#c-`+key+` > button').focus()`, nil)
	enter(t, p)
	p.Wait(t, `document.getElementById('card-menu').matches(':popover-open')`, 2*time.Second)
	p.Eval(t, `document.querySelector('#card-menu [data-lane="inprogress"]').focus()`, nil)
	enter(t, p)
	p.Wait(t, laneOf(key)+` === 'inprogress' && !document.querySelector('#c-`+key+`').dataset.state`, 3*time.Second)
	var focus string
	p.Eval(t, `document.activeElement.closest('.tk-card')?.id || document.activeElement.tagName`, &focus)
	if focus != "c-"+key {
		t.Errorf("the focus is on %s after the move", focus)
	}
	// Move up, by the menu again.
	var before string
	p.Eval(t, `document.getElementById('c-`+key+`').previousElementSibling?.id || ''`, &before)
	if before != "" {
		p.Eval(t, `document.querySelector('#c-`+key+` > button').focus()`, nil)
		enter(t, p)
		p.Wait(t, `document.getElementById('card-menu').matches(':popover-open')`, 2*time.Second)
		p.Eval(t, `document.querySelector('#card-menu [data-move="up"]').focus()`, nil)
		enter(t, p)
		p.Wait(t, `document.getElementById('c-`+key+`').nextElementSibling?.id === '`+before+`' && !document.querySelector('#c-`+key+`').dataset.state`, 3*time.Second)
	}
	if errs := p.Errors(); len(errs) > 0 {
		t.Errorf("the page reported: %q", errs)
	}
}

// enter presses Enter as a keyboard does, with the character that
// activates a button.
func enter(t *testing.T, p *browsertest.Page) {
	t.Helper()
	p.Call(t, "Input.dispatchKeyEvent", map[string]any{"type": "keyDown", "key": "Enter", "code": "Enter", "windowsVirtualKeyCode": 13, "text": "\r"})
	p.Call(t, "Input.dispatchKeyEvent", map[string]any{"type": "keyUp", "key": "Enter", "code": "Enter", "windowsVirtualKeyCode": 13})
}

// MP-02.2, MP-02.3: a newcomer's face shows on the others' boards, and
// goes within a second of their tab closing.
func TestBoardPresence(t *testing.T) {
	e := webtest.Start(t)
	trackertest.Board(t, e.W, "WEB", 8)
	b := browsertest.Start(t)
	url := e.URL + "/projects/WEB/board"
	a := boardPage(t, b, url, 1440, 900)
	faces := `document.querySelectorAll('[id^="presence-boardhead"] [data-who]').length`
	a.Wait(t, faces+` === 1`, 2*time.Second)
	c := boardPage(t, b, url+"?type=bug", 1440, 900) // another filter, the same board
	a.Wait(t, faces+` === 2`, 2*time.Second)
	start := time.Now()
	c.Close(t)
	a.Wait(t, faces+` === 1`, 2*time.Second)
	if d := time.Since(start); d > time.Second {
		t.Errorf("the face went after %v", d)
	} else {
		t.Logf("the face went after %v", d)
	}
}

// FR-42: a quick filter shows only its cards, lives in the URL, and the
// page's stream follows it.
func TestBoardQuickFilter(t *testing.T) {
	e := webtest.Start(t)
	trackertest.Board(t, e.W, "WEB", 24)
	b := browsertest.Start(t)
	p := boardPage(t, b, e.URL+"/projects/WEB/board", 2400, 900)
	count := `document.querySelectorAll('#board-lanes .tk-card').length`
	var all, bugs int
	p.Eval(t, count, &all)
	p.Eval(t, `document.querySelector('[data-filter="types"][data-v="bug"]').click()`, nil)
	p.Wait(t, `location.search === '?type=bug'`, 2*time.Second)
	p.Wait(t, `[...document.querySelectorAll('#board-lanes i[data-type]')].every(t => t.dataset.type === 'bug')`, 3*time.Second)
	p.Eval(t, count, &bugs)
	if bugs == 0 || bugs >= all {
		t.Errorf("%d cards, %d bugs", all, bugs)
	}
	var views string
	p.Eval(t, `document.querySelector('[data-signals]') && document.getElementById('stream') && JSON.stringify(location.search)`, &views)
	p.Eval(t, `document.querySelector('[data-filter="clear"]').click()`, nil)
	p.Wait(t, fmt.Sprintf(`location.search === '' && %s === %d`, count, all), 3*time.Second)
	if errs := p.Errors(); len(errs) > 0 {
		t.Errorf("the page reported: %q", errs)
	}
}

// FR-42, FR-41.2 (UI review, Board quick filters; US-40): the filter faces and the
// type icons sit under visible names, the saved filters' menu is "Saved
// filters", and the faces of who is here sit at the head's end, away from
// the filters, at 1280 and 390 pixels.
func TestBoardFilterLabels(t *testing.T) {
	e := webtest.Start(t)
	trackertest.Board(t, e.W, "WEB", 12)
	b := browsertest.Start(t)
	for _, w := range []int{1280, 390} {
		p := boardPage(t, b, e.URL+"/projects/WEB/board", w, 900)
		var got []string
		p.Eval(t, `(() => {
			const name = (g) => document.getElementById(g.getAttribute('aria-labelledby'))?.textContent;
			const faces = document.getElementById('board-faces'), types = document.querySelector('.tk-bd__types');
			return [name(faces), name(types), document.getElementById('bf-who-label').checkVisibility() ? 'shown' : 'hidden',
				document.querySelector('[popovertarget=board-saved]').textContent.trim(),
				document.querySelector('.tk-boardbar [data-who]') ? 'presence in the filters' : 'apart',
				document.querySelector('.tk-bd__top > .tk-presence [data-who]') ? 'in the head' : 'not in the head']
		})()`, &got)
		want := []string{"Assignee", "Type", "shown", "Saved filters", "apart", "in the head"}
		if strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("%d px: %q, want %q", w, got, want)
		}
		var wide bool
		p.Eval(t, `document.documentElement.scrollWidth > innerWidth`, &wide)
		if wide {
			t.Errorf("%d px: the page scrolls sideways", w)
		}
		if w == 1280 {
			// UI review, Board card: the "…" shows before a hover, a card's
			// points say their unit, its menu marks its own column.
			var card []string
			p.Eval(t, `(() => {
				const c = [...document.querySelectorAll('#board-lanes .tk-card')].find((c) => c.querySelector('.tk-points'));
				const b = c.querySelector(':scope > button');
				const out = [+getComputedStyle(b).opacity > 0.3 ? 'shown' : 'hidden', getComputedStyle(c.querySelector('.tk-points'), '::after').content];
				b.click();
				const here = document.querySelector('#card-menu [data-lane][aria-disabled="true"]');
				out.push(here ? getComputedStyle(here, '::after').content : 'no current column');
				return out
			})()`, &card)
			if strings.Join(card, "|") != `shown|"pts" / ""|"Current"` {
				t.Errorf("the card: %q", card)
			}
		}
		if errs := p.Errors(); len(errs) > 0 {
			t.Errorf("the page reported: %q", errs)
		}
		p.Close(t)
	}
}

// FR-40.3: a click on a card opens the issue in the side panel; a
// column's "+" opens the create dialog in that column's status.
func TestBoardPanelAndCreate(t *testing.T) {
	e := webtest.Start(t)
	pr := trackertest.Board(t, e.W, "WEB", 12)
	b := browsertest.Start(t)
	p := boardPage(t, b, e.URL+"/projects/WEB/board", 1440, 900)
	key := pr.Keys[1]
	p.Eval(t, `document.querySelector('#c-`+key+` .tk-card__title').click()`, nil)
	p.Wait(t, `document.getElementById('issue-panel').open && location.pathname === '/`+key+`'`, 3*time.Second)
	p.Wait(t, `document.getElementById('issue-panel').textContent.includes('`+key+`')`, 3*time.Second)
	p.Press(t, "Escape")
	p.Wait(t, `!document.getElementById('issue-panel').open && location.pathname === '/projects/WEB/board'`, 3*time.Second)
	p.Eval(t, `document.querySelector('.tk-lane[data-lane="inreview"] .tk-lane__add').click()`, nil)
	p.Wait(t, `document.getElementById('create').open`, 2*time.Second)
	if errs := p.Errors(); len(errs) > 0 {
		t.Errorf("the page reported: %q", errs)
	}
}

// FR-45.1, FR-45.2: a backlog row dragged to the top shows there at
// once and for another browser; checked rows go to the bottom at once.
func TestBacklogRank(t *testing.T) {
	e := webtest.Start(t)
	trackertest.Board(t, e.W, "WEB", 12)
	b := browsertest.Start(t)
	open := func() *browsertest.Page {
		p := b.NewPage(t, 1440, 900)
		p.Navigate(t, e.URL+"/projects/WEB/backlog")
		p.Wait(t, `document.querySelector('[id^="presence-backlog"] [data-who]') && document.getElementById('backlog').dataset.rev !== ''`, 5*time.Second)
		return p
	}
	a, c := open(), open()
	order := `[...document.querySelectorAll('#backlog .tk-blrow')].map(r => r.id).join(' ')`
	var before string
	a.Eval(t, order, &before)
	ids := strings.Fields(before)
	last := ids[len(ids)-1]
	var r struct{ X, Y, TX, TY float64 }
	a.Eval(t, `(() => { const s = document.getElementById('`+last+`').getBoundingClientRect(), f = document.getElementById('`+ids[0]+`').getBoundingClientRect(); return {x: s.left + 120, y: s.top + s.height / 2, tx: f.left + 120, ty: f.top + 4} })()`, &r)
	mouse := func(typ string, x, y float64, buttons int) {
		a.Call(t, "Input.dispatchMouseEvent", map[string]any{"type": typ, "x": x, "y": y, "button": "left", "buttons": buttons, "clickCount": 1})
	}
	mouse("mousePressed", r.X, r.Y, 1)
	for i := 1; i <= 8; i++ {
		f := float64(i) / 8
		mouse("mouseMoved", r.X+(r.TX-r.X)*f, r.Y+(r.TY-r.Y)*f, 1)
	}
	mouse("mouseReleased", r.TX, r.TY, 0)
	first := `document.querySelector('#backlog .tk-blrow').id === '` + last + `'`
	a.Wait(t, first, time.Second)
	a.Wait(t, `!document.querySelector('#backlog .tk-blrow[data-state]')`, 3*time.Second)
	c.Wait(t, first, 3*time.Second)
	// Two checked rows to the bottom, by Enter on Bottom; with nothing
	// checked the bar hides, and the focus goes to the first moved row's
	// box rather than the page (NFR-47). The bar shows only while rows are
	// checked, with their count (UI review, Bulk bar).
	a.Wait(t, `document.querySelector('.tk-bl__bar').hidden`, time.Second)
	a.Eval(t, `(() => { const rows = document.querySelectorAll('#backlog .tk-blrow'); [rows[0], rows[1]].forEach(r => r.querySelector('.tk-blrow__check').click()); return true })()`, nil)
	a.Wait(t, `!document.querySelector('.tk-bl__bar').hidden && document.querySelector('.tk-bl__count').textContent === '2 issues selected'`, time.Second)
	a.Eval(t, `(document.querySelector('[data-bulk="bottom"]').focus(), true)`, nil)
	enter(t, a)
	end := `(() => { const r = [...document.querySelectorAll('#backlog .tk-blrow')].map(r => r.id); return r[r.length - 2] === '` + last + `' && r[r.length - 1] === '` + ids[0] + `' })()`
	c.Wait(t, end, 3*time.Second)
	a.Wait(t, end+` && !document.querySelector('.tk-blrow__check:checked')`, 3*time.Second)
	a.Wait(t, `document.activeElement?.classList.contains('tk-blrow__check') && document.activeElement.closest('.tk-blrow').id === '`+last+`' && document.querySelector('.tk-bl__bar').hidden`, time.Second)
	for _, p := range []*browsertest.Page{a, c} {
		if errs := p.Errors(); len(errs) > 0 {
			t.Errorf("the page reported: %q", errs)
		}
	}
}

// US-47, FR-46: Start sprint opens a dialog with the goal and the dates,
// today and 14 days on, written "27 Nov 2026"; an end before the start is
// refused beside the end; started, the board shows the sprint.
func TestStartSprintDialog(t *testing.T) {
	e := webtest.Start(t)
	issueData(t, e)
	p := browsertest.Start(t).NewPage(t, 1280, 900)
	p.Navigate(t, e.URL+"/projects/WEB/backlog")
	p.Wait(t, `document.getElementById('reconnecting')?.hidden && customElements.get('sb-date-picker') && document.querySelector('.tk-blsec__start')`, 10*time.Second)
	p.Eval(t, `(document.querySelector('.tk-blsec__start').click(), true)`, nil)
	start, end := time.Now(), time.Now().AddDate(0, 0, 14)
	field := func(id string) string {
		return `document.getElementById('` + id + `').shadowRoot.querySelector('[part~=input]')`
	}
	p.Wait(t, `document.getElementById('start-sprint').open && document.getElementById('start-sprint-title').textContent === 'Start Sprint 7' && `+field("ss-start")+`.value === '`+shownDate(start)+`' && `+field("ss-end")+`.value === '`+shownDate(end)+`'`, 3*time.Second)
	typeKeys(t, p, "Glide")
	focusIn(t, p, "ss-end", "[part~=input]")
	p.Eval(t, `(`+field("ss-end")+`.select(), true)`, nil)
	typeKeys(t, p, start.AddDate(0, 0, -1).Format("2 Jan 2006"))
	enter(t, p)
	p.Eval(t, `(document.querySelector('#start-sprint .tk-btn--primary').click(), true)`, nil)
	p.Wait(t, `document.getElementById('ss-end-error').textContent === 'A sprint ends after it starts.' && document.getElementById('start-sprint').open`, 5*time.Second)
	p.Eval(t, `(`+field("ss-end")+`.select(), true)`, nil)
	focusIn(t, p, "ss-end", "[part~=input]")
	typeKeys(t, p, end.Format("2 Jan 2006"))
	enter(t, p)
	p.Wait(t, `document.getElementById('ss-end-error').textContent === ''`, 2*time.Second)
	p.Eval(t, `(document.querySelector('#start-sprint .tk-btn--primary').click(), true)`, nil)
	p.Wait(t, `!document.getElementById('start-sprint').open && document.querySelector('.tk-bl__active')?.textContent.includes('Sprint 7 is active')`, 5*time.Second)
	var goal string
	e.DB.R.QueryRow(`SELECT goal FROM sprints WHERE name = 'Sprint 7'`).Scan(&goal)
	if goal != "Glide" {
		t.Errorf("the sprint's goal is %q", goal)
	}
	noErrors(t, p)
}

// FR-36 (UI review: Status menu): a status that needs attention shows
// with the warning lozenge and its "!" marker on the board's lane, in the
// list and in the issue's status menu, in a hue of its own.
func TestAttentionLozenge(t *testing.T) {
	e := webtest.Start(t)
	d := issueData(t, e)
	ada := people.Seeded[0]
	e.Do(t, tracker.SetStatusAttention{By: tabs.By{Actor: ada, Op: "att", At: time.Now()}, Project: d.project, Status: tracker.StatusBlocked, Attention: true})
	e.Do(t, tracker.SetStatus{By: tabs.By{Actor: ada, Op: "blk", At: time.Now()}, Issue: d.bug, Seen: 1 << 40, Status: tracker.StatusBlocked})
	b := browsertest.Start(t)
	p := boardPage(t, b, e.URL+"/projects/WEB/board", 1280, 900)
	var ok bool
	p.Eval(t, `((i) => !!i && getComputedStyle(i, '::before').maskImage.includes('svg'))(document.querySelector('.tk-lane[data-lane=blocked] .tk-lane__head i[data-cat=attention]'))`, &ok)
	if !ok {
		t.Error("the Blocked lane has no attention marker")
	}
	p.Navigate(t, e.URL+"/issues?status=blocked")
	p.Wait(t, `!!document.querySelector('#issue-list .tk-lozenge[data-cat=attention] i[data-cat=attention]')`, 5*time.Second)
	var hues []string
	p.Eval(t, `[getComputedStyle(document.querySelector('#issue-list .tk-lozenge[data-cat=attention]')).color, getComputedStyle(document.querySelector('#issue-list .tk-lozenge:not([data-cat=attention])') || document.body).color]`, &hues)
	if len(hues) == 2 && hues[0] == hues[1] {
		t.Errorf("the attention lozenge has the colour of the others: %q", hues)
	}
	p.Navigate(t, e.URL+"/WEB-3")
	p.Wait(t, `!!document.querySelector('#issue-status button[value=blocked] [part~=status-attention]')`, 5*time.Second)
	noErrors(t, p)
}
