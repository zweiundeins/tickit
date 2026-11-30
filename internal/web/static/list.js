// The issue list's active filters as chips under its filter bar, each with
// a button that removes it (FR-51): the text, every checked value, every
// person a picker holds and each end of a date range. The chips follow the
// form: they are drawn again after every change, Back and Clear. A removed
// chip hands the focus to the next one, else the previous, else the search.
const form = document.getElementById('list-filter')
const box = document.getElementById('list-chips')
const list = box?.querySelector('ul')

const long = (iso) => {
	const m = /^(\d{4})-(\d\d)-(\d\d)$/.exec(iso || '')
	return m ? `${+m[3]} ${['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'][+m[2] - 1]} ${m[1]}` : iso
}

const changed = (el, type) => el.dispatchEvent(type === 'sb-change' ? new CustomEvent('sb-change', { bubbles: true, detail: { name: el.getAttribute('name'), value: el.value } }) : new Event(type, { bubbles: true }))

// chips are the form's active filters: {key, text, remove}.
const chips = () => {
	const out = []
	const q = form.elements.q
	if (q?.value.trim()) out.push({ key: 'q', text: `Text: “${q.value.trim()}”`, remove: () => { q.value = ''; changed(q, 'input') } })
	for (const sec of form.querySelectorAll('[data-sec]')) {
		const name = sec.dataset.label
		for (const c of sec.querySelectorAll('input[type=checkbox]:checked'))
			out.push({ key: `${sec.dataset.sec}=${c.value}`, text: `${name}: ${c.closest('label')?.textContent.trim() || c.value}`, remove: () => { c.checked = false; changed(c, 'input') } })
		for (const s of sec.querySelectorAll('sb-select[multiple]')) {
			let options = []
			try { options = JSON.parse(s.getAttribute('options') || '[]') } catch {}
			for (const v of [].concat(s.value || []))
				out.push({ key: `${sec.dataset.sec}=${v}`, text: `${name}: ${options.find((o) => o.value === v)?.label || v}`, remove: () => { s.value = [].concat(s.value || []).filter((x) => x !== v); changed(s, 'sb-change') } })
		}
		for (const d of sec.querySelectorAll('sb-date-picker')) {
			if (!d.value) continue
			const end = d.getAttribute('name').endsWith('_from') ? 'from' : 'to'
			out.push({ key: d.getAttribute('name'), text: `${name} ${end} ${long(d.value)}`, remove: () => { d.value = ''; changed(d, 'sb-change') } })
		}
	}
	return out
}

const draw = () => {
	const all = chips()
	const had = list.contains(document.activeElement) ? document.activeElement.closest('.list-chip')?.dataset.key : null
	box.hidden = all.length === 0
	list.replaceChildren(...all.map((c) => {
		const li = document.createElement('li')
		li.className = 'list-chip'
		li.dataset.key = c.key
		const text = document.createElement('span')
		text.textContent = c.text
		const b = document.createElement('button')
		b.type = 'button'
		b.className = 'list-chip__x'
		b.setAttribute('aria-label', `Remove the filter ${c.text}`)
		b.title = 'Remove'
		const icon = box.querySelector('template')?.content.cloneNode(true)
		if (icon) b.append(icon)
		b.addEventListener('click', () => {
			const at = all.indexOf(c)
			c.remove()
			draw()
			const left = list.querySelectorAll('.list-chip__x')
			;(left[at] || left[at - 1] || form.elements.q)?.focus()
		})
		li.append(text, b)
		return li
	}))
	if (had != null) list.querySelector(`[data-key="${CSS.escape(had)}"] button`)?.focus()
}

if (form && box) {
	const later = () => setTimeout(draw)
	for (const type of ['input', 'change', 'sb-change']) form.addEventListener(type, later)
	addEventListener('popstate', later)
	box.querySelector('.list-chips__clear')?.addEventListener('click', () => {
		later()
		form.elements.q?.focus()
	})
	customElements.whenDefined('sb-select').then(later)
	customElements.whenDefined('sb-date-picker').then(later)
	draw()
}
