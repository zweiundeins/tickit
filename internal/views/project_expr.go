package views

// The expressions of the projects page and of a project's settings. Each
// reads the project's key from the page (data-project) and ids from its
// element: no person's value goes into an expression (NFR-13).

const settingsProject = `el.closest('.tk-settings').dataset.project`

var (
	// The create dialog (FR-02): the key in capitals as typed, a refusal
	// beside its field.
	upperKey = `$_np.keyed = true, $_np.key = $_np.key.toUpperCase().replace(/[^A-Z]/g, '').slice(0, 6)`
	// suggestKey proposes a key from the name until the person types one
	// (US-03): the initials of two words or more, else the first three
	// letters.
	suggestKey           = `$_np.keyed || ($_np.key = ((w) => ((k) => k.length > 1 ? k : '')((w.length > 1 ? w.map((x) => x[0]).join('') : (w[0] || '').slice(0, 3)).toUpperCase().slice(0, 4)))(el.value.normalize('NFD').replace(/[^A-Za-z ]/g, ' ').trim().split(/ +/).filter(Boolean)))`
	createProjectSubmit  = `$_np.err.name = ''; $_np.err.key = ''; $_np.err.description = ''; $_np.err.any = ''; ` + Act("_np.op", "/cmd/projects/create", "name: $_np.name, key: $_np.key, description: $_np.description")
	createProjectSettled = Settle("_np.op", "o.ok || (o.field === 'key' ? ($_np.err.key = o.msg) : o.field === 'name' ? ($_np.err.name = o.msg) : o.field === 'description' ? ($_np.err.description = o.msg) : ($_np.err.any = o.msg))")
	createProjectFailed  = `evt.detail.el === el && ` + Ended + ` && ($_np.op = '', $_np.err.any = ` + problem + `)`

	// The category filter (FR-159.3): a group shows for all or its own
	// id, and the choice goes into the address.
	categoryShown  = `$_pcat === '' || $_pcat === el.dataset.category`
	categoryFilter = `history.replaceState(null, '', $_pcat ? '?category=' + encodeURIComponent($_pcat) : location.pathname)`

	saveDetails    = Act("_pd.op", "/cmd/projects/edit", "project: "+settingsProject+", name: $_pd.name, description: $_pd.description, lead: $_pd.lead, repo: $_pd.repo, category: $_pd.category, default_session: $_pd.session")
	detailsSettled = Settle("_pd.op", "$_pd.msg = o.ok ? 'Saved.' : o.msg, $_pd.field = o.ok ? '' : (o.field || '')")

	// A key change (FR-07.1) asks first, with the key now and the count
	// of issues from the live region, then goes to the settings under the
	// new key ($_goto).
	upperNewKey = `$_pk.key = $_pk.key.toUpperCase().replace(/[^A-Z]/g, '').slice(0, 6), $_pk.msg = ''`
	changeKey   = `$_pk.key && (el.dataset.asked ? (delete el.dataset.asked, ` + Act("_pk.op", "/cmd/projects/key", "project: "+settingsProject+", key: $_pk.key") + `) : ` +
		`((d, r) => { const n = +r.dataset.issues; d.querySelector('.tk-confirm__text').textContent = 'Change the key ' + r.dataset.key + ' to ' + $_pk.key + '? ' + ` +
		`(n === 0 ? 'The project has no issues yet.' : (n === 1 ? 'Its issue gets a new key: ' : 'Its ' + n.toLocaleString('en') + ' issues get new keys: ') + r.dataset.key + '-1 becomes ' + $_pk.key + '-1.') + ' The old keys keep working.'; ` +
		`d.querySelector('[data-confirm] .tk-btn__label').textContent = 'Change key'; d.asker = el; d.showModal() })(document.getElementById('` + ConfirmID + `'), document.getElementById('` + KeyID + `')))`
	submitKey  = `document.getElementById('pk-change').click()`
	keySettled = Settle("_pk.op", "o.ok || ($_pk.msg = o.msg)")

	archive        = Act("_ar.op", "/cmd/projects/archive", "project: "+settingsProject+", archived: el.dataset.archived === 'true'")
	archiveSettled = Settle("_ar.op", "o.ok ? location.reload() : ($_ar.msg = o.msg)")

	// A role's change has its op and outcome slot apart from the add form's.
	setRole        = Act("_mr.op", "/cmd/projects/member", "project: "+settingsProject+", person: el.dataset.person, role: el.value")
	roleSettled    = Settle("_mr.op", "$_mr.msg = o.ok ? 'Saved.' : o.msg")
	removeMember   = Act("_mx.op", "/cmd/projects/member/remove", "project: "+settingsProject+", person: el.dataset.person")
	memberRemoved  = Settle("_mx.op", "$_mr.msg = o.ok ? '' : o.msg") // tkRows says what left
	addMember      = `$_ms.person && ` + Act("_ms.op", "/cmd/projects/member", "project: "+settingsProject+", person: $_ms.person, role: $_ms.role")
	membersSettled = Settle("_ms.op", "o.ok ? ($_ms.msg = 'Saved.', $_ms.person = '', $_ms.pres = [], document.getElementById('ms-person').value = '') : ($_ms.msg = o.msg)")

	addComponent      = `$_cs.name.trim() && ` + Act("_cs.op", "/cmd/projects/component", "project: "+settingsProject+", name: $_cs.name, description: $_cs.description")
	removeComponent   = Act("_cx.op", "/cmd/projects/component/remove", "project: "+settingsProject+", name: el.dataset.name")
	componentRemoved  = Settle("_cx.op", "$_cx.msg = o.ok ? '' : o.msg")
	componentsSettled = Settle("_cs.op", "o.ok ? ($_cs.msg = 'Saved.', $_cs.name = '', $_cs.description = '') : ($_cs.msg = o.msg)")
)
