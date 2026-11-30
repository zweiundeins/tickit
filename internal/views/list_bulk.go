package views

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/ui"
)

// Bulk edit in the issue list (FR-58): the selection is the tab's, the
// signal $_bulk.ids (issue ids, at most tracker.MaxBatch), kept across the
// list's pages and filters. The shared rows carry a checkbox each
// (.list-check, data-i), the head one for the page (.list-check-all);
// the list's container sets them from the selection after every frame and
// every change of it. The bar above the list posts the change.

// BulkID is the id of the bulk edit's bar; BulkDeleteID of its dialog.
const (
	BulkID       = "list-bulk"
	BulkDeleteID = "bulk-delete"
)

var (
	// bulkSignal is the selection's signal, declared with the list's.
	bulkSignal = `_bulk: {ids: [], op: '', msg: '', ok: true, field: '', value: '', ref: ''}`
	bulkCount  = Selected("$_bulk.ids.length")
	// bulkSay says the count where it is on the page from the start: the
	// bar's own count shows with the bar.
	bulkSay   = `$_bulk.ids.length ? ` + bulkCount + ` : ''`
	bulkNoIDs = `$_bulk.ids.length === 0`
	// bulkHidden hides the bar while nothing is selected, once no change
	// is on its way.
	bulkHidden = bulkNoIDs + ` && $_bulk.op === ''`
	// bulkDeleteText is the delete dialog's question.
	bulkDeleteText = `$_bulk.ids.length === 1 ? 'The selected issue will be deleted.' : $_bulk.ids.length + ' issues will be deleted.'`
)

// Selected is how many issues a bar has selected, in the same words on
// the list and the backlog: n is the expression of the number.
func Selected(n string) string {
	return `(` + n + ` === 1 ? '1 issue selected' : ` + n + ` + ' issues selected')`
}

func bulkOff() templ.Attributes { return OffKeepFocus(bulkNoIDs, Pending("_bulk.op")) }

// bulkChoice is a control that changes field to value for the selection.
func bulkChoice(field, value string) templ.Attributes {
	return templ.Attributes{"data-bulk": field, "data-value": value}
}

// bulkPeople are the bulk Assign picker's choices: Me, Unassigned, then
// the people of the list's options.
func bulkPeople(p ListPage) []ui.Option {
	out := []ui.Option{{Value: tracker.Me, Label: "Me"}, {Value: tracker.Unassigned, Label: "Unassigned"}}
	for _, id := range p.Options.People {
		out = append(out, ui.Option{Value: id, Label: p.People[id].Name})
	}
	return out
}

// bulkAssign sends the picked assignee for the selection through the
// bar's handler, gives the focus back to Assign and empties the picker.
var bulkAssign = `evt.detail.value && ((b) => { b.dataset.value = evt.detail.value === '` + tracker.Unassigned + `' ? '' : evt.detail.value; document.querySelector('[popovertarget=bulk-assign]').focus(); b.click(); el.value = '' })(document.getElementById('bulk-assign-go'))`

// bulkAssignToggle marks the button open, and puts the focus in the
// picker when the popover opens.
var bulkAssignToggle = listToggle + `; evt.newState === 'open' && requestAnimationFrame(() => el.querySelector('sb-select').shadowRoot?.querySelector('input')?.focus())`

// bulkLabel adds the label typed in #bulk-label, or removes it (ref).
func bulkLabel(ref string) templ.Attributes {
	return templ.Attributes{"data-bulk": tracker.FieldLabels, "data-to": ref}
}

func sprintOption(s tracker.SprintOption) string {
	label := s.ProjectKey + " · " + s.Name
	if s.State == tracker.SprintActive {
		label += " (active)"
	}
	return label
}

// bulkInit, on the list's container: el.sync checks the rows' boxes from
// the selection, again after every frame.
const bulkInit = `el.sync = () => {
	const ids = $_bulk.ids, boxes = [...el.querySelectorAll('.list-check')]
	let n = 0
	for (const b of boxes) { b.checked = ids.includes(b.dataset.i); n += b.checked }
	const all = el.querySelector('.list-check-all')
	if (all) { all.checked = n > 0 && n === boxes.length; all.indeterminate = n > 0 && n < boxes.length }
}
new MutationObserver(() => el.sync()).observe(el, {childList: true, subtree: true, attributes: true, attributeFilter: ['data-i']})
el.sync()`

// bulkSync checks the boxes again when the selection changes.
const bulkSync = `$_bulk.ids.length >= 0 && el.sync && el.sync()`

// bulkPick, on the list's container: a row's box or the page's box
// changes the selection, up to its cap.
var bulkPick = `const t = evt.target
if (!t.matches('.list-check, .list-check-all')) return
const boxes = t.matches('.list-check') ? [t] : [...el.querySelectorAll('.list-check')]
const ids = $_bulk.ids.filter((id) => !boxes.some((b) => b.dataset.i === id))
if (t.checked) for (const b of boxes) {
	if (ids.length >= ` + strconv.Itoa(tracker.MaxBatch) + `) { $_bulk.ok = false; $_bulk.msg = 'You can change ` + strconv.Itoa(tracker.MaxBatch) + ` issues at once.'; break }
	ids.push(b.dataset.i)
}
$_bulk.ids = ids
el.sync()`

// bulkClick, on the bar: a choice posts the change for the selection;
// one at a time.
var bulkClick = `const b = evt.target.closest('[data-bulk], [data-bulk-clear]')
if (!b || !el.contains(b) || b.disabled) return
if (b.dataset.bulkClear) { $_bulk.ids = []; $_bulk.msg = ''; ` + bulkRefocus + `; return }
if ($_bulk.op !== '' || $_bulk.ids.length === 0) return
let value = b.dataset.value || ''
if (b.dataset.bulk === '` + tracker.FieldLabels + `') {
	const i = document.getElementById('bulk-label')
	value = i.value.trim()
	if (!value) { i.focus(); return }
}
b.closest('[popover]')?.hidePopover()
b.closest('dialog')?.close()
$_bulk.field = b.dataset.bulk
$_bulk.value = value
$_bulk.ref = b.dataset.to || ''
$_bulk.msg = ''
$_problem = ''
$_bulk.op = ` + newOp + `
tkOps.send($_bulk.op, @post('/cmd/issues/bulk', {headers: {'Tab-Id': $_tab, 'Op-Id': $_bulk.op}, payload: {tab: $_tab, op: $_bulk.op, issues: $_bulk.ids, field: $_bulk.field, value: $_bulk.value, ref: $_bulk.ref}, requestCancellation: 'disabled'}))`

// bulkRefocus moves the focus out of the bar once nothing is selected and
// it hides: to the page's box, else to the search.
const bulkRefocus = `(document.querySelector('.list-check-all') || document.getElementById('list-q')).focus()`

// bulkLabelEnter adds the typed label on Enter.
const bulkLabelEnter = `evt.key === 'Enter' && (evt.preventDefault(), el.closest('[popover]').querySelector('[data-to="add"]').click())`

// bulkSettle shows the outcome: how many changed and, one a line, the
// issues refused and why (FR-58.2), which stay selected.
const bulkSettle = `const op = $_bulk.op
if (!op) return
const o = $_outcomes[op]
if (!o) return
$_bulk.ok = o.ok
$_bulk.msg = o.msg || (o.ok ? 'Done.' : 'This did not go through.')
const had = document.getElementById('` + BulkID + `').contains(document.activeElement)
if (o.data && o.data.refused) $_bulk.ids = o.data.refused.map((r) => r.id)
if (had && $_bulk.ids.length === 0) ` + bulkRefocus + `
if (o.ok && $_bulk.field === '` + tracker.FieldLabels + `') document.getElementById('bulk-label').value = ''
$_bulk.op = ''`

var bulkFailed = Failed("_bulk.op")
