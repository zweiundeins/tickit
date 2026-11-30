// A single sb-select that opens its list clears its field to the
// placeholder, so an assigned issue's picker read "Unassigned". This puts
// the value's label back, selected, so typing replaces it and searches
// the typed text alone (FR-17.1).
const shown = new WeakMap() // host: the label its closed field showed

const field = (e) => {
	const host = e.target?.closest?.('sb-select')
	if (!host || host.hasAttribute('multiple')) return null
	const input = host.shadowRoot?.querySelector('input')
	return input ? { host, input } : null
}

const before = (e) => {
	const f = field(e)
	if (f && f.input.getAttribute('aria-expanded') !== 'true') shown.set(f.host, f.input.value)
}

const after = (e) => {
	const f = field(e)
	const label = f && shown.get(f.host)
	if (!label) return
	shown.delete(f.host)
	queueMicrotask(() => {
		const { input } = f
		if (input.getAttribute('aria-expanded') !== 'true' || input.value !== '') return
		input.value = label
		input.select()
	})
}

for (const type of ['click', 'keydown']) {
	document.addEventListener(type, before, true)
	document.addEventListener(type, after)
}
