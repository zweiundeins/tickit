package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/browsertest"
)

// NFR-46, FR-05, FR-36, FR-43: a project's settings tables (members,
// statuses, board columns), each in its tab, take the page's width and scroll sideways only
// when the window cannot hold them: none at 1280 pixels and more, the
// statuses' six columns at 768; every select in them shows its longest
// option beside its arrow. SETTINGS_SHOTS names a folder for screenshots.
func TestSettingsTablesFit(t *testing.T) {
	e, _ := seededDemo(t)
	dir := os.Getenv("SETTINGS_SHOTS")
	b := browsertest.Start(t)
	fit := map[int][]string{768: {"Members", "Board columns"}, 1280: nil, 1440: nil, 1920: nil}
	for _, width := range []int{320, 768, 1280, 1440, 1920} {
		p := staffPage(t, e, b, "ada@example.com", width)
		p.Navigate(t, e.URL+"/projects/WEB/settings")
		p.Wait(t, `document.getElementById('reconnecting')?.hidden && document.fonts.status === 'loaded' && document.querySelector('#wf-statuses tr')`, 10*time.Second)
		p.Eval(t, `(document.querySelector('#first-visit:not([hidden]) button')?.click(), true)`, nil)
		for _, tab := range []string{"members", "workflow-and-board"} {
			p.Eval(t, `(location.hash = '`+tab+`', true)`, nil)
			time.Sleep(300 * time.Millisecond)
			var bad []string
			names, wide := fit[width]
			p.Eval(t, settingsFit(wide, names), &bad)
			for _, s := range bad {
				t.Errorf("%d px, %s: %s", width, tab, s)
			}
			if dir != "" {
				p.Screenshot(t, filepath.Join(dir, fmt.Sprintf("settings-%s-%d.png", tab, width)), true)
			}
		}
		if errs := p.Errors(); len(errs) > 0 {
			t.Errorf("%d px: the page reported %q", width, errs)
		}
		p.Close(t)
	}
}

// settingsFit lists a page wider than the window, a settings table that
// scrolls or leaves its section's width unused (when wide is true; only
// the tables named, if any), and a select in a table narrower than its
// longest option and the arrow.
func settingsFit(wide bool, names []string) string {
	only, _ := json.Marshal(names)
	return `(() => {
	const wide = ` + fmt.Sprint(wide) + `, only = ` + string(only) + `;
	const out = [];
	if (document.documentElement.scrollWidth > innerWidth) out.push('the page is ' + document.documentElement.scrollWidth + ' px wide');
	const tables = [...document.querySelectorAll('.tk-settings .tk-table-wrap')].filter((w) => w.checkVisibility());
	if (tables.length < 1) out.push('no table shows');
	for (const w of tables) {
		const name = w.querySelector('caption')?.textContent.trim();
		if (only && !only.includes(name)) continue;
		if (wide && w.scrollWidth > w.clientWidth) out.push(name + ' scrolls: ' + w.scrollWidth + ' in ' + w.clientWidth);
		const room = w.closest('.tk-settings').getBoundingClientRect().width;
		if (wide && w.getBoundingClientRect().width < room - 1) out.push(name + ' is ' + Math.round(w.getBoundingClientRect().width) + ' px of ' + Math.round(room));
	}
	const ctx = document.createElement('canvas').getContext('2d');
	for (const s of [...document.querySelectorAll('.tk-settings .tk-table select')].filter((s) => s.checkVisibility())) {
		const c = getComputedStyle(s);
		ctx.font = c.font;
		const text = Math.max(...[...s.options].map((o) => ctx.measureText(o.text).width));
		const arrow = s.parentElement.querySelector('.tk-icon').getBoundingClientRect();
		const room = arrow.left - s.getBoundingClientRect().left - parseFloat(c.paddingLeft) - parseFloat(c.borderLeftWidth);
		if (room < text) out.push(s.getAttribute('aria-label') + ': ' + Math.round(room) + ' px for ' + Math.round(text) + ' px of text');
		if (wide && s.selectedOptions[0] && s.clientWidth - parseFloat(c.paddingLeft) - parseFloat(c.paddingRight) < ctx.measureText(s.selectedOptions[0].text).width) out.push(s.getAttribute('aria-label') + ' cuts ' + s.selectedOptions[0].text);
	}
	return out;
})()`
}

// FR-03.1, FR-03.2: a seeded project's settings show its seeded lead in
// the picker; the admin chooses another and saves, and a list of projects
// in another tab shows the new lead within a tick.
func TestSettingsLeadLive(t *testing.T) {
	e, _ := seededDemo(t)
	b := browsertest.Start(t)
	settings := staffPage(t, e, b, "ada@example.com", 1280)
	settings.Navigate(t, e.URL+"/projects/WEB/settings")
	settings.Wait(t, `document.getElementById('reconnecting')?.hidden && customElements.get('sb-select') && document.getElementById('pd-lead')?.shadowRoot`, 10*time.Second)
	var shown string
	settings.Eval(t, `(() => { const s = document.getElementById('pd-lead'); return s.value + ' ' + s.shadowRoot.querySelector('input').value })()`, &shown)
	if shown != "s-priya Priya Raman" {
		t.Errorf("the lead picker shows %q", shown)
	}

	list := staffPage(t, e, b, "ada@example.com", 1280)
	list.Navigate(t, e.URL+"/projects")
	lead := `[...document.querySelectorAll('#projects-list tr')].find((r) => r.querySelector('.tk-key')?.textContent === 'WEB')?.cells[2].textContent.trim()`
	list.Wait(t, `document.getElementById('reconnecting')?.hidden && `+lead+` === 'Priya Raman'`, 10*time.Second)

	// Typed into the picker, as the keyboard would.
	focusIn(t, settings, "pd-lead", "input")
	typeKeys(t, settings, "lena")
	enter(t, settings)
	settings.Wait(t, `document.getElementById('pd-lead').value === 's-lena'`, 2*time.Second)
	settings.Eval(t, `(document.querySelector('#pd-lead').closest('form').querySelector('button[type=submit]').click(), true)`, nil)
	list.Wait(t, lead+` === 'Lena Brunner'`, 3*time.Second)
	for _, p := range []*browsertest.Page{settings, list} {
		if errs := p.Errors(); len(errs) > 0 {
			t.Errorf("the page reported %q", errs)
		}
	}
}

// FR-03, FR-36, FR-37 (UI review, Project settings; US-31 to US-33): the
// settings are tabs whose fragment opens them; a status's category applies
// as it changes and says "Saved." under the list; "Rules" is a named
// button whose dialog starts from no status ticked once "Any status" is
// unticked; removing a status offers the statuses of its column first.
func TestSettingsTabs(t *testing.T) {
	e, _ := seededDemo(t)
	b := browsertest.Start(t)
	p := staffPage(t, e, b, "ada@example.com", 1280)
	p.Navigate(t, e.URL+"/projects/WEB/settings")
	p.Wait(t, `document.getElementById('reconnecting')?.hidden && customElements.get('sb-tabs') && document.getElementById('pd-name')?.checkVisibility()`, 10*time.Second)
	var tabs []string
	p.Eval(t, `[...document.querySelector('.tk-settings__tabs').shadowRoot.querySelectorAll('[role=tab]')].map((t) => t.textContent.trim())`, &tabs)
	if strings.Join(tabs, "|") != "Details|Members|Components|Workflow and board|Danger zone" {
		t.Errorf("the tabs: %q", tabs)
	}
	// A tab changes the address's fragment, and the fragment opens a tab.
	p.Eval(t, `(document.querySelector('.tk-settings__tabs').shadowRoot.querySelectorAll('[role=tab]')[4].click(), true)`, nil)
	p.Wait(t, `location.hash === '#danger-zone' && document.querySelector('[data-archived=true]').checkVisibility() && !document.getElementById('pd-name').checkVisibility()`, 2*time.Second)
	var full bool
	p.Eval(t, `document.querySelector('[data-archived=true]').getBoundingClientRect().width > document.querySelector('.tk-settings__danger').getBoundingClientRect().width / 2`, &full)
	if full {
		t.Error("the archive button is a full-width bar")
	}
	p.Eval(t, `(location.hash = 'workflow-and-board', true)`, nil)
	p.Wait(t, `document.querySelector('#wf-statuses tr[data-status="blocked"]')?.checkVisibility()`, 3*time.Second)

	p.Eval(t, `((s) => (s.value = 'todo', s.dispatchEvent(new Event('change', {bubbles: true})), true))(document.getElementById('wf-cat-blocked'))`, nil)
	p.Wait(t, `document.getElementById('wf-outcome').textContent === 'Saved.' && document.getElementById('wf-outcome').dataset.kind === 'ok'`, 5*time.Second)

	var rules string
	p.Eval(t, `document.querySelector('#wf-statuses tr[data-status="done"] [aria-label^="Rules"]').textContent.trim()`, &rules)
	if rules != "Rules" {
		t.Errorf("the rules button reads %q", rules)
	}
	p.Eval(t, `(document.querySelector('#wf-statuses tr[data-status="done"] [aria-label^="Rules"]').click(), true)`, nil)
	p.Wait(t, `document.getElementById('wf-rule').open && document.getElementById('wf-any').checked && [...document.querySelectorAll('#wf-rule-from input')].every((i) => i.checked)`, 3*time.Second)
	p.Eval(t, `(document.getElementById('wf-any').click(), true)`, nil)
	p.Wait(t, `!document.getElementById('wf-any').checked && [...document.querySelectorAll('#wf-rule-from input')].every((i) => !i.checked)`, 2*time.Second)
	p.Eval(t, `(document.getElementById('wf-rule').close(), true)`, nil)

	p.Eval(t, `(document.querySelector('#wf-statuses tr[data-status="inreview"] [data-removes=status]').click(), true)`, nil)
	var first string
	p.Wait(t, `document.getElementById('wf-remove').open`, 3*time.Second)
	p.Eval(t, `document.getElementById('wf-move-to').value`, &first)
	var same string
	p.Eval(t, `document.querySelector('#wf-statuses tr[data-status="`+first+`"]').dataset.col`, &same)
	if same == "" {
		t.Errorf("the removal offers %s first, which is not on the board", first)
	}
	if errs := p.Errors(); len(errs) > 0 {
		t.Errorf("the page reported %q", errs)
	}
}

// FR-02 (US-03): the create dialog proposes a key from the name until
// the person types one.
func TestCreateProjectKey(t *testing.T) {
	e, _ := seededDemo(t)
	b := browsertest.Start(t)
	p := b.NewPage(t, 1280, 900)
	p.Navigate(t, e.URL+"/projects")
	p.Wait(t, `document.getElementById('reconnecting')?.hidden && document.querySelector('[commandfor=create-project]')`, 10*time.Second)
	p.Eval(t, `(document.querySelector('[commandfor=create-project]').click(), true)`, nil)
	p.Wait(t, `document.getElementById('create-project').open && document.activeElement?.id === 'np-name'`, 2*time.Second)
	typeKeys(t, p, "Mobile Shop")
	p.Wait(t, `document.getElementById('np-key').value === 'MS'`, 2*time.Second)
	p.Eval(t, `(document.getElementById('np-key').focus(), true)`, nil)
	typeKeys(t, p, "X")
	p.Eval(t, `(document.getElementById('np-name').focus(), true)`, nil)
	typeKeys(t, p, "s")
	p.Wait(t, `document.getElementById('np-key').value === 'MSX'`, 2*time.Second)
	noErrors(t, p)
}

// FR-05 (US-06): "Add a member" searches everyone known on the server,
// accounts and the day's guests, and adds the one picked. FR-36: the
// seed's Blocked needs attention, its box ticked in the workflow.
func TestSettingsAddMember(t *testing.T) {
	e, _ := seededDemo(t)
	b := browsertest.Start(t)
	p := staffPage(t, e, b, "ada@example.com", 1280)
	p.Navigate(t, e.URL+"/projects/WEB/settings#members")
	p.Wait(t, `document.getElementById('reconnecting')?.hidden && customElements.get('sb-select') && document.getElementById('ms-person')?.shadowRoot && document.getElementById('ms-person').checkVisibility()`, 10*time.Second)
	focusIn(t, p, "ms-person", "input")
	p.Wait(t, `((r) => r.some((o) => o.description === 'Guest') && r.some((o) => o.label === 'bea'))(JSON.parse(document.getElementById('ms-person').getAttribute('results') || '[]'))`, 5*time.Second)
	typeKeys(t, p, "bea")
	p.Wait(t, `((r) => r.length === 1 && r[0].label === 'bea')(JSON.parse(document.getElementById('ms-person').getAttribute('results') || '[]'))`, 5*time.Second)
	enter(t, p)
	p.Eval(t, `(document.querySelector('#ms-person').closest('form').querySelector('button[type=submit]').click(), true)`, nil)
	p.Wait(t, `[...document.querySelectorAll('[data-row]')].some((r) => r.dataset.row === 'bea') && document.getElementById('ms-person').value === ''`, 5*time.Second)
	var ticked bool
	p.Eval(t, `document.getElementById('wf-att-blocked').checked && !document.getElementById('wf-att-inreview').checked`, &ticked)
	if !ticked {
		t.Error("the seed's Blocked does not need attention")
	}
	noErrors(t, p)
}
