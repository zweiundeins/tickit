// The editor behind sb-rich-editor, loaded by dynamic import on first use.
// ProseMirror mounts on the light-DOM .pm-mount the server renders with
// data-ignore-morph and data-ignore; the host's attributes bring the writer's
// commits, carets and chips; events take our commits and presence out.
import { EditorState, Plugin, TextSelection } from 'prosemirror-state'
import { EditorView } from 'prosemirror-view'
import { DOMSerializer } from 'prosemirror-model'
import { history } from 'prosemirror-history'
import { gapCursor } from 'prosemirror-gapcursor'
import { dropCursor } from 'prosemirror-dropcursor'
import { tableEditing } from 'prosemirror-tables'
import { schema, limits, ISSUE_KEY, ID, normalizeHref, setLabelHooks, imageSrc, MAX_ALT, COLORS, PANEL_KINDS, STATUS_COLORS, label, statusText, outline, isoDate } from './schema.js'
import { Session, collab, caretPlugin, commentPlugin } from 'lith-coedit'
import { limitsPlugin, limitList } from './limits.js'
import { IssueChipView, MentionView, PageLinkView, TaskItemView, ImageView, IssueListView, TocView, DetailsView } from './nodeviews.js'
import { COMMANDS, rules, keymaps, inTable, inCode, setLanguage, shortcutText, setPanel, panelAround, setColor, colorAt, putStatus, statusAt, putDate, dateAt } from './commands.js'
import { documentCSS } from './styles.js'
import { uploadPlugin, placeholder, placed, removePlaceholder, imageFiles, check, send, opID } from './uploads.js'

const STOPPED = {
	reset: 'This page was reset. Your last changes were not saved.',
	gone: 'This page was removed. Your last changes were not saved.',
	gap: 'This page changed too much while you were away. Copy your text before the editor loads again.',
	diverged: 'The editor lost track of the page. Copy your text, then reload the page.',
	readonly: 'You cannot change this page. Your unsaved text stays here only.',
}
// What a stop says when every change was saved before it.
const STOPPED_SAVED = {
	reset: 'This page was reset. Your changes are saved.',
	gone: 'This page was removed. Your changes are saved.',
	diverged: 'The editor lost track of the page. Your changes are saved; reload the page to keep editing.',
}

let cssAdopted = false
function adoptDocumentCSS() {
	if (cssAdopted) return
	cssAdopted = true
	try {
		const sheet = new CSSStyleSheet()
		sheet.replaceSync(documentCSS)
		document.adoptedStyleSheets = [...document.adoptedStyleSheets, sheet]
	} catch {
		// Without constructable stylesheets: a <style> (style-src allows inline styles).
		const style = document.createElement('style')
		style.textContent = documentCSS
		document.head.append(style)
	}
}

// sizes are the host's limits attribute, a private instance's
// {storedBytes, blocks}, as whole numbers only.
function sizes(raw) {
	const o = parseJSON(raw, {})
	const out = {}
	for (const k of ['storedBytes', 'blocks']) if (Number.isInteger(o?.[k]) && o[k] > 0) out[k] = o[k]
	return out
}

const parseJSON = (s, fallback) => {
	if (typeof s !== 'string' || !s) return fallback
	try {
		return JSON.parse(s)
	} catch {
		return fallback
	}
}

// Labels for toDOM (copy) come from every open editor's chips; a toc
// lists the headings of the editor being copied.
const openEditors = new Set()
let copying = null
setLabelHooks({
	toc: () => (copying ? outline(copying.view.state.doc) : []),
	page: (id) => {
		for (const e of openEditors) if (e.chips.pages?.[id]?.title) return e.chips.pages[id].title
		return ''
	},
	person: (id) => {
		for (const e of openEditors) if (e.chips.people?.[id]?.name) return e.chips.people[id].name
		return ''
	},
})

// The extent of the mark of type around pos (from <= pos <= to), or null.
function markExtent(doc, pos, type) {
	const $pos = doc.resolve(pos)
	if (!$pos.parent.inlineContent) return null
	const spans = []
	let off = $pos.start()
	$pos.parent.forEach((child) => {
		const m = type.isInSet(child.marks), end = off + child.nodeSize
		const last = spans[spans.length - 1]
		if (m && last && last.to === off && last.mark.eq(m)) last.to = end
		else if (m) spans.push({ from: off, to: end, mark: m })
		off = end
	})
	return spans.find((x) => x.from <= pos && pos <= x.to) ?? null
}

// What a pasted text could become: an issue chip or a page link (FR-82.3).
// looksLikeAddress: text the link dialog takes as an address, never as a
// page's title to search.
function looksLikeAddress(text) {
	return /^[a-z][a-z0-9+.-]*:/i.test(text) || /^www\./i.test(text) || (!/\s/.test(text) && /[./@]/.test(text))
}

function pasteTarget(text) {
	if (ISSUE_KEY.test(text)) return { kind: 'chip', key: text }
	let url
	try {
		url = new URL(text)
	} catch {
		return null
	}
	if (url.origin !== location.origin) return null
	const issue = /^\/([A-Z]{2,10}-[1-9][0-9]{0,6})\/?$/.exec(url.pathname)
	if (issue) return { kind: 'chip', key: issue[1] }
	const page = /^\/pages\/([^/]+)\/?$/.exec(url.pathname)
	if (page && ID.test(decodeURIComponent(page[1]))) return { kind: 'page', pageId: decodeURIComponent(page[1]) }
	return null
}

// command is a toolbar control's command by its value: COMMANDS, a text
// colour (color:<name>, color: for none), a panel's kind (panel:<kind>,
// panel: takes it away) or Insert's Panel.
function command(name) {
	if (name.startsWith('color:')) {
		const c = name.slice(6)
		return { run: setColor(c), active: (s) => colorAt(s) === c }
	}
	if (name.startsWith('panel:')) {
		const k = name.slice(6)
		return { run: (s, d) => !!panelAround(s) && setPanel(k)(s, d), active: (s) => !!k && panelAround(s)?.kind === k }
	}
	if (name === 'panel') return { run: (s, d) => !panelAround(s) && setPanel(PANEL_KINDS[0])(s, d) }
	if (name.startsWith('insert:')) return null
	return COMMANDS[name]
}

export function createEditor(opts) {
	const ed = new Editor(opts)
	openEditors.add(ed)
	return ed
}

class Editor {
	// host: the sb-rich-editor; mount: its .pm-mount; doc: the JSON of the
	// child script; read(): the host's props; emit(type, detail); ui: the
	// shadow root.
	constructor({ host, mount, doc, read, emit, ui }) {
		adoptDocumentCSS()
		this.host = host
		this.read = read
		this.emit = emit
		this.ui = ui
		this.p = read()
		this.page = this.p.page
		this.status = ''
		this.raw = { chips: null, images: null }
		this.chips = {}
		this.images = []
		this.uploading = 0
		this.atoms = new Set()
		this.offer = null // {from, to, target}
		this.listViews = new Set()
		this.tocViews = new Set()
		this.tracked = new Map() // id to {from, to}: selections an issue's chip will replace (FR-105)
		this.selSig = ''
		this.ops = new Map() // op id to the notice kind of its failure: commits' refs and uploads

		let start
		try {
			start = schema.nodeFromJSON(doc)
			start.check()
		} catch (e) {
			console.error('sb-rich-editor: the initial document does not fit the schema', e)
			start = schema.topNodeType.createAndFill()
			this.broken = true
		}
		const ctx = (this.ctx = {
			chips: () => this.chips,
			atoms: this.atoms,
			editable: () => this.editable(),
			editAlt: (pos) => this.openAlt(pos),
			lists: this.listViews,
			tocs: this.tocViews,
			list: (key) => this.listRows(key),
			filters: () => this.savedFilters(),
			listsShown: () => !!this.listsRoot(),
			focusList: false,
			focusDetails: false,
		})
		const nodeView = (V) => (node, view, getPos) => new V(node, view, getPos, ctx)
		const state = EditorState.create({
			doc: start,
			plugins: [
				collab({ version: this.p.base }),
				history(),
				rules(),
				...keymaps({ openLink: () => (this.openLink(), true), focusToolbar: () => (this.focusToolbar(), true) }),
				gapCursor(),
				dropCursor(),
				tableEditing(),
				limitsPlugin((hit) => this.limitHit(hit), limitList({ ...limits, ...sizes(this.p.limits) })),
				caretPlugin(),
				commentPlugin(),
				uploadPlugin(),
				new Plugin({ props: { handlePaste: (view, event) => this.paste(event), handleDrop: (view, event, slice, moved) => !moved && this.drop(event) } }),
			],
		})
		this.view = new EditorView(
			{ mount },
			{
				state,
				editable: () => this.editable(),
				attributes: () => ({ role: 'textbox', 'aria-multiline': 'true', 'aria-label': this.read().label || 'Page content', spellcheck: 'true' }),
				nodeViews: {
					issue_chip: nodeView(IssueChipView),
					mention: nodeView(MentionView),
					page_link: nodeView(PageLinkView),
					task_item: nodeView(TaskItemView),
					image: nodeView(ImageView),
					issue_list: nodeView(IssueListView),
					toc: nodeView(TocView),
					details: nodeView(DetailsView),
				},
				handleClick: (view, pos, event) => {
					// Ctrl or Cmd and a click follows a link.
					if (!(event.ctrlKey || event.metaKey)) return false
					const m = markExtent(view.state.doc, pos, schema.marks.link)?.mark
					if (m) window.open(m.attrs.href, '_blank', 'noopener')
					return !!m
				},
				dispatchTransaction: (tr) => this.dispatch(tr),
			},
		)
		// The commit protocol, carets and comment highlights: lith-coedit's
		// Session, with the design system's class names.
		this.session = new Session({
			view: this.view,
			schema,
			read: this.read,
			emit: (type, detail) => this.protocol(type, detail),
			carets: { prefix: 'tk' },
			comments: { className: 'tk-ic', attr: 'data-c' },
		})
		this.wireUI()
		this.sync()
		if (this.broken) this.session.stop('diverged')
	}

	get stopped() {
		return this.session?.stopped ?? null
	}

	get stats() {
		return this.session.stats
	}

	editable() {
		if (this.session) return this.session.editable()
		return !this.p.readonly && this.p.state === 'ok'
	}

	dispatch(tr) {
		if (this.destroyed) return
		const before = this.view.state
		const state = before.apply(tr)
		this.view.updateState(state)
		if (tr.docChanged)
			for (const [id, t] of this.tracked) {
				const from = tr.mapping.map(t.from, 1)
				this.tracked.set(id, { from, to: Math.max(from, tr.mapping.map(t.to, -1)) })
			}
		if (tr.docChanged || tr.selectionSet) this.selectionChanged()
		if (this.offer && tr.docChanged) {
			this.offer.from = tr.mapping.map(this.offer.from, 1)
			this.offer.to = tr.mapping.map(this.offer.to, -1)
			if (this.offer.from >= this.offer.to) this.clearOffer()
		}
		this.session?.transaction(tr)
		if (tr.docChanged && this.tocViews.size && !this.tocFrame)
			this.tocFrame = requestAnimationFrame(() => {
				this.tocFrame = 0
				if (!this.destroyed) for (const v of this.tocViews) v.render()
			})
		this.updateStatus()
		this.updateToolbar()
	}

	// sync reads the host's attributes and applies what changed: the
	// session the protocol's, then tickit's own. The page's frames morph
	// them; a burst of attribute writes arrives as one call.
	sync() {
		if (this.destroyed) return
		const p = (this.p = this.read())
		if (!this.session.sync()) return
		if (p.chips !== this.raw.chips) {
			this.raw.chips = p.chips
			const c = parseJSON(p.chips, {})
			this.chips = c && typeof c === 'object' ? c : {}
			for (const a of this.atoms) a.render()
		}
		if (p.images !== this.raw.images) {
			this.raw.images = p.images
			const l = parseJSON(p.images, [])
			this.images = Array.isArray(l) ? l.filter((i) => i && ID.test(String(i.id ?? ''))) : []
		}
		this.watchLists()
		this.updateStatus()
		this.updateToolbar()
	}

	// protocol is what the session tells: posts go out as the host's
	// events, refusals and stopped states show as notices.
	protocol(type, detail) {
		switch (type) {
			case 'commit':
				this.ops.set(detail.ref, 'rate')
			// falls through
			case 'presence':
			case 'ack':
				return this.emit('sb-' + type, { page: this.page, ...detail })
			case 'throttled':
				return // the server's notice says why (outcomes)
			case 'refused': {
				const message = detail.message || 'This change was not saved.'
				this.notice(message, { kind: 'refusal' })
				return this.emit('sb-refused', { page: this.page, ref: detail.ref, message, dropped: detail.dropped })
			}
			case 'stopped': {
				const { state, unsaved } = detail
				const words = state === 'readonly' && this.p.refusal ? parseJSON(this.p.refusal, null)?.message ?? this.p.refusal : (!unsaved && STOPPED_SAVED[state]) || STOPPED[state] || STOPPED.diverged
				this.notice(words, { kind: 'stopped', action: unsaved || state === 'gap' ? { label: 'Copy my text', run: () => this.copy() } : null })
				this.emit('sb-stopped', { page: this.page, state, unsaved })
				this.updateStatus()
				return this.updateToolbar()
			}
			case 'resumed':
				// The pause's words are over too.
				this.clearNotice('stopped')
				this.clearNotice('refusal')
				this.updateStatus()
				this.updateToolbar()
				return this.emit('sb-resumed', { page: this.page, unsaved: this.session.unsaved() + this.uploading })
		}
	}

	// posted is called by the page when its @post of commit ref settled.
	posted(ref, ok, status) {
		this.session.posted(ref, ok, status)
	}

	updateStatus() {
		if (!this.session) return
		const unsaved = this.session.unsaved() + this.uploading
		const status = unsaved ? 'saving' : 'saved'
		const el = this.ui.getElementById('saved')
		// Stopped, nothing goes out: unconfirmed text is not saved (MP-14.1).
		if (el) el.textContent = this.stopped ? (unsaved ? 'Not saved' : this.stopped === 'readonly' ? 'Saved' : '') : unsaved ? 'Saving…' : 'Saved'
		if (status !== this.status) {
			this.status = status
			if (status === 'saved') this.clearNotice('rate')
			this.emit('sb-status', { page: this.page, status, unsaved })
		}
	}

	limitHit(hit) {
		this.notice(hit.message, { kind: 'limit' })
		this.emit('sb-limit', { page: this.page, ...hit })
	}

	// --- UI in the shadow root -------------------------------------------

	wireUI() {
		const ui = this.ui
		const bar = ui.querySelector('.toolbar')
		const lang = ui.getElementById('lang')
		if (lang && !lang.options.length) for (const l of limits.codeLanguages) lang.append(new Option(l || 'Plain', l))
		const fill = (id, pairs) => {
			const el = ui.getElementById(id)
			if (el && !el.options.length) el.append(...pairs.map(([v, t]) => new Option(t, v)))
		}
		const named = (values) => values.map((v) => [v, label(v)])
		fill('status-color', named(STATUS_COLORS))
		const item = (value, text, role) => {
			const b = document.createElement('button')
			b.type = 'button'
			b.value = value
			b.tabIndex = -1
			b.textContent = text
			if (role) b.setAttribute('role', role), b.setAttribute('aria-checked', 'false')
			else b.className = 'text', b.setAttribute('aria-pressed', 'false')
			return b
		}
		const colors = ui.getElementById('color')
		if (colors && !colors.children.length) colors.append(item('color:', 'Default colour', 'menuitemradio'), ...COLORS.map((c) => item('color:' + c, label(c), 'menuitemradio')))
		const panels = ui.querySelector('.group--panel')
		if (panels && panels.children.length < 2) {
			panels.append(...PANEL_KINDS.map((k) => item('panel:' + k, label(k))))
			const off = item('panel:', 'Remove panel')
			off.removeAttribute('aria-pressed')
			panels.append(off)
		}
		for (const b of ui.querySelectorAll('.toolbar button[data-keys]')) b.title = b.getAttribute('aria-label') + ' (' + shortcutText(b.dataset.keys) + ')'
		const on = (target, type, fn) => {
			target?.addEventListener(type, fn)
			;(this.unwire ??= []).push(() => target?.removeEventListener(type, fn))
		}
		// Clicks on the toolbar keep the editor's selection.
		on(bar, 'mousedown', (e) => e.target.closest('button') && e.preventDefault())
		on(bar, 'click', (e) => {
			const t = e.target.closest('button.trigger')
			if (t) return this.toggleMenu(t)
			const b = e.target.closest('button[value]')
			if (!b || b.disabled) return
			if (b.closest('[role=menu]')) this.closeMenus(false)
			this.command(b.value)
		})
		on(bar, 'keydown', (e) => (e.target.closest('[role=menu]') ? this.menuKeys(e) : this.roving(e)))
		on(bar, 'focusout', (e) => {
			const m = this.openMenu
			if (m && !m.parentElement.contains(e.relatedTarget)) this.closeMenus(false)
		})
		const outside = (e) => this.openMenu && !e.composedPath().includes(this.openMenu.parentElement) && this.closeMenus(false)
		on(document, 'pointerdown', outside)
		const href = ui.getElementById('href')
		on(href, 'input', () => this.searchPages())
		on(href, 'keydown', (e) => this.pageKeys(e))
		// A press on a page keeps the focus in the field; the click picks it.
		on(ui.getElementById('link-pages'), 'mousedown', (e) => e.preventDefault())
		on(ui.getElementById('link-pages'), 'click', (e) => {
			const li = e.target.closest('[role=option]')
			if (li) this.linkPage(li.dataset.id)
		})
		on(lang, 'change', () => {
			setLanguage(lang.value)(this.view.state, this.view.dispatch)
			this.view.focus()
		})
		on(ui.getElementById('status-dialog'), 'submit', (e) => (e.preventDefault(), this.applyStatus(e.submitter?.value)))
		on(ui.getElementById('date-dialog'), 'submit', (e) => (e.preventDefault(), this.applyDate(e.submitter?.value)))
		on(ui.getElementById('link-dialog'), 'submit', (e) => (e.preventDefault(), this.applyLink(e.submitter?.value)))
		on(ui.getElementById('alt-dialog'), 'submit', (e) => (e.preventDefault(), this.applyAlt(e.submitter?.value)))
		on(ui.getElementById('image-dialog'), 'click', (e) => {
			const b = e.target.closest('button')
			if (!b) return
			if (b.value === 'cancel') return this.closeDialogs()
			if (b.value === 'upload') return ui.getElementById('image-file')?.click()
			const img = this.images.find((i) => String(i.id) === b.value)
			if (img) this.insertImage(img.id, img.alt ?? '')
			this.closeDialogs()
		})
		const file = ui.getElementById('image-file')
		on(file, 'change', () => {
			const files = [...(file.files ?? [])]
			file.value = ''
			this.closeDialogs()
			if (files.length) this.uploadFiles(files)
		})
		for (const d of ui.querySelectorAll('.dialog')) on(d, 'keydown', (e) => e.key === 'Escape' && (e.preventDefault(), this.closeDialogs()))
		on(ui.getElementById('notice-act'), 'click', () => this.noticeAction?.())
		on(ui.getElementById('notice-close'), 'click', () => this.clearNotice())
		this.updateToolbar()
	}

	command(name) {
		if (!this.editable()) return
		if (name === 'link') return this.openLink()
		if (name === 'status') return this.openStatus()
		if (name === 'date') return this.openDate()
		if (name === 'details') this.ctx.focusDetails = true
		if (name === 'image') return this.openImages()
		if (name.startsWith('insert:')) return this.askPage(name.slice(7))
		const c = command(name)
		if (!c) return
		c.run(this.view.state, this.view.dispatch, this.view)
		this.view.focus()
	}

	// askPage hands an insert the page provides to it (sb-insert); the page
	// calls insertChip, insertMention, insertPageLink or insertIssueList.
	askPage(kind) {
		if (!this.hostInserts().includes(kind)) return
		this.emit('sb-insert', { page: this.page, kind })
	}

	hostInserts() {
		return String(this.read().inserts ?? '').split(/\s+/).filter(Boolean)
	}

	// The controls the toolbar's keys move between: visible and enabled,
	// since focus() on a disabled one does nothing and the keys stuck there.
	// A menu's items are not among them: Up and Down move through those.
	toolbarItems() {
		return [...this.ui.querySelectorAll('.toolbar button, .toolbar select')].filter((b) => !b.closest('[hidden]') && !b.closest('[role=menu]') && !b.disabled)
	}

	// --- Menus of the toolbar (More headings, Text colour, Insert) ----------

	toggleMenu(trigger, focus = 'first') {
		const m = this.ui.getElementById(trigger.getAttribute('aria-controls'))
		if (!m) return
		if (this.openMenu === m) return this.closeMenus(true)
		this.closeMenus(false)
		this.closeDialogs(false)
		this.syncToolbar()
		m.hidden = false
		trigger.setAttribute('aria-expanded', 'true')
		this.openMenu = m
		this.popover(true)
		// The menu stays inside the editor's width.
		m.classList.remove('menu--end')
		if (m.getBoundingClientRect().right > this.host.getBoundingClientRect().right) m.classList.add('menu--end')
		const items = this.menuItems(m)
		const at = focus === 'last' ? items[items.length - 1] : items.find((b) => b.getAttribute('aria-checked') === 'true') ?? items[0]
		at?.focus()
	}

	closeMenus(focusTrigger) {
		const m = this.openMenu
		if (!m) return
		m.hidden = true
		this.openMenu = null
		const t = this.ui.querySelector(`[aria-controls="${m.id}"]`)
		t?.setAttribute('aria-expanded', 'false')
		if (focusTrigger) t?.focus()
		this.popover(false)
	}

	menuItems(m) {
		return [...m.querySelectorAll('button')].filter((b) => !b.hidden && !b.disabled)
	}

	// The ARIA menu pattern: Up and Down move and wrap, Home and End, Escape
	// back to the button, Tab leaves; Enter and Space click.
	menuKeys(e) {
		const m = e.target.closest('[role=menu]')
		const items = this.menuItems(m)
		const i = items.indexOf(e.target)
		let next = null
		if (e.key === 'ArrowDown') next = items[(i + 1) % items.length]
		else if (e.key === 'ArrowUp') next = items[(i - 1 + items.length) % items.length]
		else if (e.key === 'Home') next = items[0]
		else if (e.key === 'End') next = items[items.length - 1]
		else if (e.key === 'Escape' || e.key === 'ArrowLeft' || e.key === 'ArrowRight') return (e.preventDefault(), this.closeMenus(true))
		else if (e.key === 'Tab') return this.closeMenus(false)
		else if (e.key === 'Enter' || e.key === ' ') return (e.preventDefault(), e.target.click())
		if (!next) return
		e.preventDefault()
		next.focus()
	}

	// popover says an editor popover or menu is open: the page's bar under a
	// selection (sb-select) hides meanwhile and comes back after.
	popover(open) {
		this.popoverOpen = open
		this.selSig = ''
		if (open) this.emit('sb-select', { page: this.page, empty: true, text: '', top: 0, left: 0, bottom: 0 })
		else this.selectionChanged()
	}

	// The ARIA toolbar pattern: one tab stop, arrows move between controls.
	roving(e) {
		const items = this.toolbarItems()
		const i = items.indexOf(e.target)
		if (i < 0) return
		let next = null
		if (e.key === 'ArrowRight') next = items[(i + 1) % items.length]
		else if (e.key === 'ArrowLeft') next = items[(i - 1 + items.length) % items.length]
		else if (e.key === 'Home') next = items[0]
		else if (e.key === 'End') next = items[items.length - 1]
		else if (e.key === 'Escape') return (e.preventDefault(), this.view.focus())
		else if (e.target.classList.contains('trigger') && (e.key === 'ArrowDown' || e.key === 'ArrowUp')) return (e.preventDefault(), this.toggleMenu(e.target, e.key === 'ArrowUp' ? 'last' : 'first'))
		if (!next || (e.target.tagName === 'SELECT' && (e.key === 'Home' || e.key === 'End'))) return
		e.preventDefault()
		for (const b of items) b.tabIndex = b === next ? 0 : -1
		next.focus()
	}

	focusToolbar() {
		// A hidden tab may not have run its animation frames: bring the
		// controls' state up to date before the keys move between them.
		if (this.toolbarFrame) {
			cancelAnimationFrame(this.toolbarFrame)
			this.toolbarFrame = 0
			this.syncToolbar()
		}
		const items = this.toolbarItems()
		;(items.find((b) => b.tabIndex === 0) ?? items[0])?.focus()
	}

	updateToolbar() {
		if (this.toolbarFrame) return
		this.toolbarFrame = requestAnimationFrame(() => {
			this.toolbarFrame = 0
			this.syncToolbar()
		})
	}

	// syncToolbar shows the selection's state in the toolbar's controls.
	syncToolbar() {
		if (this.destroyed) return
		const state = this.view.state
		const editable = this.editable()
		const inserts = this.hostInserts()
		for (const b of this.ui.querySelectorAll('.toolbar [data-host]')) b.hidden = !inserts.includes(b.dataset.host)
		const sep = this.ui.querySelector('.toolbar [data-host-sep]')
		if (sep) sep.hidden = !inserts.length
		for (const b of this.ui.querySelectorAll('.toolbar button[value]')) {
			const c = command(b.value)
			const on = !!c?.active?.(state)
			if (b.hasAttribute('aria-pressed')) b.setAttribute('aria-pressed', on ? 'true' : 'false')
			if (b.hasAttribute('aria-checked')) b.setAttribute('aria-checked', on ? 'true' : 'false')
			const can = editable && (!c || c.run(state, undefined, this.view))
			b.disabled = !can
		}
		for (const t of this.ui.querySelectorAll('.toolbar button.trigger')) t.disabled = !editable || !this.menuItems(this.ui.getElementById(t.getAttribute('aria-controls'))).length
		const table = this.ui.querySelector('.group--table')
		if (table) table.hidden = !inTable(state)
		const panelGroup = this.ui.querySelector('.group--panel')
		if (panelGroup) panelGroup.hidden = !panelAround(state)
		const code = this.ui.querySelector('.group--code')
		if (code) code.hidden = !inCode(state)
		const lang = this.ui.getElementById('lang')
		if (lang && inCode(state)) {
			lang.value = state.selection.$from.parent.attrs.language
			lang.disabled = !editable
		}
		// Keep one tab stop on a visible, enabled control.
		const items = [...this.ui.querySelectorAll('.toolbar button, .toolbar select')]
		const usable = this.toolbarItems()
		if (!usable.some((b) => b.tabIndex === 0)) for (const b of items) b.tabIndex = b === usable[0] ? 0 : -1
	}

	// --- Notices: refusals, limits, offers and stopped states --------------

	notice(text, { kind = 'info', action = null } = {}) {
		this.noticeKind = kind
		this.noticeAction = action?.run ?? null
		const t = this.ui.getElementById('notice-text')
		const act = this.ui.getElementById('notice-act')
		const close = this.ui.getElementById('notice-close')
		const box = this.ui.getElementById('notice')
		if (!t) return
		t.textContent = text
		act.hidden = !action
		act.textContent = action?.label ?? ''
		close.hidden = kind === 'stopped'
		close.textContent = action?.dismiss ?? 'Dismiss'
		box.dataset.kind = kind
		box.hidden = false
	}

	clearNotice(kind) {
		if (kind && this.noticeKind !== kind) return
		const box = this.ui.getElementById('notice')
		if (!box || this.noticeKind === 'stopped' && kind !== 'stopped') return
		box.hidden = true
		this.noticeKind = null
		this.noticeAction = null
		this.offer = null
	}

	// --- Paste: supported formatting only, and chip or page-link offers ----

	paste(event) {
		const files = imageFiles(event.clipboardData)
		if (files.length && this.editable()) return this.uploadFiles(files)
		const text = event.clipboardData?.getData('text/plain')?.trim()
		const html = event.clipboardData?.getData('text/html')
		if (!text || (html && html.replace(/<[^>]*>/g, '').trim() !== text)) return false
		const target = pasteTarget(text)
		if (!target || !this.editable() || inCode(this.view.state)) return false
		const { from } = this.view.state.selection
		this.view.dispatch(this.view.state.tr.insertText(text).scrollIntoView())
		this.offer = { from, to: from + text.length, text, target }
		const what = target.kind === 'chip' ? `Turn ${target.key} into an issue chip?` : 'Turn this address into a page link?'
		this.notice(what, { kind: 'offer', action: { label: target.kind === 'chip' ? 'Make a chip' : 'Make a page link', dismiss: 'Keep the text', run: () => this.takeOffer() } })
		this.emit('sb-paste-offer', { page: this.page, kind: target.kind })
		return true
	}

	takeOffer() {
		const o = this.offer
		this.clearNotice()
		if (!o || !this.editable()) return
		const { doc } = this.view.state
		if (doc.textBetween(o.from, o.to) !== o.text) return
		const node = o.target.kind === 'chip' ? schema.nodes.issue_chip.create({ key: o.target.key }) : schema.nodes.page_link.create({ pageId: o.target.pageId })
		this.view.dispatch(this.view.state.tr.replaceWith(o.from, o.to, node))
		this.view.focus()
	}

	// --- Link dialog (Mod-K): http, https and mailto only (DM-06.2) --------

	openLink() {
		if (!this.editable()) return
		const { state } = this.view
		const { from, to, empty } = state.selection
		const ext = markExtent(state.doc, from, schema.marks.link)
		this.linkRange = empty ? ext ?? { from, to } : { from, to }
		const d = this.ui.getElementById('link-dialog')
		this.showDialog(d)
		const input = d.elements.href
		const pages = !!this.read().pages
		this.ui.getElementById('href-label').textContent = pages ? 'Link address, or search pages by title' : 'Link address'
		input.placeholder = pages ? 'https:// or a page title' : 'https://'
		if (pages) input.setAttribute('role', 'combobox')
		else input.removeAttribute('role')
		input.inputMode = pages ? 'text' : 'url'
		input.value = ext?.mark.attrs.href ?? ''
		d.querySelector('[value=unlink]').hidden = !ext && !state.doc.rangeHasMark(from, to, schema.marks.link)
		this.ui.getElementById('link-error').textContent = ''
		this.showPages([])
		input.focus()
		input.select()
	}

	// --- The link dialog's page search (FR-103.1): typing that is no
	// address searches pages by title at the host's pages URL; Up and Down
	// move through them, Enter or a click links the one chosen. ----------

	searchPages() {
		const url = this.read().pages
		const text = this.ui.getElementById('href').value.trim()
		clearTimeout(this.pageTimer)
		const n = (this.pageSearch = (this.pageSearch ?? 0) + 1)
		if (!url || text.length < 2 || looksLikeAddress(text)) return this.showPages([])
		this.pageTimer = setTimeout(async () => {
			let list = []
			try {
				const res = await fetch(url + (url.includes('?') ? '&' : '?') + 'q=' + encodeURIComponent(text), { credentials: 'same-origin', headers: { Accept: 'application/json' } })
				if (res.ok) list = await res.json()
			} catch {}
			if (n === this.pageSearch && !this.ui.getElementById('link-dialog').hidden) this.showPages(Array.isArray(list) ? list : [], text)
		}, 200)
	}

	showPages(list, text = '') {
		const ul = this.ui.getElementById('link-pages')
		const input = this.ui.getElementById('href')
		const found = this.ui.getElementById('link-found')
		if (!ul || !input) return
		this.pages = list
		ul.replaceChildren(
			...list.map((p, i) => {
				const li = document.createElement('li')
				li.id = 'link-page-' + i
				li.setAttribute('role', 'option')
				li.dataset.id = p.id
				const label = document.createElement('span')
				label.textContent = p.label
				li.append(label)
				if (p.meta) {
					const meta = document.createElement('span')
					meta.className = 'meta'
					meta.textContent = p.meta
					li.append(meta)
				}
				return li
			}),
		)
		ul.hidden = !list.length
		input.setAttribute('aria-expanded', list.length ? 'true' : 'false')
		if (found) found.textContent = !text ? '' : list.length ? `${list.length} ${list.length === 1 ? 'page' : 'pages'}. Up and Down choose, Enter links.` : 'No page has that title.'
		this.activePage(list.length ? 0 : -1)
	}

	activePage(i) {
		const items = [...this.ui.querySelectorAll('#link-pages [role=option]')]
		const input = this.ui.getElementById('href')
		this.pageIndex = i
		items.forEach((li, j) => li.setAttribute('aria-selected', j === i ? 'true' : 'false'))
		if (i >= 0 && items[i]) {
			input.setAttribute('aria-activedescendant', items[i].id)
			items[i].scrollIntoView({ block: 'nearest' })
		} else input.removeAttribute('aria-activedescendant')
	}

	pageKeys(e) {
		const n = this.pages?.length ?? 0
		if (!n || !['ArrowDown', 'ArrowUp'].includes(e.key)) return
		e.preventDefault()
		const i = this.pageIndex ?? -1
		this.activePage(e.key === 'ArrowDown' ? (i + 1) % n : (i - 1 + n) % n)
	}

	// linkPage links the page with id: a page link at an empty selection,
	// which shows the page's title as it changes; selected text becomes a
	// link to the page's address, which follows a rename too.
	linkPage(id) {
		const r = this.linkRange
		if (!r || !ID.test(String(id))) return
		const { state } = this.view
		if (r.from === r.to) {
			this.view.dispatch(state.tr.insert(r.from, schema.nodes.page_link.create({ pageId: id })).scrollIntoView())
		} else {
			const link = schema.marks.link
			const mark = link.create({ href: location.origin + '/pages/' + encodeURIComponent(id) })
			this.view.dispatch(state.tr.removeMark(r.from, r.to, link).addMark(r.from, r.to, mark).scrollIntoView())
		}
		this.showPages([])
		this.closeDialogs()
	}

	applyLink(action) {
		const d = this.ui.getElementById('link-dialog')
		const r = this.linkRange
		if (action === 'cancel' || !r) return this.closeDialogs()
		const chosen = this.pages?.[this.pageIndex ?? -1]
		if (action === 'apply' && chosen) return this.linkPage(chosen.id)
		const { state } = this.view
		const link = schema.marks.link
		if (action === 'unlink') {
			const ext = r.from === r.to ? markExtent(state.doc, r.from, link) : r
			if (ext) this.view.dispatch(state.tr.removeMark(ext.from, ext.to, link))
			return this.closeDialogs()
		}
		let raw = d.elements.href.value.trim()
		if (raw && !/^[a-z][a-z0-9+.-]*:/i.test(raw)) raw = (raw.includes('@') && !raw.includes('/') ? 'mailto:' : 'https://') + raw
		const href = normalizeHref(raw)
		if (!href) {
			this.ui.getElementById('link-error').textContent = 'Links start with http://, https:// or mailto:.'
			d.elements.href.focus()
			return
		}
		const mark = link.create({ href })
		const tr = state.tr
		if (r.from === r.to) {
			tr.insert(r.from, schema.text(raw.replace(/^mailto:/, ''), [mark]))
		} else {
			tr.removeMark(r.from, r.to, link).addMark(r.from, r.to, mark)
		}
		this.view.dispatch(tr.scrollIntoView())
		this.closeDialogs()
	}

	// --- Status lozenges: a short text in a colour ---------------------------

	openStatus() {
		if (!this.editable()) return
		const at = statusAt(this.view.state)
		const d = this.ui.getElementById('status-dialog')
		this.statusPos = at?.pos ?? null
		this.showDialog(d)
		d.elements.text.value = at?.node.attrs.text ?? ''
		d.elements.color.value = at?.node.attrs.color ?? STATUS_COLORS[0]
		d.querySelector('[value=remove]').hidden = !at
		this.ui.getElementById('status-error').textContent = ''
		d.elements.text.focus()
		d.elements.text.select()
	}

	applyStatus(action) {
		const d = this.ui.getElementById('status-dialog')
		if (action === 'cancel') return this.closeDialogs()
		const { state } = this.view
		const at = statusAt(state)
		if (action === 'remove') {
			if (at) this.view.dispatch(state.tr.delete(at.pos, at.pos + at.node.nodeSize))
			return this.closeDialogs()
		}
		const text = statusText(d.elements.text.value)
		if (!text) {
			this.ui.getElementById('status-error').textContent = 'A status needs a text.'
			d.elements.text.focus()
			return
		}
		const color = STATUS_COLORS.includes(d.elements.color.value) ? d.elements.color.value : STATUS_COLORS[0]
		putStatus(text, color)(state, this.view.dispatch)
		this.closeDialogs()
	}

	// --- Dates: a day from the date picker ---------------------------------

	// dateField is Starbase's sb-date-picker when the page loaded it, else
	// the browser's date input.
	dateField() {
		const pick = this.ui.getElementById('date-pick'), input = this.ui.getElementById('date-input')
		const starbase = !!customElements.get('sb-date-picker')
		pick.hidden = !starbase
		input.hidden = starbase
		input.previousElementSibling.hidden = starbase
		return starbase ? pick : input
	}

	openDate() {
		if (!this.editable()) return
		const at = dateAt(this.view.state)
		const d = this.ui.getElementById('date-dialog')
		this.showDialog(d)
		const field = this.dateField()
		field.value = at?.node.attrs.date ?? new Date().toISOString().slice(0, 10)
		d.querySelector('[value=remove]').hidden = !at
		this.ui.getElementById('date-error').textContent = ''
		requestAnimationFrame(() => field.focus())
	}

	applyDate(action) {
		if (action === 'cancel') return this.closeDialogs()
		const { state } = this.view
		const at = dateAt(state)
		if (action === 'remove') {
			if (at) this.view.dispatch(state.tr.delete(at.pos, at.pos + at.node.nodeSize))
			return this.closeDialogs()
		}
		const date = isoDate(this.dateField().value)
		if (!date) {
			this.ui.getElementById('date-error').textContent = 'Pick a day.'
			return
		}
		putDate(date)(state, this.view.dispatch)
		this.closeDialogs()
	}

	// --- Images (FR-84): from the page's library, alt text editable --------

	openImages() {
		const upload = !!this.read().upload
		if (!this.images.length && !upload) {
			// The page may offer its own picker and call host.insertImage().
			const handled = !this.host.dispatchEvent(new CustomEvent('sb-insert-image', { bubbles: true, composed: true, cancelable: true, detail: { page: this.page } }))
			if (!handled) this.notice('No image library on this page.', { kind: 'info' })
			return
		}
		const d = this.ui.getElementById('image-dialog')
		const list = d.querySelector('.images')
		list.replaceChildren(
			...this.images.map((i) => {
				const b = document.createElement('button')
				b.type = 'button'
				b.value = String(i.id)
				const img = document.createElement('img')
				img.src = imageSrc(String(i.id))
				img.alt = ''
				img.loading = 'lazy'
				const span = document.createElement('span')
				span.textContent = i.title || i.alt || String(i.id)
				if (i.alt) b.title = i.alt
				b.append(img, span)
				return b
			}),
		)
		d.querySelector('[value=upload]').hidden = !upload
		this.showDialog(d)
		;(list.querySelector('button') ?? d.querySelector('.actions button:not([hidden])'))?.focus()
	}

	// --- Uploads (FR-85): pasted, dropped or chosen image files ------------

	drop(event) {
		const files = imageFiles(event.dataTransfer)
		if (!files.length) return false
		event.preventDefault()
		if (!this.editable()) return true
		const at = this.view.posAtCoords({ left: event.clientX, top: event.clientY })
		return this.uploadFiles(files, at ? at.pos : undefined)
	}

	// uploadFiles sends each file and puts its image where pos was (the
	// selection by default) once the server stored it.
	uploadFiles(files, pos = this.view.state.selection.from) {
		const { upload, tab } = this.read()
		if (!this.editable()) return false
		if (!upload) {
			this.notice('Images cannot be uploaded here.', { kind: 'info' })
			return true
		}
		if (!tab) {
			this.notice('This tab is not connected. Reload the page.', { kind: 'refusal' })
			return true
		}
		for (const file of files) {
			const why = check(file)
			if (why) {
				this.notice(why, { kind: 'refusal' })
				continue
			}
			const id = {}
			const dom = placeholder(this.view, id, pos)
			this.uploading++
			this.updateStatus()
			const progress = (f) => (dom.textContent = f < 1 ? `Uploading image… ${Math.round(f * 100)}%` : 'Converting image…')
			const op = opID()
			this.ops.set(op, 'refusal')
			send(upload, tab, file, progress, op).then(
				(r) => this.uploaded(id, r),
				(e) => this.uploadFailed(id, e.message),
			)
		}
		return true
	}

	uploaded(id, r) {
		this.uploading--
		if (this.destroyed) return
		const pos = placed(this.view.state, id)
		const tr = removePlaceholder(this.view.state.tr, id)
		if (pos != null && this.editable() && ID.test(r.id)) {
			tr.replaceRangeWith(pos, pos, schema.nodes.image.create({ imageId: r.id, src: imageSrc(r.id), alt: '' }))
		} else this.notice('The image was uploaded, but the editor stopped before it went into the page.', { kind: 'refusal' })
		this.view.dispatch(tr)
		this.updateStatus()
		this.emit('sb-uploaded', { page: this.page, id: r.id, width: r.width, height: r.height })
	}

	// uploadFailed takes the placeholder out; a message is the editor's own
	// (the upload did not reach the server), else the server's notice on the
	// tab's stream says why (outcomes).
	uploadFailed(id, message) {
		this.uploading--
		if (this.destroyed) return
		this.view.dispatch(removePlaceholder(this.view.state.tr, id))
		if (message) this.notice(message, { kind: 'refusal' })
		this.updateStatus()
	}

	// outcomes is the tab's $_outcomes, which the page hands over at every
	// change: an op of this editor (a commit's ref, an upload) that failed
	// shows its words, which the server sent on the stream, once.
	outcomes(map) {
		if (!map || typeof map !== 'object') return
		for (const [op, o] of Object.entries(map)) {
			const kind = this.ops.get(op)
			if (!kind || !o || !o.msg || !(o.failed || o.ok === false)) continue
			this.ops.delete(op)
			this.notice(String(o.msg), { kind })
		}
		while (this.ops.size > 200) this.ops.delete(this.ops.keys().next().value)
	}

	insertImage(imageId, alt = '') {
		if (!this.editable() || !ID.test(String(imageId))) return false
		const node = schema.nodes.image.create({ imageId: String(imageId), src: imageSrc(String(imageId)), alt: String(alt).slice(0, MAX_ALT) })
		this.view.dispatch(this.view.state.tr.replaceSelectionWith(node).scrollIntoView())
		this.view.focus()
		return true
	}

	openAlt(pos) {
		const node = this.view.state.doc.nodeAt(pos)
		if (!node || node.type !== schema.nodes.image) return
		this.altPos = pos
		const d = this.ui.getElementById('alt-dialog')
		this.showDialog(d)
		d.elements.alt.value = node.attrs.alt
		d.elements.alt.focus()
	}

	applyAlt(action) {
		const pos = this.altPos
		const d = this.ui.getElementById('alt-dialog')
		if (action !== 'cancel' && pos != null) {
			const node = this.view.state.doc.nodeAt(pos)
			if (node?.type === schema.nodes.image) this.view.dispatch(this.view.state.tr.setNodeAttribute(pos, 'alt', d.elements.alt.value.slice(0, MAX_ALT)))
		}
		this.closeDialogs()
	}

	showDialog(d) {
		this.closeMenus(false)
		this.closeDialogs(false)
		d.hidden = false
		this.popover(true)
	}

	closeDialogs(focus = true) {
		let open = false
		for (const d of this.ui.querySelectorAll('.dialog')) (open ||= !d.hidden), (d.hidden = true)
		if (focus) this.view.focus()
		if (open) this.popover(false)
	}

	// --- Host API ---------------------------------------------------------

	insertNode(type, attrs) {
		return this.session.insertNode(type, attrs)
	}


	// --- Issue lists (FR-104): rows from the page's lists element ---------

	// listsRoot is the element the page's lists view patches with every
	// issue list's rows ([data-list] by key) and the saved filters
	// ([data-filters] > [data-id]); the host's lists attribute names it.
	listsRoot() {
		const id = this.p.lists
		return (id && document.getElementById(id)) || null
	}

	watchLists() {
		const root = this.listsRoot()
		if (!root || root === this.listsObserved) return
		this.listsObserver?.disconnect()
		this.listsObserved = root
		this.listsObserver = new MutationObserver(() => {
			if (this.listsFrame) return
			this.listsFrame = requestAnimationFrame(() => {
				this.listsFrame = 0
				this.filtersCache = null
				for (const v of this.listViews) v.render()
			})
		})
		this.listsObserver.observe(root, { childList: true, subtree: true, characterData: true, attributes: true })
		this.filtersCache = null
		for (const v of this.listViews) v.render()
	}

	listRows(key) {
		const root = this.listsRoot()
		if (!root) return null
		for (const e of root.querySelectorAll(':scope > [data-list]')) if (e.getAttribute('data-list') === key) return e
		return null
	}

	savedFilters() {
		if (this.filtersCache) return this.filtersCache
		const root = this.listsRoot()
		const list = root ? [...root.querySelectorAll(':scope > [data-filters] > [data-id]')].map((e) => ({ id: e.getAttribute('data-id'), name: e.textContent.trim() })) : []
		return (this.filtersCache = list)
	}

	insertIssueList(attrs = {}) {
		this.ctx.focusList = true
		const ok = this.insertNode('issue_list', attrs)
		if (!ok) this.ctx.focusList = false
		return ok
	}

	// --- Create an issue from the selection (FR-105) -----------------------

	// selectionText is the selected text as an issue's summary: chips by
	// key, whitespace folded.
	selectionText() {
		const { from, to } = this.view.state.selection
		return this.view.state.doc.textBetween(from, to, ' ', (n) => (n.type.name === 'issue_chip' ? n.attrs.key : n.type.name === 'mention' ? '@' + n.attrs.label : ' ')).replace(/\s+/g, ' ').trim()
	}

	// selectionChanged tells the page where a selection of text is, at most
	// once a frame: sb-select {page, empty, text, top, left, bottom}.
	selectionChanged() {
		if (this.selFrame || this.popoverOpen) return
		this.selFrame = requestAnimationFrame(() => {
			this.selFrame = 0
			if (this.destroyed) return
			const sel = this.view.state.selection
			const text = sel.empty || !(sel instanceof TextSelection) || !this.editable() ? '' : this.selectionText()
			let detail = { page: this.page, empty: true, text: '', top: 0, left: 0, bottom: 0 }
			if (text) {
				const a = this.view.coordsAtPos(sel.from), b = this.view.coordsAtPos(sel.to)
				detail = { page: this.page, empty: false, text, top: Math.min(a.top, b.top), left: a.left, bottom: Math.max(a.bottom, b.bottom) }
			}
			const sig = detail.empty ? '' : `${sel.from}:${sel.to}:${detail.top}:${detail.left}`
			if (sig === this.selSig) return
			this.selSig = sig
			this.emit('sb-select', detail)
		})
	}

	// track keeps the selection under id, mapped through every change, for
	// chipTracked.
	track(id) {
		const { from, to, empty } = this.view.state.selection
		if (empty || !id) return false
		if (this.tracked.size >= 20) this.tracked.delete(this.tracked.keys().next().value)
		this.tracked.set(String(id), { from, to })
		return true
	}

	// chipTracked replaces the selection kept under id with key's chip, as
	// a commit of this editor: wherever the selection went meanwhile.
	chipTracked(id, key) {
		const t = this.tracked.get(String(id))
		this.tracked.delete(String(id))
		if (!t || !this.editable() || !ISSUE_KEY.test(String(key))) return false
		const chip = schema.nodes.issue_chip.create({ key: String(key) })
		const { doc } = this.view.state
		const $from = doc.resolve(t.from)
		if (!$from.parent.inlineContent) return false
		this.view.dispatch(this.view.state.tr.replaceWith(t.from, t.from === t.to ? t.from : t.to, chip))
		return true
	}

	html() {
		const div = document.createElement('div')
		copying = this
		try {
			div.append(DOMSerializer.fromSchema(schema).serializeFragment(this.view.state.doc.content))
		} finally {
			copying = null
		}
		return div.innerHTML
	}

	// commentRange is the selection as an inline comment's range (FR-91).
	commentRange() {
		return this.session.commentRange()
	}

	text() {
		return this.view.state.doc.textBetween(0, this.view.state.doc.content.size, '\n\n', (n) => (n.type === schema.nodes.hard_break ? '\n' : n.type.name === 'issue_chip' ? n.attrs.key : ''))
	}

	// copy puts the editor's content on the clipboard (MP-13.1).
	async copy() {
		const html = this.html(), text = this.text()
		let ok = false
		try {
			if (typeof ClipboardItem !== 'undefined' && navigator.clipboard?.write) {
				await navigator.clipboard.write([new ClipboardItem({ 'text/html': new Blob([html], { type: 'text/html' }), 'text/plain': new Blob([text], { type: 'text/plain' }) })])
				ok = true
			}
		} catch {}
		if (!ok)
			try {
				await navigator.clipboard.writeText(text)
				ok = true
			} catch {}
		if (!ok) {
			// Last resort: select everything so Ctrl+C copies it.
			this.view.dispatch(this.view.state.tr.setSelection(TextSelection.create(this.view.state.doc, 0, this.view.state.doc.content.size)))
			this.view.focus()
		}
		const t = this.ui.getElementById('notice-act')
		if (t) t.textContent = ok ? 'Copied' : 'Press Ctrl+C to copy'
		this.emit('sb-copied', { page: this.page, ok })
		return ok
	}

	destroy() {
		this.destroyed = true
		openEditors.delete(this)
		this.session.destroy()
		cancelAnimationFrame(this.toolbarFrame)
		cancelAnimationFrame(this.selFrame)
		cancelAnimationFrame(this.listsFrame)
		cancelAnimationFrame(this.tocFrame)
		this.listsObserver?.disconnect()
		for (const f of this.unwire ?? []) f()
		this.view.destroy()
	}

	// rewire moves the listeners to a new shadow root's controls (a re-attach).
	rewire(ui) {
		for (const f of this.unwire ?? []) f()
		this.unwire = []
		this.ui = ui
		this.wireUI()
	}
}

