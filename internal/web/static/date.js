// sb-date-picker writes its date in the locale's numbers (27/11/2026),
// while tickit writes every absolute date as "27 Nov 2026". This shows a
// picker's date that way in its field, and reads what a person types there
// (27 Nov 2026, 27 November, 27.11.2026, 27/11/26, 2026-11-27) as the ISO
// date the picker understands, before the picker reads it. Also for the
// pickers in a shadow root (the editor's), through the composed events.
const MONTHS = ['jan', 'feb', 'mar', 'apr', 'may', 'jun', 'jul', 'aug', 'sep', 'oct', 'nov', 'dec']
const NAMES = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec']
const ISO = /^(\d{4})-(\d\d)-(\d\d)$/

const iso = (y, m, d) => {
	const t = new Date(Date.UTC(y, m - 1, d))
	if (t.getUTCFullYear() !== y || t.getUTCMonth() !== m - 1 || t.getUTCDate() !== d) return ''
	return t.toISOString().slice(0, 10)
}

export const long = (v) => {
	const m = ISO.exec(v || '')
	return m ? `${+m[3]} ${NAMES[+m[2] - 1]} ${m[1]}` : ''
}

// read is the ISO date of typed text, '' when it is none. Numbers go day,
// month, year; a year of two digits is this century's; no year is this one.
export const read = (s) => {
	s = s.trim().toLowerCase().replace(/,/g, ' ')
	if (ISO.test(s)) return iso(...ISO.exec(s).slice(1).map(Number))
	const year = (y) => (y == null ? new Date().getFullYear() : y.length === 2 ? 2000 + +y : y.length === 4 ? +y : NaN)
	let m = /^(\d{1,2})\.?\s*([a-z]{3,})\.?\s*(\d{2}|\d{4})?$/.exec(s) // 27 Nov 2026
	if (m) {
		const i = MONTHS.indexOf(m[2].slice(0, 3))
		return i < 0 ? '' : iso(year(m[3]), i + 1, +m[1])
	}
	m = /^([a-z]{3,})\.?\s*(\d{1,2})\s+(\d{2}|\d{4})?$/.exec(s) // Nov 27 2026
	if (m) {
		const i = MONTHS.indexOf(m[1].slice(0, 3))
		return i < 0 ? '' : iso(year(m[3]), i + 1, +m[2])
	}
	m = /^(\d{1,2})\s*[./\s-]\s*(\d{1,2})(?:\s*[./\s-]\s*(\d{2}|\d{4}))?\.?$/.exec(s) // 27.11.2026
	return m ? iso(year(m[3]), +m[2], +m[1]) : ''
}

const hostOf = (e) => e.composedPath().find((n) => n.localName === 'sb-date-picker')
const fieldOf = (host) => host?.shadowRoot?.querySelector('input[part~=input]')

// show puts the picker's date into its field as tickit writes it, unless
// the field holds text the picker refused.
const show = (host) => {
	const input = fieldOf(host)
	if (!input || host.hasAttribute('mode') || host.hasAttribute('time') || input.getAttribute('aria-invalid') === 'true') return
	const text = long(host.value)
	if (text && input.value !== text) input.value = text
}
const later = (host) => requestAnimationFrame(() => show(host))

// Typed text becomes the ISO date, and the picker hears it as input first,
// so its bound text is what it reads on change.
const typed = (e) => {
	const input = e.composedPath()[0]
	if (input?.getAttribute?.('part') !== 'input') return
	const host = input.getRootNode().host
	if (host?.localName !== 'sb-date-picker' || host.hasAttribute('mode') || host.hasAttribute('time')) return
	const v = read(input.value)
	if (v && input.value !== v) {
		input.value = v
		input.dispatchEvent(new Event('input', { bubbles: true }))
	}
	later(host)
}

const watch = (root) => {
	root.addEventListener('change', typed, true)
	root.querySelectorAll?.('sb-date-picker').forEach(later)
}

document.addEventListener('focusin', (e) => {
	const host = hostOf(e)
	if (!host) return
	if (host.shadowRoot && !host.shadowRoot.__tkDates) {
		host.shadowRoot.__tkDates = true
		watch(host.shadowRoot)
	}
	show(host)
})
document.addEventListener('focusout', (e) => {
	const host = hostOf(e)
	if (host) later(host)
})
document.addEventListener('sb-change', (e) => {
	const host = hostOf(e)
	if (host) later(host)
})

customElements.whenDefined('sb-date-picker').then(() => {
	const each = () => document.querySelectorAll('sb-date-picker').forEach((h) => {
		if (h.shadowRoot && !h.shadowRoot.__tkDates) {
			h.shadowRoot.__tkDates = true
			watch(h.shadowRoot)
		}
		later(h)
	})
	each()
	// A frame's new value, or a picker a frame brings.
	new MutationObserver((list) => {
		if (list.some((r) => (r.type === 'attributes' && r.target.localName === 'sb-date-picker') || [...r.addedNodes].some((n) => n.nodeType === 1 && (n.localName === 'sb-date-picker' || n.querySelector?.('sb-date-picker'))))) each()
	}).observe(document.body, { subtree: true, childList: true, attributes: true, attributeFilter: ['value'] })
})
