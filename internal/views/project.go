package views

import (
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/zweiundeins/starbase/templ/sb"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/ui"
)

// Projects (FR-01 to FR-05): the list of the projects a person can read
// ("projects:", key projects:<hash of the readable ids>), the dialog that
// creates one, and a project's settings ("settings:<KEY>", key
// settings:<projectID>, for its Admins).

// ProjectsListID is the id of the projects list's region.
const ProjectsListID = "projects-list"

// ProjectList is what the list of projects shows.
type ProjectList struct {
	Projects   []tracker.Project
	People     map[string]people.Person // the leads
	Categories []tracker.ProjectCategory
}

// NoCategory is the filter's value of the projects without a category.
const NoCategory = "none"

// ProjectGroup is a category's projects on the projects page (FR-159.3):
// ID is the category's, NoCategory for those without one, and "" for the
// one group of a site without categories.
type ProjectGroup struct {
	ID, Name, Description string
	Projects              []tracker.Project
}

// Groups are the list's projects by category: the categories by name,
// those with a project only, then the projects without one. Each keeps
// the list's order.
func (l ProjectList) Groups() []ProjectGroup {
	if len(l.Categories) == 0 {
		return []ProjectGroup{{Projects: l.Projects}}
	}
	var out []ProjectGroup
	for _, c := range l.Categories {
		g := ProjectGroup{ID: c.ID, Name: c.Name, Description: c.Description}
		for _, p := range l.Projects {
			if p.Category == c.ID {
				g.Projects = append(g.Projects, p)
			}
		}
		if len(g.Projects) > 0 {
			out = append(out, g)
		}
	}
	none := ProjectGroup{ID: NoCategory, Name: "No category"}
	for _, p := range l.Projects {
		if p.CategoryName == "" {
			none.Projects = append(none.Projects, p)
		}
	}
	if len(none.Projects) > 0 {
		out = append(out, none)
	}
	return out
}

// ProjectsPage is the page of projects.
type ProjectsPage struct {
	List      ProjectList
	CanCreate bool
	// Category is the filter's choice: a category's id, NoCategory, or ""
	// for all (FR-159.3).
	Category string
}

// filter is the category filter's choice of the groups the page shows;
// none without categories.
func (p ProjectsPage) filter() []ui.Option {
	gs := p.List.Groups()
	if len(p.List.Categories) == 0 {
		return nil
	}
	opts := []ui.Option{{Value: "", Label: "All categories", Selected: p.Category == ""}}
	for _, g := range gs {
		opts = append(opts, ui.Option{Value: g.ID, Label: g.Name, Selected: p.Category == g.ID})
	}
	return opts
}

// signals are the page's: the create dialog's and the filter's.
func (p ProjectsPage) signals() string {
	return projectsSignals[:len(projectsSignals)-1] + `, _pcat: ` + jsString(p.Category) + `}`
}

// Settings is a project's settings page (FR-03, FR-04, FR-05, FR-24,
// FR-36, FR-37, FR-43).
type Settings struct {
	Project  tracker.Project
	Live     SettingsLive
	Workflow WorkflowLive
	Leads    []people.Person // whom the lead's picker offers: who may be assigned, and the lead
	// Categories are the site's, for the project's category (FR-159.2).
	Categories []tracker.ProjectCategory
}

// projectCategoryOptions are the settings' choice of a category.
func projectCategoryOptions(s Settings) []ui.Option {
	opts := []ui.Option{{Value: "", Label: "No category", Selected: s.Project.Category == ""}}
	for _, c := range s.Categories {
		opts = append(opts, ui.Option{Value: c.ID, Label: c.Name, Selected: s.Project.Category == c.ID})
	}
	return opts
}

// SettingsLive is the settings' shared regions: the members with their
// roles, the components, and the key with the keys before it and the
// issues a change gives new keys (FR-07).
type SettingsLive struct {
	Project    tracker.Project
	Members    []tracker.Member
	People     map[string]people.Person
	Components []tracker.Component
	OldKeys    []string
	Issues     int
}

// SettingsID is the id of the settings' members region; ComponentsID of
// their components; KeyID of their key.
const (
	SettingsID   = "project-settings"
	ComponentsID = "project-components"
	KeyID        = "project-key"
)

// oldKeysText says what a project's old keys do (FR-07.2).
func oldKeysText(keys []string) string {
	if len(keys) == 1 {
		return "The old key " + keys[0] + " still leads to this project and its issues, and no other project can take it."
	}
	list := strings.Join(keys[:len(keys)-1], ", ") + " and " + keys[len(keys)-1]
	return "The old keys " + list + " still lead to this project and its issues, and no other project can take them."
}

// settingsTabs are the tabs of a project's settings.
var settingsTabs = []string{"Details", "Members", "Components", "Workflow and board", "Danger zone"}

// SettingsTabsAttrs keep a settings page's tab in the address's fragment
// (#members), so a link and Back open it: the slug of each label.
func SettingsTabsAttrs(labels []string) templ.Attributes {
	slugs := make([]string, len(labels))
	for i, l := range labels {
		slugs[i] = `'` + sb.TabSlug(l) + `'`
	}
	list := `[` + strings.Join(slugs, ", ") + `]`
	return templ.Attributes{
		"aria-label":                 "Settings",
		"data-init":                  `$_stab = Math.max(0, ` + list + `.indexOf(location.hash.slice(1)))`,
		"data-attr:selected":         `$_stab`,
		"data-on:sb-tab-change":      `$_stab = evt.detail.index, history.replaceState(null, '', '#' + ` + list + `[evt.detail.index])`,
		"data-on:hashchange__window": `$_stab = Math.max(0, ` + list + `.indexOf(location.hash.slice(1)))`,
	}
}

// ProjectPage is a project's Activity tab: its feed (FR-69.1).
type ProjectPage struct {
	Project tracker.Project
	Admin   bool
	Feed    ActivityFeed
}

var roles = []access.Role{access.Viewer, access.Member, access.Admin}

func roleName(r access.Role) string {
	switch r {
	case access.Viewer:
		return "Viewer"
	case access.Member:
		return "Member"
	case access.Admin:
		return "Admin"
	}
	return string(r)
}

func roleOptions(current access.Role) []ui.Option {
	out := make([]ui.Option, len(roles))
	for i, r := range roles {
		out[i] = ui.Option{Value: string(r), Label: roleName(r), Selected: r == current}
	}
	return out
}

// pickPeople are people as a picker's options.
func pickPeople(list []people.Person) []ui.Option {
	out := make([]ui.Option, len(list))
	for i, p := range list {
		out[i] = ui.Option{Value: p.ID, Label: p.Name}
	}
	return out
}

// The members' picker searches on the server (GET /projects/{key}/people,
// US-06): as it takes the focus, and as the person types.
const (
	memberFocus  = `evt.target === el && @get(el.dataset.src + '?q=')`
	memberSearch = `@get(el.dataset.src + '?q=' + encodeURIComponent(evt.detail.query))`
)

func since(t time.Time) string { return t.Format(ui.DateLayout) }

// projectsSignals are the create dialog's: the fields, each one's
// refusal, and the op in flight.
const projectsSignals = `{_np: {op: '', name: '', key: '', keyed: false, description: '', err: {name: '', key: '', description: '', any: ''}}}`
