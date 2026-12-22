package views

import (
	"encoding/json"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"

	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/ui"
)

// The issue list (FR-50 to FR-55): a filter form in the document and the
// list itself, a shared view keyed by its normalised query (MP-11), which
// the stream patches as #issue-list.

// IssueListID is the id of the list's region, which its view patches.
const IssueListID = "issue-list"

// ListFormID is the id of the list's filter form.
const ListFormID = "list-filter"

// ListScript draws the list's active filters as chips.
const ListScript = "list.js"

// ListSheetID is the id of the popover that holds every filter.
const ListSheetID = "list-f-sheet"

// mainFilters are the filters with a button of their own; the others are
// under "More filters".
var mainFilters = []string{"project", "status", "assignee", "type"}

// dateFilters are the date ranges, under "More filters".
var dateFilters = []string{"due", "created", "resolved"}

// mainGroups are the filters with a button, in mainFilters' order.
func mainGroups(gs []filterGroup) []filterGroup {
	var out []filterGroup
	for _, name := range mainFilters {
		for _, g := range gs {
			if g.Name == name {
				out = append(out, g)
			}
		}
	}
	return out
}

func moreNames(gs []filterGroup) string {
	var out []string
	for _, g := range gs {
		if !g.Main {
			out = append(out, g.Name)
		}
	}
	return strings.Join(append(out, dateFilters...), " ")
}

func allNames(gs []filterGroup) string {
	out := make([]string, len(gs))
	for i, g := range gs {
		out[i] = g.Name
	}
	return strings.Join(append(out, dateFilters...), " ")
}

func (p ListPage) dateCount() int {
	f := p.Filter
	return rangeCount(f.DueFrom, f.DueTo) + rangeCount(f.CreatedFrom, f.CreatedTo) + rangeCount(f.ResolvedFrom, f.ResolvedTo)
}

func moreCount(p ListPage, gs []filterGroup) int {
	n := p.dateCount()
	for _, g := range gs {
		if !g.Main {
			n += g.count()
		}
	}
	return n
}

func allCount(p ListPage, gs []filterGroup) int {
	n := p.dateCount()
	for _, g := range gs {
		n += g.count()
	}
	return n
}

// IssueList is a page of a list as its shared view renders it: nothing
// about the viewer.
type IssueList struct {
	Results tracker.Results
	People  map[string]people.Person
	Sort    tracker.Sort
	// Values is the list's query with "me" resolved, for the links of its
	// pages (the page's script keeps "me" in the URL).
	Values   url.Values
	Filtered bool
	Now      time.Time
	// Project is the one project the filter names, if it names one and
	// the reader can read it: the list is then that project's Issues tab
	// (FR-01.4).
	Project *tracker.Project
}

// faces are the people the rows show, for the region's FaceStyles.
func (l IssueList) faces() []ui.Person {
	var out []ui.Person
	for _, i := range l.Results.Issues {
		for _, id := range []string{i.Assignee, i.Reporter} {
			if id != "" {
				out = append(out, UIPerson(l.People[id]))
			}
		}
	}
	return out
}

// PageHref is the address of page n of the list.
func (l IssueList) PageHref(n int) string {
	v := url.Values{}
	for k, x := range l.Values {
		v[k] = x
	}
	v.Del("page")
	if n > 1 {
		v.Set("page", strconv.Itoa(n))
	}
	return listHref(v)
}

func listHref(v url.Values) string {
	if len(v) == 0 {
		return "/issues"
	}
	return "/issues?" + v.Encode()
}

// dir is aria-sort of a column: the direction the list sorts by it.
func (l IssueList) dir(by string) string {
	s := l.Sort
	if !s.Valid() {
		s = tracker.DefaultSort
	}
	switch {
	case s.By != by:
		return ""
	case s.Desc:
		return "descending"
	}
	return "ascending"
}

// sortColumn is a column of the list and what it sorts by.
type sortColumn struct{ Label, By, Align string }

var listColumns = []sortColumn{
	{"Type", tracker.SortType, ""},
	{"Key", tracker.SortKey, ""},
	{"Summary", tracker.SortSummary, ""},
	{"Priority", tracker.SortPriority, ""},
	{"Status", tracker.SortStatus, ""},
	{"Assignee", tracker.SortAssignee, ""},
	{"Reporter", tracker.SortReporter, ""},
	{"Project", tracker.SortProject, ""},
	{"Created", tracker.SortCreated, "end"},
	{"Updated", tracker.SortUpdated, "end"},
	{"Due", tracker.SortDue, "end"},
	{"Resolved", tracker.SortResolved, "end"},
}

// firstDesc are the columns a first click sorts descending: Priority puts
// Critical first (US-52).
var firstDesc = []string{tracker.SortPriority}

func sortAttrs(c sortColumn) templ.Attributes {
	a := templ.Attributes{"data-sort": c.By}
	if slices.Contains(firstDesc, c.By) {
		a["data-first"] = "desc"
	}
	return a
}

// LabelHref is the issue list of the issues with a label (FR-23.2).
func LabelHref(label string) string { return "/issues?label=" + url.QueryEscape(label) }

// Category is a status category as internal/ui draws it.
func Category(c tracker.Category) ui.StatusCategory {
	switch c {
	case tracker.InProgress:
		return ui.InProgress
	case tracker.Done:
		return ui.Done
	}
	return ui.ToDo
}

// due is an issue's due date as a time, zero for none.
func due(i tracker.Issue) time.Time {
	t, _ := time.Parse(time.DateOnly, i.Due)
	return t
}

func issueCount(r tracker.Results) string {
	if r.Total == 1 && !r.Capped {
		return "1 issue"
	}
	return r.Count() + " issues"
}

// ListPage is the list's page: the filter form, the saved filters and the
// list.
type ListPage struct {
	List    IssueList
	Filter  tracker.Filter // as the URL has it, "me" kept
	Sort    tracker.Sort
	Page    int
	Options tracker.FilterOptions
	People  map[string]people.Person // of Options.People
	Saved   []tracker.SavedFilter
	// Query is the list's query string, for the export's link.
	Query string
	// Unwatched: the stream has no view of this list yet (a query too long
	// for a view's name that no action stored): the page posts it once.
	Unwatched bool
	// Me and Moderates are for the issue panel (views.IssuePanel).
	Me        string
	Moderates bool
	Deletes   Deletes
	// Admins are the keys of the projects whose Settings tab the reader
	// sees, for the head the shared view draws (FR-01.4).
	Admins []string
}

// ListHeadID and ListTabsID are the ids of the list's head and of its
// project's tabs, which its view patches with the list (FR-01.4).
const (
	ListHeadID = "list-head"
	ListTabsID = "list-tabs"
)

// listTabs are a project's tabs with Issues current; the shared view
// shows Settings by the reader's $_ladmin.
func listTabs(key string) []ui.NavItem {
	items := ProjectTabs(key, "issues", true)
	for i := range items {
		if items[i].Label == "Settings" {
			k, _ := json.Marshal(key)
			items[i].Attrs = templ.Attributes{"data-show": "$_ladmin.includes(" + string(k) + ")"}
		}
	}
	return items
}

func (p ListPage) adminSignal() string {
	b, _ := json.Marshal(p.Admins)
	if p.Admins == nil {
		b = []byte("[]")
	}
	return string(b)
}

// filterOption is a value a filter offers.
type filterOption struct {
	Value, Label string
	Checked      bool
}

// filterGroup is a filter of the form: its name in the URL and its values.
type filterGroup struct {
	ID, Label, Name string
	Main            bool // a button of its own (mainFilters)
	Options         []filterOption
	// People is a filter of people (assignee, reporter): a picker to
	// type a name in, since the list of people is long.
	People bool
}

func (g filterGroup) pickerOptions() []ui.Option {
	out := make([]ui.Option, len(g.Options))
	for i, o := range g.Options {
		out[i] = ui.Option{Value: o.Value, Label: o.Label}
	}
	return out
}

// pickerValue is the checked values as the picker's JSON value.
func (g filterGroup) pickerValue() string {
	v := []string{}
	for _, o := range g.Options {
		if o.Checked {
			v = append(v, o.Value)
		}
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func (g filterGroup) count() int {
	n := 0
	for _, o := range g.Options {
		if o.Checked {
			n++
		}
	}
	return n
}

func checked(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// groups are the form's filters, each with the model's values (FR-51.2).
func (p ListPage) groups() []filterGroup {
	f := p.Filter
	var g []filterGroup
	add := func(id, label, name string, sel []string, opts ...filterOption) {
		for i := range opts {
			opts[i].Checked = checked(sel, opts[i].Value)
		}
		g = append(g, filterGroup{ID: "list-f-" + id, Label: label, Name: name, Options: opts, Main: slices.Contains(mainFilters, name)})
	}
	var o []filterOption
	for _, pr := range p.Options.Projects {
		o = append(o, filterOption{Value: pr.Key, Label: pr.Name + " (" + pr.Key + ")"})
	}
	add("project", "Project", "project", f.Projects, o...)
	o = nil
	for _, t := range tracker.Types {
		o = append(o, filterOption{Value: string(t), Label: t.Name()})
	}
	add("type", "Type", "type", strs(f.Types), o...)
	o = nil
	for _, s := range p.Options.Statuses {
		o = append(o, filterOption{Value: s.ID, Label: s.Name})
	}
	add("status", "Status", "status", f.Statuses, o...)
	o = nil
	for _, c := range tracker.Categories {
		o = append(o, filterOption{Value: string(c), Label: c.Name()})
	}
	add("category", "Category", "category", strs(f.Categories), o...)
	o = nil
	for i := len(tracker.Priorities) - 1; i >= 0; i-- {
		pr := tracker.Priorities[i]
		o = append(o, filterOption{Value: string(pr), Label: pr.Name()})
	}
	add("priority", "Priority", "priority", strs(f.Priorities), o...)
	people := func(extra ...filterOption) []filterOption {
		out := extra
		for _, id := range p.Options.People {
			out = append(out, filterOption{Value: id, Label: p.People[id].Name})
		}
		return out
	}
	add("assignee", "Assignee", "assignee", f.Assignees, people(filterOption{Value: tracker.Me, Label: "Me"}, filterOption{Value: tracker.Unassigned, Label: "Unassigned"})...)
	g[len(g)-1].People = true
	add("reporter", "Reporter", "reporter", f.Reporters, people(filterOption{Value: tracker.Me, Label: "Me"})...)
	g[len(g)-1].People = true
	o = nil
	for _, l := range p.Options.Labels {
		o = append(o, filterOption{Value: l, Label: l})
	}
	add("label", "Label", "label", f.Labels, o...)
	o = nil
	for _, c := range p.Options.Components {
		o = append(o, filterOption{Value: c, Label: c})
	}
	add("component", "Component", "component", f.Components, o...)
	o = []filterOption{{Value: tracker.NoSprint, Label: "No sprint"}}
	for _, s := range p.Options.Sprints {
		label := s.ProjectKey + " · " + s.Name
		if s.State == tracker.SprintActive {
			label += " (active)"
		}
		o = append(o, filterOption{Value: s.ID, Label: label})
	}
	add("sprint", "Sprint", "sprint", f.Sprints, o...)
	// FR-157.9: only once an issue the list can show has a session.
	if len(p.Options.Sessions) > 0 || len(f.Sessions) > 0 {
		o = []filterOption{{Value: tracker.NoSession, Label: "No session"}}
		for _, s := range p.Options.Sessions {
			o = append(o, filterOption{Value: s, Label: s})
		}
		add("session", "Session", "session", f.Sessions, o...)
	}
	return g
}

func strs[T ~string](in []T) []string {
	out := make([]string, len(in))
	for i, x := range in {
		out[i] = string(x)
	}
	return out
}

func rangeCount(a, b string) int {
	n := 0
	if a != "" {
		n++
	}
	if b != "" {
		n++
	}
	return n
}

func countText(n int) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n)
}

// savedHref is the list a saved filter shows.
func savedHref(f tracker.SavedFilter) string {
	q := tracker.Query{Filter: f.Filter, Sort: f.Sort}
	return listHref(q.Values())
}

// The list's Datastar expressions. The page's script reads the form, never
// a person's value inside an expression (NFR-13).

// listQS is the form as a query string, empty values left out.
const listQS = `((f) => { const p = new URLSearchParams(); for (const [k, v] of new FormData(f)) if (v !== '') p.append(k, v); return p.toString() })(document.getElementById('` + ListFormID + `'))`

// listSend shows the form's list: it puts the query in the address (a new
// history entry when push holds, else in place of the current one) and
// posts it, which moves the tab's stream to the list's view (FR-55).
func listSend(push string) string {
	return `(((qs) => { const url = '/issues' + (qs ? '?' + qs : ''); if (url !== location.pathname + location.search) history[(` + push + `) ? 'pushState' : 'replaceState'](null, '', url); $_list.query = qs })(` + listQS + `), ` +
		`@post('/cmd/list/view', {headers: {'Tab-Id': $_tab}, payload: {tab: $_tab, view: $_views, query: $_list.query}}))`
}

// listCounts writes how many values the filters a button opens have on
// it (data-count names them).
const listCounts = `document.getElementById('` + ListFormID + `').querySelectorAll('[data-count]').forEach(c => { const n = c.dataset.count.split(' ').flatMap(k => [...document.querySelectorAll('[data-in="' + k + '"]')]).reduce((n, i) => n + (i.type === 'checkbox' ? +i.checked : Array.isArray(i.value) ? i.value.length : i.value ? 1 : 0), 0); c.textContent = n || ''; c.hidden = !n })`

// listPickers are the form's Starbase pickers, which are no form elements:
// set each from p, a URLSearchParams.
const listPickers = `el.querySelectorAll('sb-select[name], sb-date-picker[name]').forEach(c => c.value = c.hasAttribute('multiple') ? p.getAll(c.getAttribute('name')) : (p.get(c.getAttribute('name')) ?? ''))`

var (
	listSignals = `{_list: {query: ''}, _save: {op: '', name: '', msg: ''}, _toasts: [], ` + bulkSignal + `}`
	// listInput: a changed filter shows its first page (FR-51.3); typing
	// replaces the history entry, other changes add one.
	listInput  = `(evt.target.name !== 'page' && (el.elements.page.value = ''), ` + listCounts + `, ` + listSend(`evt.target.type !== 'search'`) + `)`
	listSubmit = listSend(`true`)
	// listPop restores the form from the address on back and forward.
	listPop = `location.pathname === '/issues' && (((f, p) => { for (const i of f.elements) { if (!i.name) continue; if (i.type === 'checkbox') i.checked = p.getAll(i.name).includes(i.value); else i.value = p.get(i.name) ?? '' } ` + listPickers + ` })(el, new URLSearchParams(location.search)), ` + listCounts + `, ` + listSend(`false`) + `)`
	// listClear empties the filters, the sort kept.
	listClear = `(((f, el, p) => { for (const i of f.elements) { if (i.type === 'checkbox') i.checked = false; else if (i.name && i.name !== 'sort' && i.name !== 'dir') i.value = '' } ` + listPickers + ` })(document.getElementById('` + ListFormID + `'), document.getElementById('` + ListFormID + `'), new URLSearchParams()), ` + listCounts + `, ` + listSend(`true`) + `)`
	// listClick, on the list's container: a sort header cycles ascending
	// (descending for data-first="desc"), the other way and the default,
	// created newest first (FR-53.1); a page
	// link shows that page; a click on a row opens its issue.
	listClick = `((t, f) => {
	const s = t.closest('[data-sort]'), a = t.closest('.tk-pages a[href]'), row = t.closest('tr[data-href]')
	if (s) {
		const col = s.dataset.sort, first = s.dataset.first || 'asc', cs = f.elements.sort.value, ec = cs || 'created', ed = cs ? (f.elements.dir.value || 'asc') : 'desc'
		let ns = col, nd = first
		if (ec === col && ed === first) nd = first === 'asc' ? 'desc' : 'asc'
		else if (ec === col && cs) ns = nd = ''
		if (ns === 'created' && nd === 'desc') ns = nd = ''
		f.elements.sort.value = ns; f.elements.dir.value = nd; f.elements.page.value = ''
		return true
	}
	if (a) {
		evt.preventDefault()
		f.elements.page.value = new URL(a.href).searchParams.get('page') || ''
		document.getElementById('` + IssueListID + `').scrollIntoView({block: 'nearest'})
		return true
	}
	if (row && !t.closest('a, button, input, label')) row.querySelector('a[href]')?.click()
	return false
})(evt.target, document.getElementById('` + ListFormID + `')) && ` + listSend(`true`)
	listFailed = `evt.detail.el === el && ['error', 'retries-failed'].includes(evt.detail.type) && ($_problem = 'The list did not update. Try again in a moment.')`
	// listInit posts a list whose view the stream lacks (ListPage.Unwatched).
	listInit = listSend(`false`)
	// syncExpanded keeps a filter button's aria-expanded with its popover.
	listToggle = `document.querySelectorAll('[popovertarget="' + el.id + '"]').forEach(b => b.setAttribute('aria-expanded', evt.newState === 'open'))`
	// sheetOnly makes the filters' popover show what its button names, as
	// the click comes before the popover opens.
	sheetOnly = `document.getElementById('` + ListSheetID + `').dataset.only = el.dataset.only`
	// sheetToggle marks the button that opened the filters expanded.
	sheetToggle = `document.querySelectorAll('[popovertarget="' + el.id + '"][data-only]').forEach(b => b.setAttribute('aria-expanded', evt.newState === 'open' && b.dataset.only === el.dataset.only))`
)

// Saving the list's filter (FR-56.1).
var (
	saveFilter        = `$_save.name.trim() && ` + Act("_save.op", "/cmd/filters/save", "name: $_save.name, query: "+listQS)
	saveFilterSettled = Settle("_save.op", "o.ok ? ($_save.msg = '', $_save.name = '', $_toasts = [...$_toasts.slice(-2), {id: 'saved-' + $_save.op, text: 'Saved. It is in Filters now.', variant: 'ok', href: '/filters', label: 'Open Filters'}], document.getElementById('save-filter').close()) : ($_save.msg = o.msg)")
	saveFilterFailed  = Failed("_save.op")
)
