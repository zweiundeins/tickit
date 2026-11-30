package views

// Mentions is the "@" list of a comment box (FR-67.1): typing "@" and a
// name lists the people who match; Down and Up move through them
// (aria-activedescendant, so the typing goes on), Enter puts the one
// highlighted, or the first, into the text and Escape closes the list.
// The issue's comment box and a page's share it. Its fields are ids and
// signal paths of the page, never a person's text.
type Mentions struct {
	List  string // the list's id
	Area  string // the text area's id
	Query string // the signal of the name typed after "@", false while none: "$_is.mq"
	Draft string // the text area's bound signal: "$_is.draft"
}

// Keys is the text area's keydown, before its own keys: true when the
// list took the key.
func (m Mentions) Keys() string {
	return `((opts) => {
	if (` + m.Query + ` === false || !opts.length || evt.ctrlKey || evt.metaKey || evt.altKey || evt.shiftKey || !['ArrowDown', 'ArrowUp', 'Enter'].includes(evt.key)) return false
	evt.preventDefault()
	let i = opts.findIndex((o) => o.getAttribute('aria-selected') === 'true')
	if (evt.key === 'Enter') return ((opts[i] ?? opts[0]).click(), true)
	i = evt.key === 'ArrowDown' ? (i + 1) % opts.length : (i <= 0 ? opts.length : i) - 1
	opts.forEach((o, k) => o.setAttribute('aria-selected', String(k === i)))
	el.setAttribute('aria-activedescendant', opts[i].id)
	opts[i].scrollIntoView({block: 'nearest'})
	return true
})([...document.querySelectorAll('#` + m.List + ` [role=option]')].filter((o) => !o.hidden))`
}

// Escape closes an open list; true when it did.
func (m Mentions) Escape() string {
	return `evt.key === 'Escape' && ` + m.Query + ` !== false && (evt.preventDefault(), ` + m.Query + ` = false, ` + m.Reset() + `, true)`
}

// Reset forgets the highlighted person.
func (m Mentions) Reset() string {
	return `(document.querySelectorAll('#` + m.List + ` [aria-selected=true]').forEach((o) => o.setAttribute('aria-selected', 'false')), document.getElementById('` + m.Area + `')?.removeAttribute('aria-activedescendant'))`
}

// Input is the text area's input: the name typed after "@" before the
// caret, or false.
func (m Mentions) Input() string {
	return m.Reset() + `; (m => ` + m.Query + ` = m ? m[1] : false)(/(?:^|\s)@([^\s@]{0,20})$/.exec(el.value.slice(0, el.selectionStart)))`
}

// Show is an option's data-show: its name holds what was typed.
func (m Mentions) Show() string {
	return m.Query + ` !== false && el.dataset.name.toLowerCase().includes(` + m.Query + `.toLowerCase())`
}

// Shown is the list's data-show.
func (m Mentions) Shown() string { return m.Query + ` !== false` }

// Pick puts the person of option t (an expression) in place of the "@"
// typed before the caret.
func (m Mentions) Pick(t string) string {
	return `((t) => { const c = document.getElementById('` + m.Area + `'), pos = c.selectionStart, before = c.value.slice(0, pos).replace(/@[^\s@]*$/, '@' + t.dataset.name + ' '); ` +
		m.Draft + ` = before + c.value.slice(pos); ` + m.Query + ` = false; ` + m.Reset() + `; c.focus(); setTimeout(() => c.setSelectionRange(before.length, before.length)) })(` + t + `)`
}

// IDs is a function that turns the names of mentions in a text ("@Ada
// Lovelace", as the box shows them) back into the ids the server reads
// ("@s-ada"): the names the list offers or knows, longest first (FR-67.2).
func (m Mentions) IDs() string {
	return `((s) => { const m = new Map(); document.querySelectorAll('#` + m.List + ` [data-id]').forEach((e) => m.has(e.dataset.name) || m.set(e.dataset.name, e.dataset.id)); for (const n of [...m.keys()].sort((a, b) => b.length - a.length)) s = s.split('@' + n).join('@' + m.get(n)); return s })`
}
