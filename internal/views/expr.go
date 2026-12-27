package views

import (
	"github.com/a-h/templ"

	"github.com/zweiundeins/tickit/internal/ui"
)

// The document's Datastar expressions, as constants: no value from a
// person goes into one (NFR-13). Values reach the page as escaped HTML or
// as signals. Areas build their actions with Act, Pending, Busy, Settle and
// Failed, each naming the signal that holds its control's pending op id
// (a constant such as "_rename.op").

// slowLink is true on a slow link, measured once as the page starts. Where
// the browser has navigator.connection (Chromium): data saving, or a link
// it calls 2g or 3g. Elsewhere, from Navigation Timing: the document's
// first byte more than 300 ms after its request, or under 100 KB/s.
const slowLink = `((c, n) => c ? c.saveData || ['slow-2g', '2g', '3g'].includes(c.effectiveType) : !!n && n.transferSize > 0 && (n.responseStart - n.requestStart > 300 || n.transferSize < 100 * (n.responseEnd - n.responseStart)))(navigator.connection, performance.getEntriesByType('navigation')[0])`

// openStream opens the tab's stream with the page's views. On a slow link,
// measured as the page starts, it sends Save-Data: on (edge.SlowLink). The URL stays the same,
// so a stream opened again aborts the old request. retry 'error' retries
// through network errors and every 4xx and 5xx and never gives up, but
// leaves a stream the server ends closed: on a deploy the server ends it
// with sse.Reconnect, which runs this again. It reports the build that
// rendered the page and whether the person typed as signals, for the
// refresh after a deploy (web.refresh): Datastar builds the headers once,
// and its own reopens (a retry, a tab shown again) read the signals afresh.
// The exclude keeps the default from dropping every _ signal. The page is
// out of sync until the tab view's first frame (opsSynced).
const openStream = `($_synced = false, @get('/stream?tab=' + $_tab + '&alive=1&v=' + encodeURIComponent($_views), {headers: $_slow ? {'Save-Data': 'on'} : {}, filterSignals: {include: /^_(build|dirty)$/, exclude: /(?!)/}, retry: 'error', retryMaxCount: Infinity, retryMaxWait: 10000}))`

// behind asks the server to pace the tab's stream each time newest-frame.js
// reports that the page fell behind it (newest-frame-behind); /pace counts
// the report too. It runs on <body>, where the event bubbles to: a @post
// from the stream's element would abort its stream.
const behind = `@post('/pace?tab=' + $_tab, {requestCancellation: 'disabled'})`

// alive answers each heartbeat ($_ping), which the stream promised with
// alive=1: the server ends the stream of a page that went away without
// closing its connection, and with it the page's faces (MP-02.3). It runs
// on an element of its own: a @post from the stream's element would abort
// its stream.
const alive = `$_ping > 0 && @post('/alive?tab=' + $_tab, {requestCancellation: 'disabled', retry: 'never', retryMaxCount: 0}).catch(() => {})`

// inputSeen reports that the person gave input (MP-02.4), at most once a
// minute while there is input, so a person with no input for 5 minutes
// shows as away and one who comes back shows at once. $_input is when it
// last reported. firstInput reports at the stream's first heartbeat when
// nothing did before: the page's opening counts as input, but its stream
// may not be open as it opens.
const inputSeen = `Date.now() - $_input > 60000 && ($_input = Date.now(), @post('/cmd/input', {headers: {'Tab-Id': $_tab, 'Op-Id': ` + newOp + `}, payload: {tab: $_tab}, requestCancellation: 'disabled', retry: 'never', retryMaxCount: 0}).catch(() => {}))`

const firstInput = `$_ping > 0 && $_input === 0 && ` + inputSeen

// revoked loads the page again when the person may no longer read one of
// its views (NFR-01.2): the server answers it as it would anyone without
// the right.
const revoked = `$_revoked && location.reload()`

// keepPlace keeps the focused element where it is on screen when a frame
// changes the layout above it (MP-03.3, NFR-48.1): a comment that comes in
// above the comment box someone types in, a row that grows above a focused
// one. The browser's scroll anchoring holds the first visible element
// instead, which can sit above the change. It notes the focused element's
// place after every scroll, focus and keystroke, and when the page's size
// changes and the element moved without a scroll, scrolls it back.
const keepPlace = `(() => { let at = null, top = 0; ` +
	`const note = () => { at = document.activeElement; top = at && at !== document.body ? at.getBoundingClientRect().top : 0 }; ` +
	`addEventListener('scroll', note, {passive: true}); document.addEventListener('focusin', note); document.addEventListener('input', note, true); ` +
	`new ResizeObserver(() => { const a = document.activeElement; ` +
	`if (a && a !== document.body && a === at && a.isConnected) { const d = a.getBoundingClientRect().top - top; if (Math.abs(d) >= 2) scrollBy(0, d) } note() }).observe(document.body) })()`

// startStream is the stream element's data-init.
const startStream = `$_beat = Date.now(); ` + openStream

// beat notes a sign of life: the hub patches $_ping every 20 s
// (live.Options.HeartbeatSignal), frames or not. It never writes $_stale:
// an effect re-runs on the signals it writes, so it undid every stale. A
// new stream's first frame clears it (web's connected view).
const beat = `$_ping, $_beat = Date.now()`

// watchdog opens the stream again when no heartbeat came for 50 s: a
// connection that went quiet without closing, as a laptop's after sleep
// (MP-10.1). A hidden tab has no stream (Datastar closes a @get there).
const watchdog = `!document.hidden && Date.now() - $_beat > 50000 && ($_beat = Date.now(), $_stale = true, ` + openStream + `)`

// streamFailed shows "Reconnecting" at once when the stream's request
// fails; the first frame of a new stream hides it.
const streamFailed = `evt.detail.el === el && ['error', 'retrying', 'retries-failed'].includes(evt.detail.type) && ($_stale = true, $_synced = false)`

// opsSynced hands $_outcomes to tkOps when the stream connected and the
// tab's view brought the row (tabs.View sets _synced), which ends the ops
// the row has no outcome for. opsSyncPatches keeps it to _synced, so a
// click never runs it. tabHidden: Datastar closes a hidden tab's stream
// and opens it again on show, without data-init and without retrying.
const (
	opsSynced      = `$_synced && tkOps.synced($_outcomes)`
	opsSyncPatches = `{include: /^_synced$/}`
	// opsSeen forgets the ops whose outcome a frame brought, so that a
	// later connect never ends one that left the row's newest outcomes.
	opsSeen        = `tkOps.seen($_outcomes)`
	opsSeenPatches = `{include: /^_outcomes(\.|$)/}`
	tabHidden      = `document.hidden && ($_synced = false)`
)

// typed marks the page as holding input, which the refresh after a deploy
// would lose to a reload.
const typed = `$_dirty = true`

// typedEarly is _dirty's first value (lith's template): whether a field
// that data-bind binds holds other than what the server rendered, typed
// before Datastar ran or restored by the browser.
const typedEarly = `[...document.querySelectorAll('input, textarea, select')].some(e => [...e.attributes].some(a => a.name.startsWith('data-bind')) &&
	((form, state) => (form.append(e.cloneNode(true)), form.reset(), state(form.firstChild) !== state(e)))(
		document.createElement('form'), f => [f.checked, f.value, ...[...f.selectedOptions ?? []].map(o => o.value)].join()))`

// follow goes where an action's answer says ($_goto, writer.OnceResult).
const follow = `$_goto && location.assign($_goto)`

// newOp is a new op id: what the page sends with an action, and what the
// tab's view brings back in $_outcomes.
const newOp = `Date.now().toString(36) + Math.random().toString(36).slice(2, 7)`

// Act posts an action to path with a new op id kept in the signal op,
// unless one is pending there. payload adds fields to {tab, op}, as
// "name: $_rename.name". requestCancellation 'disabled': Datastar cancels
// a request when another goes to the same URL, from any element.
func Act(op, path, payload string) string {
	if payload != "" {
		payload = ", " + payload
	}
	return `$` + op + ` === '' && ($_problem = '', $` + op + ` = ` + newOp + `, ` +
		Send(`$`+op, `@post('`+path+`', {headers: {'Tab-Id': $_tab, 'Op-Id': $`+op+`}, payload: {tab: $_tab, op: $`+op+payload+`}, requestCancellation: 'disabled'})`) + `)`
}

// Send hands the request of an op to tkOps (static/ops.js), which ends the
// op when the stream reconnects without its outcome: op is the expression
// of its id, post the @post that sends it. Every action with an op goes
// out through Send, and its @post sends the Tab-Id and Op-Id headers, so a
// rate limit answers with a notice before it reads the body (web.decode).
func Send(op, post string) string { return `tkOps.send(` + op + `, ` + post + `)` }

// Pending is true from the click until the stream brings the outcome.
func Pending(op string) string { return `$` + op + ` !== ''` }

// Revert, a data-effect on a native select that saves itself, puts back
// the value the frame rendered (data-saved) at every outcome and once its
// op ends: a select keeps the value picked through a morph, which changes
// only its options' attributes, so a refused, failed or dropped change
// would show as saved.
func Revert(op string) string { return `$_outcomes, $` + op + ` || (el.value = el.dataset.saved)` }

// RevertCheck is Revert for a checkbox that saves itself: data-saved is
// "1" when the stored value is checked.
func RevertCheck(op string) string {
	return `$_outcomes, $` + op + ` || (el.checked = el.dataset.saved === '1')`
}

func boolAttr(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// OffKeepFocus disables a control while off holds, and while pending
// holds unless it has the focus: that one is aria-disabled instead, since
// Chromium drops the focus of an element that turns disabled.
func OffKeepFocus(off, pending string) templ.Attributes {
	return templ.Attributes{
		"data-attr:disabled":      `(` + off + `) || ((` + pending + `) && document.activeElement !== el)`,
		"data-attr:aria-disabled": `!(` + off + `) && (` + pending + `) && document.activeElement === el ? 'true' : false`,
	}
}

// Busy is Pending for aria-busy: data-attr writes true as an empty value,
// which aria-busy reads as false.
func Busy(op string) string { return `$` + op + ` !== '' ? 'true' : false` }

// Settle, a data-effect, ends the pending state when the op's outcome
// arrives: it runs then, with the outcome as o ({ok, msg, field}), and
// clears the op.
func Settle(op, then string) string {
	return `$` + op + ` !== '' && $_outcomes[$` + op + `] && ((o => (` + then + `))($_outcomes[$` + op + `]), $` + op + ` = '')`
}

// Failed, on data-on:datastar-fetch, ends the pending state when the
// action's request reached no outcome and nothing on the stream will say
// so (Ended, MP-09.3).
func Failed(op string) string {
	return `evt.detail.el === el && ` + Ended + ` && ($` + op + ` = '', $_problem = ` + problem + `)`
}

// Ended is true of a datastar-fetch event that ends an op on the page: its
// retries failed, or it answered a 4xx that comes with no notice. A 403
// brings its refusal on the stream; a 409 (no stream for the tab), a 429
// and a 5xx a notice, or the stream that connects again (tkOps).
const Ended = `(evt.detail.type === 'retries-failed' || evt.detail.type === 'error' && ((s) => s >= 400 && s < 500 && ![403, 409, 429].includes(s))(+evt.detail.argsRaw.status))`

// problem is what the page says of an op Ended: only the page knows it.
const problem = `(evt.detail.type === 'retries-failed' ? 'The connection is down. Try again once it is back.' : 'This did not work. Reload the page and try again.')`

// The rename form of the person menu (FR-121).
var (
	rename        = Act("_rename.op", "/cmd/people/rename", "name: $_rename.name")
	renameSettled = Settle("_rename.op", "$_rename.ok = o.ok, $_rename.msg = o.ok ? 'Saved. Pages show it from their next load.' : o.msg")
	renameKind    = `$_rename.msg ? ($_rename.ok ? 'ok' : 'refused') : false`
	renameFailed  = Failed("_rename.op")

	colourPick    = Act("_colour.op", "/cmd/people/colour", "colour: evt.target.value")
	colourSettled = Settle("_colour.op", "$_colour.ok = o.ok, $_colour.msg = o.ok ? 'Saved.' : o.msg")
	colourKind    = `$_colour.msg ? ($_colour.ok ? 'ok' : 'refused') : false`
)

// logout logs out and goes where the answer says.
const logout = `@post('/cmd/logout')`

// The login form (FR-122), an action like the others: its refusal comes
// as the op's outcome, a limit of tries as a notice, and the page goes
// where the answer says. The password stays in a local signal and goes
// only in the payload; next is the page's own ?next=, which the server
// checks.
var (
	login        = `$_login.problem = '', $_login.field = '', ` + Act("_login.op", "/cmd/login", "email: $_login.email, password: $_login.password, next: new URLSearchParams(location.search).get('next') || '/'")
	loginSettled = Settle("_login.op", "o.ok || ($_login.problem = o.msg, $_login.field = o.field || '', o.field === 'email' || ($_login.password = ''), document.getElementById('login-' + (o.field || 'password')).focus())")
	loginFailed  = `evt.detail.el === el && ` + Ended + ` && ($_login.op = '', $_login.problem = ` + problem + `)`
	loginBusy    = Busy("_login.op")
	loginKind    = `$_login.problem && !$_login.field ? 'refused' : false`
	loginSignals = `{_login: {op: '', problem: '', field: ''}}`
)

// The display menu (theme, style, density) posts one preference; the
// stream brings the session's _prefs back, which applyPrefs puts on <html>
// and prefPressed on the menu's buttons. Every value names its own
// preference, so a button's value alone says whether it is pressed.
var (
	setPref        = Act("_display.op", "/cmd/prefs", "key: el.dataset.pref, value: el.dataset.value")
	displaySettled = Settle("_display.op", "o.ok || ($_problem = o.msg)")
	displayFailed  = Failed("_display.op")
)

const prefPressed = `[$_prefs.theme, $_prefs.style, $_prefs.density].includes(el.dataset.value) ? 'true' : 'false'`

// applyPrefs, a data-effect, keeps <html>, the color-scheme meta and the
// theme-color metas (FR-160.2) on the session's preferences.
const applyPrefs = `document.documentElement.dataset.tkTheme = $_prefs.theme; document.documentElement.dataset.tkStyle = $_prefs.style; document.documentElement.dataset.tkDensity = $_prefs.density; document.querySelector('meta[name=color-scheme]').content = $_prefs.theme === 'system' ? 'light dark' : $_prefs.theme; ` +
	`document.querySelectorAll('meta[name=theme-color]').forEach((m) => m.content = ($_prefs.theme === 'system' ? m.dataset.own : $_prefs.theme) === 'light' ? '` + ui.AppBackgroundLight + `' : '` + ui.AppBackground + `')`

// Dismissing the demo notice (DM-10.1) and the first-visit hint (DM-11)
// is a preference; each hides when the stream brings it.
var (
	dismissDemo    = Act("_dismiss.op", "/cmd/prefs", "key: 'demo', value: 'hidden'")
	dismissHint    = Act("_dismiss.op", "/cmd/prefs", "key: 'hint', value: 'hidden'")
	dismissSettled = Settle("_dismiss.op", "o.ok || ($_problem = o.msg)")
	dismissFailed  = Failed("_dismiss.op")
	dismissBusy    = Busy("_dismiss.op")
	demoHidden     = `$_prefs.hideDemo`
	hintHidden     = `$_prefs.hideHint`
	// hintOnce keeps the first-visit hint to the first page a tab shows: on
	// the next one it steps aside until the next visit.
	hintOnce        = `((k) => { try { const s = sessionStorage.getItem(k); s && s !== location.pathname ? el.classList.add('tk-hint--done') : sessionStorage.setItem(k, location.pathname) } catch (e) {} })('tickit-hint')`
	reconnectHidden = `!$_stale && !$_updating`
	problemHidden   = `!$_problem`
	// reconnectText: a server that stops says so first (web.stopping).
	reconnectText = `$_updating ? 'Updating, back in a moment.' : 'Reconnecting…'`
	// The refresh after a deploy (web.refresh) sets _updated, "typed" when
	// the page held input.
	updatedHidden = `!$_updated`
	updatedText   = `$_updated === 'typed' ? 'tickit has a new version. Reloading clears what you have not sent yet.' : 'tickit has a new version.'`
	updatedLive   = `$_updated ? ` + updatedText + ` : ''`
	reconnectLive = `(` + reconnectHidden + `) ? '' : ` + reconnectText
)

// ConfirmID is the document's dialog that asks before an action that
// cannot be taken back (Ask).
const ConfirmID = "tk-confirm"

// Ask runs act once the person confirms question in the document's
// confirm dialog, whose button says label. The dialog clicks the asking
// element again, marked, and the focus goes back to it when the dialog
// closes. question and label are constants, never a person's text.
func Ask(question, label, act string) string {
	return `el.dataset.asked ? (delete el.dataset.asked, ` + act + `) : ((d) => { d.querySelector('.tk-confirm__text').textContent = ` + jsString(question) +
		`; d.querySelector('[data-confirm] .tk-btn__label').textContent = ` + jsString(label) + `; d.asker = el; d.showModal() })(document.getElementById('` + ConfirmID + `'))`
}

// confirmed is the confirm dialog's button: it closes the dialog and
// clicks the element that asked, marked as confirmed.
const confirmed = `((b) => { el.closest('dialog').close(); if (b?.isConnected) { b.dataset.asked = '1'; b.click() } })(el.closest('dialog').asker)`
