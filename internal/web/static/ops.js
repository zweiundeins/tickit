// tkOps follows the ops a page sent until the tab's view brings their
// outcome in $_outcomes (internal/views/expr.go). A request that ended
// without one leaves its op to the stream: the server's notice ends it
// (tabs.Notice), and so does the tab view's first frame after the stream
// connected again ($_synced turns true), when the row has no outcome for
// it and none of its requests is in flight. A request still in flight
// then decides once it ends, by opening the stream once more. Never a
// timer.
window.tkOps = (() => {
	const waiting = new Set() // ops sent whose outcome has not come
	const inflight = new Map() // op id to its requests in flight
	const recheck = new Set() // ops a connect found in flight
	let outcomes = {} // $_outcomes, as the last frame handed it
	let syncs = 0 // the tab view's first frames since the page loaded
	// end ends op as a notice would, so its control settles as it does on one.
	const end = (op) => document.dispatchEvent(new CustomEvent('datastar-fetch', {
		detail: {
			type: 'datastar-patch-signals',
			el: document.documentElement,
			argsRaw: { signals: JSON.stringify({ _outcomes: { [op]: { ok: false, msg: 'This did not go through. Try again.', field: '', failed: true } } }) },
		},
	}))
	// reopen opens the stream again, as sse.Reconnect has the page do.
	const reopen = () => {
		const s = document.getElementById('stream')
		if (s) s.replaceWith(s.cloneNode(true))
	}
	// An action answered 401 has no login behind it (DM-14.1): the stream
	// opened again brings the frame that leads to the login page.
	const fetch0 = window.fetch
	window.fetch = async (...args) => {
		const res = await fetch0(...args)
		if (res.status === 401) reopen()
		return res
	}
	return {
		// syncs counts the connects whose tab view came: from the first, an
		// action finds the tab's stream open (browser tests wait for it).
		get syncs() { return syncs },
		// send follows op, whose request is the promise of an @post.
		send(op, request) {
			waiting.add(op)
			inflight.set(op, (inflight.get(op) || 0) + 1)
			return Promise.resolve(request).catch(() => {}).finally(() => {
				const n = inflight.get(op) - 1
				if (n > 0) return void inflight.set(op, n)
				inflight.delete(op)
				if (outcomes[op]) waiting.delete(op)
				if (recheck.delete(op) && waiting.has(op)) reopen()
			})
		},
		// seen runs with every frame of $_outcomes: an op whose outcome came
		// and whose requests ended is done.
		seen(o) {
			outcomes = o
			for (const op of waiting) {
				if (o[op] && !inflight.has(op)) {
					waiting.delete(op)
					recheck.delete(op)
				}
			}
		},
		// synced runs when the stream connected and its tab view's first
		// frame came, with $_outcomes.
		synced(o) {
			syncs++
			outcomes = o
			for (const op of waiting) {
				if (o[op]) {
					waiting.delete(op)
					recheck.delete(op)
				} else if (inflight.has(op)) {
					recheck.add(op)
				} else {
					waiting.delete(op)
					queueMicrotask(() => end(op))
				}
			}
		},
	}
})()

// tkRows keeps the focus and says what left when a row the person removed
// leaves its list (lith's "The focus after a frame"). A list that loses
// rows carries data-rows, and in data-rows-empty the id of what takes the
// focus once it is empty (its add field, else its heading); each row an
// id and data-row, the name the removal names; the control that removes it
// data-removes. When a frame takes that row out, the focus, if the row
// held it, goes to the same control of the next row that has one, else of
// the previous, else to any control of the rows around, else to the
// element of data-rows-empty, and "<name> removed." goes into
// #rows-live, a live region on the page and empty from the start. A dialog
// open then gets its turn: the move waits until it closes.
window.tkRows = (() => {
	let pending = null // the row the person last asked to remove
	const ids = (rows) => rows.filter((r) => r.id).map((r) => r.id)
	document.addEventListener('click', (e) => {
		const b = e.target.closest?.('[data-removes]')
		const row = b?.closest('[data-row]')
		const list = row?.closest('[data-rows]')
		if (!list) return
		const rows = [...list.querySelectorAll('[data-row]')]
		const i = rows.indexOf(row)
		pending = {
			id: row.id, name: row.dataset.row, empty: list.dataset.rowsEmpty,
			control: b.dataset.removes, next: ids(rows.slice(i + 1)), prev: ids(rows.slice(0, i)).reverse(),
		}
	}, true)
	// lost: the focus is nowhere a person can see, as on a control of a
	// dialog that just closed, before the browser moves it to <body>.
	const lost = () => {
		const a = document.activeElement
		return !a || a === document.body || !a.isConnected || !!a.closest('dialog:not([open])')
	}
	const target = (p) => {
		for (const sel of [`[data-removes="${CSS.escape(p.control)}"]:not([disabled])`, 'button:not([disabled]), a[href], select, input']) {
			for (const id of [...p.next, ...p.prev]) {
				const c = document.getElementById(id)?.querySelector(sel)
				if (c) return c
			}
		}
		const e = p.empty && document.getElementById(p.empty)
		if (e && !e.matches('button, a[href], input, select, textarea, [tabindex]')) e.tabIndex = -1
		return e
	}
	const settle = (p) => {
		if (lost()) target(p)?.focus()
		const live = document.getElementById('rows-live')
		if (live) {
			live.textContent = ''
			requestAnimationFrame(() => { live.textContent = p.name + ' removed.' })
		}
	}
	new MutationObserver(() => {
		const p = pending
		if (!p || document.getElementById(p.id)) return
		pending = null
		const dialog = document.activeElement?.closest?.('dialog[open]')
		if (dialog) dialog.addEventListener('close', () => setTimeout(() => settle(p)), { once: true })
		else settle(p)
	}).observe(document.documentElement, { childList: true, subtree: true })
	return { pending: () => pending }
})()
