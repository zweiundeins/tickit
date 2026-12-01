package e2e

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/browsertest"
	"github.com/zweiundeins/tickit/internal/web/webtest"
)

// Starbase's form components on real pages: sb-select, sb-date-picker and
// sb-copy-button, driven by real key events.

// shownDate is a date as a date picker's field shows it: en-GB's medium
// format, where Intl writes September "Sept".
func shownDate(d time.Time) string {
	return strings.Replace(d.Format("2 Jan 2006"), " Sep ", " Sept ", 1)
}

// key presses a key that types no text: "ArrowRight", "Escape".
func key(t *testing.T, p *browsertest.Page, name string) {
	t.Helper()
	codes := map[string]int{"ArrowLeft": 37, "ArrowUp": 38, "ArrowRight": 39, "ArrowDown": 40, "Escape": 27, "Tab": 9, "Home": 36, "End": 35}
	for _, typ := range []string{"rawKeyDown", "keyUp"} {
		p.Call(t, "Input.dispatchKeyEvent", map[string]any{"type": typ, "key": name, "code": name, "windowsVirtualKeyCode": codes[name]})
	}
}

// typeKeys types text into the focused element, one key at a time.
func typeKeys(t *testing.T, p *browsertest.Page, text string) {
	t.Helper()
	for _, r := range text {
		p.Call(t, "Input.insertText", map[string]any{"text": string(r)})
		time.Sleep(40 * time.Millisecond)
	}
}

// focusIn focuses the element sel names inside the shadow root of the
// element with id.
func focusIn(t *testing.T, p *browsertest.Page, id, sel string) {
	t.Helper()
	p.Eval(t, `(() => { document.getElementById(`+jsQuote(id)+`).shadowRoot.querySelector(`+jsQuote(sel)+`).focus(); return true })()`, nil)
}

func noErrors(t *testing.T, pages ...*browsertest.Page) {
	t.Helper()
	for _, p := range pages {
		if errs := p.Errors(); len(errs) > 0 {
			t.Errorf("the page reported %q", errs)
		}
	}
}

// FR-17.1, MP-03.3, MP-09.1: the assignee is picked by typing a name into
// sb-select; a frame that someone else's change brings leaves the open
// list and the typed search alone; the other page shows the new assignee.
func TestPickAssigneeByTyping(t *testing.T) {
	e := webtest.Start(t)
	d := issueData(t, e)
	a := openIssue(t, e, 1280, 900)
	b := openIssue(t, e, 1280, 900)
	faces := `document.querySelectorAll('#presence-issue-` + d.story + ` li[data-who]').length === 2`
	a.Wait(t, faces, 3*time.Second)
	a.Wait(t, `customElements.get('sb-select') && document.getElementById('issue-assignee').value === 's-priya'`, 3*time.Second)

	// Tab into the picker, as the keyboard would: typing searches the typed
	// name alone, not "Priya Raman" with it.
	focusIn(t, a, "issue-assignee", "input")
	typeKeys(t, a, "tom")
	open := `document.getElementById('issue-assignee').shadowRoot`
	a.Wait(t, open+`.querySelector('[popover]').matches(':popover-open') && `+open+`.querySelector('input').value === 'tom'`, 2*time.Second)

	choose(t, b, "issue-priority", "Low")
	a.Wait(t, priorityIs+`'Low'`, 2*time.Second)
	a.Wait(t, open+`.querySelector('[popover]').matches(':popover-open') && `+open+`.querySelector('input').value === 'tom' && document.activeElement?.id === 'issue-assignee'`, time.Second)

	enter(t, a)
	b.Wait(t, `document.getElementById('issue-assignee').value === 's-tomasz' && document.querySelector('#issue-side .tk-issue__assignee').dataset.assignee === 's-tomasz'`, 3*time.Second)
	a.Wait(t, `document.getElementById('issue-assignee').getAttribute('value') === 's-tomasz' && !document.getElementById('issue-assignee').matches(':state(pending)')`, 3*time.Second)
	a.Wait(t, open+`.querySelector('input').value === 'Tomasz Nowak'`, time.Second)

	// After an Enter pick, typing searches the typed text alone too; Escape
	// on an open list closes it and leaves the value.
	typeKeys(t, a, "pri")
	a.Wait(t, open+`.querySelector('[popover]').matches(':popover-open') && `+open+`.querySelector('input').value === 'pri'`, 2*time.Second)
	key(t, a, "Escape")
	a.Wait(t, `!`+open+`.querySelector('[popover]').matches(':popover-open') && document.getElementById('issue-assignee').value === 's-tomasz'`, time.Second)
	noErrors(t, a, b)
}

// FR-17.1: an assigned issue's picker, opened by a click or by Down,
// keeps showing its assignee, selected, so typing replaces it and
// searches the typed text alone; Escape leaves the value.
func TestPickerShowsValueOnOpen(t *testing.T) {
	e := webtest.Start(t)
	issueData(t, e)
	a := openIssue(t, e, 1280, 900)
	a.Wait(t, `customElements.get('sb-select') && document.getElementById('issue-assignee').value === 's-priya'`, 3*time.Second)
	root := `document.getElementById('issue-assignee').shadowRoot`
	shown := root + `.querySelector('[popover]').matches(':popover-open') && ((i) => i.value === 'Priya Raman' && i.selectionStart === 0 && i.selectionEnd === i.value.length && ` + root + `.activeElement === i)(` + root + `.querySelector('input'))`

	a.Eval(t, `(`+root+`.querySelector('.control').click(), true)`, nil)
	a.Wait(t, shown, 2*time.Second)
	typeKeys(t, a, "tom")
	a.Wait(t, root+`.querySelector('input').value === 'tom' && `+root+`.querySelector('[role=option]:not([hidden])')?.textContent.includes('Tomasz')`, 2*time.Second)
	key(t, a, "Escape")
	a.Wait(t, `!`+root+`.querySelector('[popover]').matches(':popover-open') && `+root+`.querySelector('input').value === 'Priya Raman'`, time.Second)

	key(t, a, "ArrowDown")
	a.Wait(t, shown, 2*time.Second)
	key(t, a, "Escape")
	a.Wait(t, `document.getElementById('issue-assignee').value === 's-priya'`, time.Second)
	noErrors(t, a)
}

// FR-25, NFR-47: the due date is set with sb-date-picker by keyboard: Enter
// on its button opens the calendar on the date, Right moves a day, Enter
// picks it; the other page shows the new date.
func TestDueDateByKeyboard(t *testing.T) {
	e := webtest.Start(t)
	issueData(t, e)
	a := openIssue(t, e, 1280, 900)
	b := openIssue(t, e, 1280, 900)
	due := time.Now().AddDate(0, 0, 4).Format(time.DateOnly)
	want := time.Now().AddDate(0, 0, 5).Format(time.DateOnly)
	a.Wait(t, `customElements.get('sb-date-picker') && document.getElementById('issue-due').value === '`+due+`'`, 3*time.Second)

	focusIn(t, a, "issue-due", "[part~=button]")
	enter(t, a)
	cal := `document.getElementById('issue-due').shadowRoot`
	a.Wait(t, cal+`.getElementById('cal').matches(':popover-open') && `+cal+`.activeElement?.localName === 'td'`, 2*time.Second)
	key(t, a, "ArrowRight")
	enter(t, a)
	b.Wait(t, `document.getElementById('issue-due').getAttribute('value') === '`+want+`'`, 3*time.Second)
	a.Wait(t, `!`+cal+`.getElementById('cal').matches(':popover-open') && !document.getElementById('issue-due').matches(':state(pending)')`, 3*time.Second)
	noErrors(t, a, b)
}

// FR-25: the due date's field shows the date as every date in tickit
// reads, "27 Nov 2026", and takes one typed so (or as 27.11.2026); the
// other page shows the new date the same way.
func TestDueDateFormat(t *testing.T) {
	e := webtest.Start(t)
	issueData(t, e)
	a := openIssue(t, e, 1280, 900)
	b := openIssue(t, e, 1280, 900)
	due := time.Now().AddDate(0, 0, 4)
	field := `document.getElementById('issue-due').shadowRoot.querySelector('[part~=input]')`
	a.Wait(t, `customElements.get('sb-date-picker') && `+field+`.value === '`+shownDate(due)+`'`, 3*time.Second)
	a.Wait(t, field+`.placeholder === 'e.g. 27 Nov 2026'`, time.Second)

	next := due.AddDate(0, 1, 0)
	focusIn(t, a, "issue-due", "[part~=input]")
	a.Eval(t, `(`+field+`.select(), true)`, nil)
	typeKeys(t, a, next.Format("2 Jan 2006"))
	enter(t, a)
	b.Wait(t, `document.getElementById('issue-due').getAttribute('value') === '`+next.Format(time.DateOnly)+`'`, 3*time.Second)
	b.Wait(t, `document.getElementById('issue-due').shadowRoot.querySelector('[part~=input]').value === '`+shownDate(next)+`'`, 3*time.Second)
	a.Wait(t, field+`.value === '`+shownDate(next)+`' && !document.getElementById('issue-due').matches(':state(pending)')`, 3*time.Second)

	later := due.AddDate(0, 0, 1)
	a.Eval(t, `(`+field+`.select(), true)`, nil)
	typeKeys(t, a, later.Format("2.1.2006"))
	enter(t, a)
	b.Wait(t, `document.getElementById('issue-due').getAttribute('value') === '`+later.Format(time.DateOnly)+`'`, 3*time.Second)
	a.Wait(t, field+`.value === '`+shownDate(later)+`'`, 3*time.Second)
	noErrors(t, a, b)
}

// FR-12: "Copy link" on the issue page and on a page in view copies the
// address with sb-copy-button, by keyboard, and says so beside itself.
func TestCopyLink(t *testing.T) {
	e, _ := seededDemo(t)
	b := browsertest.Start(t)
	p := b.NewPage(t, 1280, 900)
	var home string
	e.DB.R.QueryRow(`SELECT id FROM pages WHERE title = 'Deploy to production'`).Scan(&home)
	for _, c := range []struct{ path, label, want string }{
		{"/WEB-2", "Copy link to WEB-2", "/WEB-2"},
		{"/spaces/ENG/pages/" + home + "/x", "Copy link to this page", "/spaces/ENG/pages/" + home + "/deploy-to-production"},
	} {
		p.Navigate(t, e.URL+c.path)
		sel, _ := json.Marshal(`sb-copy-button[label="` + c.label + `"]`)
		btn := `document.querySelector(` + string(sel) + `)`
		p.Wait(t, `customElements.get('sb-copy-button') && `+btn+`?.shadowRoot?.querySelector('button')`, 5*time.Second)
		p.Eval(t, `(() => { window.copied = ''; document.addEventListener('sb-copy', (e) => window.copied = e.detail.value); `+btn+`.shadowRoot.querySelector('button').focus(); return true })()`, nil)
		enter(t, p)
		p.Wait(t, `window.copied === location.origin + `+jsQuote(c.want)+` && `+btn+`.value === window.copied`, 3*time.Second)
		p.Wait(t, btn+`.shadowRoot.querySelector('[role=status]').textContent === 'Link copied'`, time.Second)
	}
	noErrors(t, p)
}

// FR-51, FR-55: the list's people filter is a picker to type a name in,
// and a date range is two sb-date-pickers; both put their values in the
// address, and Back sets them again.
func TestListPickers(t *testing.T) {
	e := webtest.Start(t)
	issueData(t, e)
	b := browsertest.Start(t)
	p := b.NewPage(t, 1280, 900)
	p.Navigate(t, e.URL+"/issues")
	p.Wait(t, `customElements.get('sb-select') && document.querySelectorAll('#issue-list tbody tr').length === 5`, 5*time.Second)

	p.Eval(t, `(document.querySelector('[data-only=assignee]').click(), true)`, nil)
	focusIn(t, p, "list-f-assignee-pick", "input")
	typeKeys(t, p, "pri")
	enter(t, p)
	p.Wait(t, `location.search === '?assignee=s-priya' && document.querySelector('[data-only=assignee] .tk-count').textContent === '1'`, 3*time.Second)
	p.Wait(t, rowKeys+`.join() === 'WEB-2'`, 3*time.Second)
	key(t, p, "Escape") // the list
	key(t, p, "Escape") // the popover
	p.Wait(t, `!document.getElementById('list-f-sheet').matches(':popover-open')`, time.Second)

	today := time.Now().Format(time.DateOnly)
	p.Eval(t, `(document.querySelector('[data-only=more]').click(), true)`, nil)
	focusIn(t, p, "list-f-created-from", "[part~=button]")
	enter(t, p)
	p.Wait(t, `document.getElementById('list-f-created-from').shadowRoot.activeElement?.localName === 'td'`, 2*time.Second)
	enter(t, p)
	p.Wait(t, `location.search === '?assignee=s-priya&created_from=`+today+`' && document.querySelector('[data-only=more] .tk-count').textContent === '1'`, 3*time.Second)

	p.Eval(t, `(history.back(), true)`, nil)
	p.Wait(t, `location.search === '?assignee=s-priya' && document.getElementById('list-f-created-from').value === '' && JSON.stringify(document.getElementById('list-f-assignee-pick').value) === '["s-priya"]' && document.querySelector('[data-only=more] .tk-count').hidden`, 3*time.Second)
	p.Eval(t, `(document.querySelector('.list-chips__clear').click(), true)`, nil)
	p.Wait(t, `location.search === '' && JSON.stringify(document.getElementById('list-f-assignee-pick').value) === '[]'`, 3*time.Second)
	noErrors(t, p)
}

// FR-10: the create dialog picks the assignee by typing a name; the new
// issue has them.
func TestCreatePickAssignee(t *testing.T) {
	e := webtest.Start(t)
	issueData(t, e)
	b := browsertest.Start(t)
	p := b.NewPage(t, 1280, 900)
	p.Navigate(t, e.URL+"/issues")
	p.Wait(t, `customElements.get('sb-select') && document.getElementById('create-assignee')?.shadowRoot`, 5*time.Second)
	p.Eval(t, `(document.querySelector('[commandfor=create]').click(), true)`, nil)
	p.Wait(t, `document.activeElement?.id === 'create-summary'`, 2*time.Second)
	typeKeys(t, p, "Picked by name")
	focusIn(t, p, "create-assignee", "input")
	typeKeys(t, p, "tom")
	enter(t, p)
	p.Wait(t, `document.getElementById('create-assignee').value === 's-tomasz'`, 2*time.Second)
	p.Eval(t, `(document.querySelector('#create .tk-btn--primary').click(), true)`, nil)
	p.Wait(t, `document.querySelector('#issue-panel #issue-assignee')?.getAttribute('value') === 's-tomasz'`, 5*time.Second)
	var summary string
	p.Eval(t, `document.getElementById('issue-summary-text')?.textContent`, &summary)
	if summary != "Picked by name" {
		t.Errorf("the panel shows %q", summary)
	}
	noErrors(t, p)
}

// FR-10, FR-19, FR-23 (US-08, UI review: Pickers): the create dialog
// picks the parent among the project's valid parents and labels among
// its labels or a new one, both searched on the server; a field's
// refusal goes once the field changes, as FR-10.4 asks no more than that
// it shows beside the field with the text kept.
func TestCreateParentAndLabels(t *testing.T) {
	e := webtest.Start(t)
	issueData(t, e)
	b := browsertest.Start(t)
	p := b.NewPage(t, 1280, 900)
	p.Navigate(t, e.URL+"/issues")
	p.Wait(t, `customElements.get('sb-select') && document.getElementById('create-parent')?.shadowRoot`, 5*time.Second)
	p.Eval(t, `(document.querySelector('[commandfor=create]').click(), true)`, nil)
	p.Wait(t, `document.activeElement?.id === 'create-summary'`, 2*time.Second)
	// A subtask without a parent is refused beside the parent picker.
	p.Eval(t, `(document.querySelector('#create input[name=type][value=subtask]').click(), true)`, nil)
	typeKeys(t, p, "Picked parent")
	enter(t, p)
	p.Wait(t, `document.getElementById('create-parent-error').textContent === 'A subtask needs a parent.'`, 5*time.Second)
	// The parent's list offers the story and the bug, not the epic.
	focusIn(t, p, "create-parent", "input")
	p.Wait(t, `((r) => r.some((o) => o.value === 'WEB-2') && r.some((o) => o.value === 'WEB-3') && !r.some((o) => o.value === 'WEB-1'))(JSON.parse(document.getElementById('create-parent').getAttribute('results') || '[]'))`, 5*time.Second)
	typeKeys(t, p, "safari")
	p.Wait(t, `((r) => r.length === 1 && r[0].value === 'WEB-3')(JSON.parse(document.getElementById('create-parent').getAttribute('results') || '[]'))`, 5*time.Second)
	enter(t, p)
	p.Wait(t, `document.getElementById('create-parent').value === 'WEB-3' && document.getElementById('create-parent-error').textContent === ''`, 3*time.Second)
	// Labels: an existing one, then a new one.
	focusIn(t, p, "create-labels", "input")
	typeKeys(t, p, "mot")
	p.Wait(t, `((r) => r[0]?.value === 'motion' && r.some((o) => o.value === 'mot' && o.description === 'New label'))(JSON.parse(document.getElementById('create-labels').getAttribute('results') || '[]'))`, 5*time.Second)
	enter(t, p)
	typeKeys(t, p, "glide")
	p.Wait(t, `JSON.parse(document.getElementById('create-labels').getAttribute('results') || '[]').some((o) => o.value === 'glide')`, 5*time.Second)
	enter(t, p)
	p.Wait(t, `JSON.stringify(document.getElementById('create-labels').value) === '["motion","glide"]'`, 3*time.Second)
	// A refused summary's message goes once the summary changes.
	p.Eval(t, `(document.getElementById('create-summary').focus(), document.getElementById('create-summary').select(), true)`, nil)
	p.Call(t, "Input.insertText", map[string]any{"text": " "})
	p.Eval(t, `(document.querySelector('#create .tk-btn--primary').click(), true)`, nil)
	p.Wait(t, `document.getElementById('create-summary-error')?.textContent === 'A summary has 1 to 255 characters.'`, 5*time.Second)
	typeKeys(t, p, "x")
	p.Wait(t, `document.getElementById('create-summary-error').textContent === ''`, 2*time.Second)
	p.Eval(t, `(document.getElementById('create-summary').select(), true)`, nil)
	typeKeys(t, p, "Picked parent")
	p.Eval(t, `(document.querySelector('#create .tk-btn--primary').click(), true)`, nil)
	p.Wait(t, `document.getElementById('issue-panel').open && document.getElementById('issue-summary-text')?.textContent === 'Picked parent'`, 5*time.Second)
	var got []string
	p.Eval(t, `[...document.querySelectorAll('#issue-panel .tk-issue__label .tk-label')].map((l) => l.textContent)`, &got)
	if strings.Join(got, " ") != "glide motion" {
		t.Errorf("the new issue's labels: %q", got)
	}
	noErrors(t, p)
}

// FR-23 (UI review: Pickers): the issue's label picker searches the
// project's labels and adds a new one it offers; it empties itself.
func TestIssueLabelPicker(t *testing.T) {
	e := webtest.Start(t)
	issueData(t, e)
	p := openIssue(t, e, 1280, 900)
	p.Wait(t, `customElements.get('sb-select') && document.getElementById('issue-label')?.shadowRoot`, 5*time.Second)
	focusIn(t, p, "issue-label", "input")
	typeKeys(t, p, "anim")
	p.Wait(t, `JSON.parse(document.getElementById('issue-label').getAttribute('results') || '[]').some((o) => o.value === 'anim' && o.description === 'New label')`, 5*time.Second)
	enter(t, p)
	p.Wait(t, `[...document.querySelectorAll('#issue-side .tk-issue__label .tk-label')].some((l) => l.textContent === 'anim') && document.getElementById('issue-label').value === ''`, 5*time.Second)
	noErrors(t, p)
}
