package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/browsertest"
	"github.com/zweiundeins/tickit/internal/demo/seed"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/search"
	"github.com/zweiundeins/tickit/internal/tabs"
	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/web/webtest"
)

// seeded loads the demo's projects and issues through the tracker's
// commands, and its pages into the search index as the wiki's hook would.
func seeded(t *testing.T) *webtest.Env {
	t.Helper()
	e := webtest.Start(t)
	c, err := seed.Load()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	n := 0
	by := func(id string, at time.Time) tabs.By {
		n++
		for _, p := range people.Seeded {
			if p.ID == id {
				return tabs.By{Actor: p, Op: fmt.Sprint("seed", n), At: at}
			}
		}
		return tabs.By{Actor: people.Seeded[0], Op: fmt.Sprint("seed", n), At: at}
	}
	do := func(cmd writer.ResultCommand) string {
		b, err := e.W.DoValue(context.Background(), func(tx *writer.Tx) ([]byte, error) { return cmd.ApplyResult(tx) })
		if err != nil {
			t.Fatalf("%T: %v", cmd, err)
		}
		var m map[string]string
		json.Unmarshal(b, &m)
		return m["id"]
	}
	e.Do(t, people.SeedPeople{At: now})
	projects := map[string]string{}
	for _, p := range c.Projects {
		projects[p.Key] = do(tracker.CreateProject{By: by(p.Lead, now.AddDate(0, 0, -40)), Key: p.Key, Name: p.Name, Description: p.Description, Lead: p.Lead, Open: true})
	}
	status := map[string]string{}
	for _, st := range tracker.DefaultWorkflow().Statuses {
		status[st.Name] = st.ID
	}
	ids := map[string]string{}
	for _, i := range c.Issues {
		var due string
		if i.Due != nil {
			due = seed.DueDate(now, *i.Due).Format(time.DateOnly)
		}
		id := do(tracker.CreateIssue{By: by(i.Reporter, i.Created.Time(now)), Project: projects[i.Project], Type: tracker.IssueType(strings.ToLower(i.Type)),
			Summary: i.Summary, Description: tracker.PlainDoc(string(i.Description)), Status: status[i.Status], Priority: tracker.Priority(strings.ToLower(i.Priority)),
			Assignee: i.Assignee, Labels: i.Labels, Due: due, Points: i.Points, Parent: ids[i.Parent]})
		ids[i.Key] = id
		for _, cm := range i.Comments {
			do(tracker.AddComment{By: by(cm.By, cm.At.Time(now)), Issue: id, Body: tracker.PlainDoc(string(cm.Body))})
		}
	}
	e.Do(t, writer.Func(func(tx *writer.Tx) error {
		for _, s := range c.Spaces {
			if err := access.AddScope(tx, access.Space, "space-"+strings.ToLower(s.Key), s.Key, true, "s-priya", now); err != nil {
				return err
			}
		}
		for i, p := range c.Pages {
			id := fmt.Sprintf("page-%03d", i)
			err := search.Put(tx, search.Page, search.Doc{ID: id, Scope: "space-" + strings.ToLower(p.Space), Title: p.Title, Body: p.Body,
				Labels: p.Labels, People: []string{p.Author}, Place: p.Space, Href: "/spaces/" + p.Space + "/pages/" + id, Updated: p.Created.Time(now)})
			if err != nil {
				return err
			}
		}
		return nil
	}))
	return e
}

var rowKeys = `[...document.querySelectorAll('#issue-list tbody td.tk-key')].map(td => td.textContent)`

// typeInto types text into the field with id, one key at a time.
func typeInto(t *testing.T, p *browsertest.Page, id, text string) {
	t.Helper()
	p.Eval(t, `(() => { const i = document.getElementById(`+jsQuote(id)+`); i.focus(); i.select(); return true })()`, nil)
	for _, r := range text {
		p.Call(t, "Input.insertText", map[string]any{"text": string(r)})
		time.Sleep(60 * time.Millisecond)
	}
}

// FR-55.3, FR-52.2: typing in the list's text box updates the list while
// typing, without a page load; FR-55.1: back and forward restore earlier
// filters, sort and the list with them.
func TestListTypingAndHistory(t *testing.T) {
	e := seeded(t)
	b := browsertest.Start(t)
	p := b.NewPage(t, 1440, 900)
	p.Navigate(t, e.URL+"/issues")
	p.Wait(t, `document.querySelectorAll('#issue-list tbody tr').length === 25`, 5*time.Second)
	waitStreams(t, e, 1)
	p.Eval(t, `(window.__same = 'document', true)`, nil)

	typeInto(t, p, "list-q", "checkout")
	p.Wait(t, `location.search === '?q=checkout' && `+rowKeys+`.length > 0 && `+rowKeys+`.length < 25`, 5*time.Second)
	var keys []string
	p.Eval(t, rowKeys, &keys)
	var summaries []string
	p.Eval(t, `[...document.querySelectorAll('#issue-list tbody td.tk-grow')].map(td => td.textContent.toLowerCase())`, &summaries)
	t.Logf("checkout: %v", keys)

	// A status filter, then a sort: each a new entry in the history.
	p.Eval(t, `(() => { document.querySelector('[data-only=more]').click(); document.querySelector('[data-sec=category] input[value=done]').click(); return true })()`, nil)
	p.Wait(t, `location.search === '?q=checkout&category=done' && document.querySelector('[data-only=more] .tk-count').textContent === '1'`, 5*time.Second)
	var done []string
	p.Wait(t, rowKeys+`.length < `+fmt.Sprint(len(keys)), 5*time.Second)
	p.Eval(t, rowKeys, &done)
	p.Eval(t, `(document.getElementById('list-f-sheet').hidePopover(), document.querySelector('th [data-sort=key]').click(), true)`, nil)
	p.Wait(t, `location.search === '?q=checkout&category=done&sort=key&dir=asc' && document.querySelector('th[aria-sort=ascending] [data-sort=key]') !== null`, 5*time.Second)

	p.Eval(t, `(history.back(), true)`, nil)
	p.Wait(t, `location.search === '?q=checkout&category=done' && document.querySelector('[name=sort]').value === '' && document.querySelector('th[aria-sort] [data-sort=created]') !== null`, 5*time.Second)
	p.Eval(t, `(history.back(), true)`, nil)
	p.Wait(t, `location.search === '?q=checkout' && !document.querySelector('[data-sec=category] input[value=done]').checked && document.querySelector('[data-only=more] .tk-count').hidden`, 5*time.Second)
	p.Wait(t, rowKeys+`.join() === `+jsQuote(strings.Join(keys, ",")), 5*time.Second)
	p.Eval(t, `(history.forward(), true)`, nil)
	p.Wait(t, `location.search === '?q=checkout&category=done' && document.querySelector('[data-sec=category] input[value=done]').checked`, 5*time.Second)
	p.Wait(t, rowKeys+`.join() === `+jsQuote(strings.Join(done, ",")), 5*time.Second)

	var same string
	p.Eval(t, `window.__same`, &same)
	if same != "document" {
		t.Errorf("the page loaded again")
	}
	if n := e.Hub.Stats().Streams; n != 1 {
		t.Errorf("%d streams: the list reopened its stream", n)
	}
	// FR-55.2: back to /issues, the list is the one the tab showed last.
	p.Navigate(t, e.URL+"/issues")
	p.Wait(t, `location.search === '?category=done&q=checkout' && document.querySelector('[data-sec=category] input[value=done]').checked`, 5*time.Second)
	if errs := p.Errors(); len(errs) > 0 {
		t.Errorf("the page reported: %q", errs)
	}
}

// FR-51 (UI review, Filter bar; US-49): the bar shows Project, Status,
// Assignee and Type and "More filters" for the rest; the filters in use
// show as chips under it, the text of a list reopened from the tab's last
// visit too; a chip's button removes its filter and hands the focus to
// the next chip. On a phone one "Filters" button opens every filter.
func TestListFilterChips(t *testing.T) {
	e := seeded(t)
	b := browsertest.Start(t)
	p := b.NewPage(t, 1280, 900)
	p.Navigate(t, e.URL+"/issues?q=checkout&category=todo&category=inprogress")
	waitStreams(t, e, 1)
	p.Wait(t, rowKeys+`.length > 0`, 5*time.Second)
	var buttons []string
	p.Eval(t, `[...document.querySelectorAll('#list-filter > button')].filter((b) => b.checkVisibility()).map((b) => b.textContent.trim())`, &buttons)
	if got := strings.Join(buttons, "|"); got != "Project|Status|Assignee|Type|More filters2" {
		t.Errorf("the bar: %q", got)
	}
	chips := `[...document.querySelectorAll('#list-chips .list-chip')].map((c) => c.textContent.trim()).join('|')`
	p.Wait(t, chips+` === 'Text: “checkout”|Category: To Do|Category: In Progress'`, 5*time.Second)
	p.Wait(t, `document.querySelector('[popovertarget=list-saved]').textContent.trim() === 'Saved filters'`, time.Second)

	// "More filters" shows only the filters after the first four.
	p.Eval(t, `(document.querySelector('[data-only=more]').click(), true)`, nil)
	var shown []string
	p.Eval(t, `[...document.querySelectorAll('#list-f-sheet [data-sec]')].filter((s) => s.checkVisibility()).map((s) => s.dataset.sec)`, &shown)
	if got := strings.Join(shown, " "); got != "category priority reporter label component sprint due created resolved" {
		t.Errorf("More filters shows %q", got)
	}
	p.Eval(t, `(document.getElementById('list-f-sheet').hidePopover(), true)`, nil)

	p.Eval(t, `(document.querySelectorAll('#list-chips .list-chip__x')[1].focus(), document.querySelectorAll('#list-chips .list-chip__x')[1].click(), true)`, nil)
	p.Wait(t, `location.search === '?q=checkout&category=inprogress' && `+chips+` === 'Text: “checkout”|Category: In Progress'`, 5*time.Second)
	p.Wait(t, `document.activeElement === document.querySelectorAll('#list-chips .list-chip__x')[1] && document.activeElement.getAttribute('aria-label') === 'Remove the filter Category: In Progress'`, time.Second)
	p.Eval(t, `(document.querySelector('.list-chips__clear').click(), true)`, nil)
	p.Wait(t, `location.search === '' && document.getElementById('list-chips').hidden && document.activeElement?.id === 'list-q'`, 5*time.Second)
	// US-52: a first click on Priority puts Critical first.
	p.Eval(t, `(document.querySelector('th [data-sort=priority]').click(), true)`, nil)
	p.Wait(t, `location.search === '?sort=priority&dir=desc' && document.querySelector('th[aria-sort=descending] [data-sort=priority]')`, 5*time.Second)
	// UI review, Tables: a summary keeps its line, its labels go under it.
	p.Wait(t, `[...document.querySelectorAll('.list-summary')].every((s) => s.querySelector('.truncate').getBoundingClientRect().bottom <= s.querySelector('.tk-label').getBoundingClientRect().top + 1)`, 2*time.Second)

	phone := b.NewPage(t, 390, 844)
	phone.Navigate(t, e.URL+"/issues?status=todo")
	phone.Wait(t, `document.getElementById('reconnecting')?.hidden`, 5*time.Second)
	phone.Eval(t, `[...document.querySelectorAll('#list-filter > button')].filter((b) => b.checkVisibility()).map((b) => b.textContent.trim())`, &buttons)
	if got := strings.Join(buttons, "|"); got != "Filters1" {
		t.Errorf("the phone's bar: %q", got)
	}
	phone.Eval(t, `(document.querySelector('[data-only=all]').click(), true)`, nil)
	phone.Wait(t, `document.getElementById('list-f-sheet').matches(':popover-open') && [...document.querySelectorAll('#list-f-sheet [data-sec]')].every((s) => s.checkVisibility()) && Math.abs(document.getElementById('list-f-sheet').getBoundingClientRect().bottom - innerHeight) < 2`, 2*time.Second)
	var wide bool
	phone.Eval(t, `document.documentElement.scrollWidth > innerWidth`, &wide)
	if wide {
		t.Errorf("the phone's list scrolls sideways")
	}
	for _, pg := range []*browsertest.Page{p, phone} {
		if errs := pg.Errors(); len(errs) > 0 {
			t.Errorf("the page reported: %q", errs)
		}
	}
}

// FR-57.1: the header's search box shows the first issues and pages while
// typing; Enter opens the results page.
func TestSearchBox(t *testing.T) {
	e := seeded(t)
	b := browsertest.Start(t)
	p := b.NewPage(t, 1440, 900)
	p.Navigate(t, e.URL+"/")
	waitStreams(t, e, 1)
	typeInto(t, p, "tk-search", "web-1")
	p.Wait(t, `document.querySelector('#search-suggest .search-hit__key')?.textContent === 'WEB-1'`, 5*time.Second)
	typeInto(t, p, "tk-search", "release")
	p.Wait(t, `document.querySelectorAll('#search-suggest .search-suggest__group').length === 2`, 5*time.Second)
	for _, typ := range []string{"keyDown", "keyUp"} {
		p.Call(t, "Input.dispatchKeyEvent", map[string]any{"type": typ, "key": "Enter", "code": "Enter", "windowsVirtualKeyCode": 13, "text": "\r"})
	}
	p.Wait(t, `location.pathname === '/search' && document.querySelectorAll('.search-hit').length > 0`, 5*time.Second)
	if errs := p.Errors(); len(errs) > 0 {
		t.Errorf("the page reported: %q", errs)
	}
}

func waitStreams(t *testing.T, e *webtest.Env, n int) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); e.Hub.Stats().Streams != n; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("streams: %+v", e.Hub.Stats())
		}
	}
}

// Screenshots of /issues and /search in both themes at 1440 and 375
// pixels, for a look against /design (SHOTS names the directory).
func TestListShots(t *testing.T) {
	dir := os.Getenv("SHOTS")
	if dir == "" {
		t.Skip("SHOTS names the directory for the screenshots")
	}
	e := seeded(t)
	for i, f := range []struct {
		name  string
		query string
	}{{"Open checkout bugs", "type=bug&label=checkout&category=todo&category=inprogress"}, {"Critical, unassigned", "priority=critical&assignee=unassigned"}, {"Sale readiness", "q=sale&sort=priority&dir=desc"}} {
		v, _ := url.ParseQuery(f.query)
		e.Do(t, tracker.SaveFilter{By: tabs.By{Actor: people.Seeded[i], Op: fmt.Sprint("f", i), At: time.Now()}, Name: f.name, Filter: tracker.ParseFilter(v), Sort: tracker.ParseSort(v)})
	}
	b := browsertest.Start(t)
	for _, theme := range []string{"dark", "light"} {
		for _, w := range []int{1440, 375} {
			p := b.NewPage(t, w, 1000)
			p.Call(t, "Emulation.setEmulatedMedia", map[string]any{"features": []map[string]string{{"name": "prefers-color-scheme", "value": theme}}})
			for name, path := range map[string]string{"issues": "/issues?sort=priority&dir=desc", "search": "/search?q=checkout", "filters": "/filters", "suggest": "/"} {
				p.Navigate(t, e.URL+path)
				p.Wait(t, `document.readyState === 'complete'`, 5*time.Second)
				if name == "suggest" {
					typeInto(t, p, "tk-search", "check")
					p.Wait(t, `document.querySelectorAll('#search-suggest .search-suggest__item').length > 0`, 5*time.Second)
				}
				if name == "issues" && w == 1440 {
					p.Eval(t, `(document.querySelector('[data-only=status]').click(), true)`, nil)
				}
				time.Sleep(200 * time.Millisecond)
				p.Screenshot(t, filepath.Join(dir, fmt.Sprintf("list-%s-%s-%d.png", name, theme, w)), name != "suggest")
			}
			if errs := p.Errors(); len(errs) > 0 {
				t.Errorf("%s %d: %q", theme, w, errs)
			}
			p.Close(t)
		}
	}
}

// FR-50.3: a click on a row opens the issue in the side panel; closing it
// brings the list's address back, the list as it was.
func TestListPanel(t *testing.T) {
	e := seeded(t)
	b := browsertest.Start(t)
	p := b.NewPage(t, 1440, 900)
	p.Navigate(t, e.URL+"/issues?q=checkout")
	waitStreams(t, e, 1)
	p.Wait(t, rowKeys+`.length > 3`, 5*time.Second)
	var key string
	p.Eval(t, `(() => { const row = document.querySelectorAll('#issue-list tbody tr')[2]; row.querySelector('td:nth-child(5)').click(); return row.querySelector('td.tk-key').textContent })()`, &key)
	p.Wait(t, `document.getElementById('issue-panel').open && location.pathname === '/`+key+`'`, 5*time.Second)
	p.Wait(t, `document.getElementById('issue-panel-title')?.textContent === '`+key+`'`, 5*time.Second)
	p.Press(t, "Escape")
	p.Wait(t, `!document.getElementById('issue-panel').open && location.search === '?q=checkout' && `+rowKeys+`.length > 3`, 5*time.Second)
	if errs := p.Errors(); len(errs) > 0 {
		t.Errorf("the page reported: %q", errs)
	}
}

// FR-13.2 (UI review, Side panel): the panel is titled with the issue's
// key, shows it nowhere else, and puts the details right under the
// status, before the description; a phone's issue page does the same,
// with the details folded under a toggle.
func TestIssueDetailsFirst(t *testing.T) {
	e := seeded(t)
	b := browsertest.Start(t)
	p := b.NewPage(t, 1280, 900)
	p.Navigate(t, e.URL+"/issues?q=checkout")
	waitStreams(t, e, 1)
	p.Wait(t, rowKeys+`.length > 3`, 5*time.Second)
	var key string
	p.Eval(t, `(() => { const row = document.querySelectorAll('#issue-list tbody tr')[1]; row.querySelector('td:nth-child(5)').click(); return row.querySelector('td.tk-key').textContent })()`, &key)
	p.Wait(t, `document.getElementById('issue-panel-title')?.textContent === '`+key+`' && document.querySelector('#issue-panel #issue-side .tk-props') && document.querySelector('#issue-panel #issue-desc')`, 5*time.Second)
	// The key shows once: the panel's head; the crumbs end at the parent.
	shownKeys := `[...document.querySelectorAll('#issue-panel *')].filter((n) => n.children.length === 0 && n.textContent.trim() === '` + key + `' && n.checkVisibility()).length`
	var n int
	p.Eval(t, shownKeys, &n)
	if n != 1 {
		t.Errorf("the panel shows %s %d times", key, n)
	}
	above := `document.querySelector('#ROOT #issue-side').getBoundingClientRect().top < document.querySelector('#ROOT #issue-desc').getBoundingClientRect().top && document.querySelector('#ROOT #issue-side').getBoundingClientRect().top < document.querySelector('#ROOT .tk-issue__head').getBoundingClientRect().bottom + 120`
	p.Wait(t, strings.ReplaceAll(above, "#ROOT", "#issue-panel"), time.Second)

	// A phone folds the details under a toggle above the description,
	// which starts within the first screen; the toggle opens them, and
	// they stay open while another client's change redraws them.
	phone := b.NewPage(t, 390, 844)
	phone.Navigate(t, e.URL+"/"+key)
	phone.Wait(t, `document.getElementById('reconnecting')?.hidden`, 5*time.Second)
	phone.Wait(t, strings.ReplaceAll(above, "#ROOT", "#issue"), time.Second)
	fold := `document.querySelector('#issue .tk-issue__fold')`
	props := `document.querySelector('#issue #issue-props')`
	phone.Wait(t, fold+`?.checkVisibility() && `+fold+`.getAttribute('aria-expanded') === 'false' && `+fold+`.getAttribute('aria-controls') === 'issue-props' && !`+props+`.checkVisibility()`, 2*time.Second)
	var got struct {
		Toggle, Desc, Screen, Height float64
		Text                         string
	}
	phone.Eval(t, `(() => { const f = `+fold+`.getBoundingClientRect(); return {toggle: f.bottom, desc: document.querySelector('#issue #issue-desc').getBoundingClientRect().top, screen: innerHeight, height: f.height, text: `+fold+`.textContent.replace(/\s+/g, ' ')} })()`, &got)
	if got.Toggle > got.Desc || got.Desc >= got.Screen || got.Height < 44 {
		t.Errorf("toggle ends at %v, %v tall; the description starts at %v of %v", got.Toggle, got.Height, got.Desc, got.Screen)
	}
	if !strings.HasPrefix(strings.TrimSpace(got.Text), "Details") {
		t.Errorf("the toggle reads %q", got.Text)
	}
	phone.Wait(t, fold+`.querySelector('.tk-typed--prio')?.checkVisibility() && (`+fold+`.querySelector('.tk-av')?.checkVisibility() || `+fold+`.textContent.includes('Unassigned'))`, time.Second)
	phone.Eval(t, `(`+fold+`.click(), true)`, nil)
	phone.Wait(t, fold+`.getAttribute('aria-expanded') === 'true' && `+props+`.checkVisibility()`, time.Second)
	p.Eval(t, `(document.querySelector('#issue-panel h1.tk-issue__title').click(), true)`, nil)
	p.Wait(t, `document.activeElement?.id === 'issue-edit-summary'`, 2*time.Second)
	p.Eval(t, `(() => { const i = document.getElementById('issue-edit-summary'); i.value = 'Folded details stay open'; i.dispatchEvent(new Event('input', {bubbles: true})); i.dispatchEvent(new KeyboardEvent('keydown', {key: 'Enter', bubbles: true})); return true })()`, nil)
	phone.Wait(t, `document.getElementById('issue-summary-text')?.textContent === 'Folded details stay open'`, 3*time.Second)
	phone.Wait(t, fold+`.getAttribute('aria-expanded') === 'true' && `+props+`.checkVisibility()`, time.Second)
	for _, pg := range []*browsertest.Page{p, phone} {
		if errs := pg.Errors(); len(errs) > 0 {
			t.Errorf("the page reported: %q", errs)
		}
	}
}
