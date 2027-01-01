package e2e

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/browsertest"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tabs"
	"github.com/zweiundeins/tickit/internal/tracker"
)

// FR-05, FR-24, NFR-47 (lith's "The focus after a frame"): a member or a
// component removed from a project's settings leaves its list with the
// focus on the next row's same control, else the list's add field, and
// "<name> removed." in a live region; removing a component keeps what the
// add form holds. A role's refused change shows the stored role again
// and its refusal in its own slot, not the add form's.
func TestRowsLeaveWithFocus(t *testing.T) {
	e, _ := seededDemo(t)
	var project, lead string
	e.DB.R.QueryRow(`SELECT id, lead FROM projects WHERE key = 'WEB'`).Scan(&project, &lead)
	var by people.Person
	for _, p := range people.Seeded {
		if p.ID == lead {
			by = p
		}
	}
	var admins []string
	rows, _ := e.DB.R.Query(`SELECT person_id FROM memberships WHERE scope_kind = 'project' AND scope_id = ? AND role = 'admin'`, project)
	for rows.Next() {
		var id string
		rows.Scan(&id)
		admins = append(admins, id)
	}
	rows.Close()
	if len(admins) != 1 {
		t.Fatalf("WEB's admins: %v", admins)
	}
	admin := admins[0]
	var members []string
	for _, p := range people.Seeded {
		if p.ID != lead && p.ID != admin && len(members) < 2 {
			members = append(members, p.ID)
		}
	}
	e.Do(t, writer.Func(func(tx *writer.Tx) error {
		for _, m := range members {
			if err := access.SetMember(tx, access.ProjectScope(project), m, access.Member, lead, time.Now()); err != nil {
				return err
			}
		}
		return nil
	}))
	for _, name := range []string{"Alpha", "Beta", "Gamma"} {
		e.Do(t, tracker.DefineComponent{By: tabs.By{Actor: by, Op: "c" + name, At: time.Now()}, Project: project, Name: name})
	}
	b := browsertest.Start(t)
	p := staffPage(t, e, b, "ada@example.com", 1280)
	p.Navigate(t, e.URL+"/projects/WEB/settings#members")
	p.Wait(t, `document.getElementById('reconnecting')?.hidden && document.querySelector('[data-row="Gamma"]') && document.getElementById('role-outcome').checkVisibility()`, 10*time.Second)

	// A refused role: the seeded admin made a member (only guests and
	// accounts are members, and the last admin stays).
	p.Eval(t, `(() => {
		const s = document.getElementById('role-' + `+jsQuote(admin)+`)
		s.value = 'member'
		s.dispatchEvent(new Event('change', {bubbles: true}))
		return true
	})()`, nil)
	p.Wait(t, `((t) => t !== '' && t !== 'Saved.')(document.getElementById('role-outcome').textContent)`, 5*time.Second)
	var role struct {
		Value, Add string
	}
	p.Eval(t, `({value: document.getElementById('role-' + `+jsQuote(admin)+`).value, add: document.querySelector('[aria-labelledby=set-add-member] .tk-outcome').textContent})`, &role)
	if role.Value != "admin" || role.Add != "" {
		t.Errorf("after the refusal the role select shows %q, the add form says %q", role.Value, role.Add)
	}

	// A member removed: the focus goes to the next member's Remove.
	first, second := members[0], members[1]
	p.Eval(t, `(() => {
		const rows = [...document.querySelectorAll('[aria-labelledby=set-members] [data-row]')]
		window.order = rows.map((r) => r.querySelector('select').dataset.person)
		return true
	})()`, nil)
	var order []string
	p.Eval(t, `window.order`, &order)
	gone, next := first, second
	if strings.Index(strings.Join(order, " "), first) > strings.Index(strings.Join(order, " "), second) {
		gone, next = second, first
	}
	removeBtn := func(person string) string {
		return `[...document.querySelectorAll('[data-removes=member]')].find((b) => b.dataset.person === ` + jsQuote(person) + `)`
	}
	p.Eval(t, `(() => { const b = `+removeBtn(gone)+`; b.focus(); b.click(); return true })()`, nil)
	p.Wait(t, `!`+removeBtn(gone), 5*time.Second)
	p.Wait(t, `document.activeElement?.dataset.person === `+jsQuote(next)+` && document.getElementById('rows-live').textContent.endsWith(' removed.')`, 3*time.Second)

	// A component removed keeps the add form's text; the last one leaves
	// the focus in the add field.
	p.Eval(t, `(location.hash = 'components', true)`, nil)
	p.Wait(t, `document.getElementById('cs-name').checkVisibility()`, 2*time.Second)
	p.Eval(t, `(() => { const i = document.getElementById('cs-name'); i.value = 'Draft'; i.dispatchEvent(new Event('input', {bubbles: true})); return true })()`, nil)
	var components []string
	p.Eval(t, `[...document.querySelectorAll('[aria-labelledby=set-components] [data-row]')].map((r) => r.dataset.row)`, &components)
	row := func(name string) string {
		return `[...document.querySelectorAll('[aria-labelledby=set-components] [data-row]')].find((r) => r.dataset.row === ` + jsQuote(name) + `)`
	}
	for i, name := range components {
		p.Eval(t, `(() => { const b = `+row(name)+`.querySelector('[data-removes]'); b.focus(); b.click(); return true })()`, nil)
		// The row can leave a frame before the outcome ends the op, and a
		// click while it is pending does nothing: wait for the outcome too.
		p.Wait(t, `!`+row(name)+` && document.getElementById('rows-live').textContent === `+jsQuote(name+" removed.")+` && !document.querySelector('[aria-labelledby=set-components] [aria-busy=true]')`, 5*time.Second)
		want := `document.activeElement?.closest('[data-row]')?.dataset.row === ` + jsQuote(components[min(i+1, len(components)-1)])
		if i == len(components)-1 {
			want = `document.activeElement?.id === 'cs-name'`
		}
		p.Wait(t, want, 3*time.Second)
	}
	var draft string
	p.Eval(t, `document.getElementById('cs-name').value`, &draft)
	if draft != "Draft" {
		t.Errorf("the add form holds %q after the removals", draft)
	}
	if errs := p.Errors(); len(errs) > 0 {
		t.Errorf("the page reported %q", errs)
	}
}

// FR-56, NFR-47: a saved filter deleted through its dialog leaves the list
// with the focus on the next filter's Delete once the dialog closed, and
// the last of the person's with the focus in the list or on the page's
// heading; each says it left.
func TestFilterRowsLeaveWithFocus(t *testing.T) {
	e, ids := seededDemo(t)
	ada, err := people.Get(context.Background(), e.DB.R, ids["ada"])
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"First mine", "Second mine"} {
		e.Do(t, tracker.SaveFilter{By: tabs.By{Actor: ada, Op: "f" + name, At: time.Now()}, Name: name, Filter: tracker.Filter{Types: []tracker.IssueType{tracker.Bug}}})
	}
	b := browsertest.Start(t)
	p := staffPage(t, e, b, "ada@example.com", 1280)
	p.Navigate(t, e.URL+"/filters")
	p.Wait(t, `document.getElementById('reconnecting')?.hidden && document.querySelectorAll('[data-removes=filter]').length >= 2`, 10*time.Second)
	var names []string
	p.Eval(t, `[...document.querySelectorAll('[data-removes=filter]')].map((b) => b.closest('[data-row]').dataset.row)`, &names)
	for i, name := range names {
		del := `[...document.querySelectorAll('[data-removes=filter]')].find((b) => b.closest('[data-row]').dataset.row === ` + jsQuote(name) + `)`
		p.Eval(t, `(() => { const b = `+del+`; b.focus(); b.click(); return true })()`, nil)
		p.Wait(t, `document.getElementById('delete-filter').open`, 3*time.Second)
		p.Eval(t, `(document.querySelector('#delete-filter .tk-btn--danger').click(), true)`, nil)
		p.Wait(t, `!`+del+` && !document.getElementById('delete-filter').open && document.getElementById('rows-live').textContent === `+jsQuote(name+" removed."), 5*time.Second)
		want := `document.activeElement?.dataset.removes === 'filter'`
		if i == len(names)-1 { // the seed's filters, or the heading
			want = `document.activeElement?.closest('[data-row]') || document.activeElement?.id === 'filters-title'`
		}
		p.Wait(t, want, 3*time.Second)
	}
	if errs := p.Errors(); len(errs) > 0 {
		t.Errorf("the page reported %q", errs)
	}
}
