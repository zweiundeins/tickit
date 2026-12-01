package views

import (
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/wiki"
)

// A space's settings (FR-77): its name and description, its members with
// their roles, as a project's (FR-05), and its archive. The page is for
// the space's Admins, an archived space's too; the view
// spacesettings:<KEY> (key spacesettings:<spaceID>) patches the members.

// SpaceSettingsID and SpaceTemplatesID are the ids of the settings'
// shared regions: the members, the space's own templates.
const (
	SpaceSettingsID  = "space-settings"
	SpaceTemplatesID = "space-templates"
)

// SpaceSettings is a space's settings page.
type SpaceSettings struct {
	Space      wiki.Space
	Live       SpaceSettingsLive
	Candidates []people.Person // whom the members' picker offers
}

// SpaceSettingsLive is the settings' shared region: the members and the
// space's own templates.
type SpaceSettingsLive struct {
	Members   []wiki.Member
	People    map[string]people.Person // the members and who saved the templates
	Templates []wiki.SpaceTemplate
	// Archived: the templates are read-only (FR-77).
	Archived bool
}

// spaceSettingsTabs are the tabs of a space's settings, as a project's.
var spaceSettingsTabs = []string{"Details", "Members", "Templates", "Danger zone"}

const spaceSettingsKey = `el.closest('.tk-settings').dataset.space`

var (
	spaceSaveDetails    = Act("_sd.op", "/cmd/spaces/edit", "space: "+spaceSettingsKey+", name: $_sd.name, description: $_sd.description")
	spaceDetailsSettled = Settle("_sd.op", "$_sd.msg = o.ok ? 'Saved.' : o.msg")

	spaceArchive        = Act("_sa.op", "/cmd/spaces/archive", "space: "+spaceSettingsKey+", archived: el.dataset.archived === 'true'")
	spaceArchiveSettled = Settle("_sa.op", "o.ok ? location.reload() : ($_sa.msg = o.msg)")

	spaceSetRole        = Act("_sm.op", "/cmd/spaces/member", "space: "+spaceSettingsKey+", person: el.dataset.person, role: el.value")
	spaceRemoveMember   = Act("_sm.op", "/cmd/spaces/member/remove", "space: "+spaceSettingsKey+", person: el.dataset.person")
	spaceAddMember      = `$_sm.person && ` + Act("_sm.op", "/cmd/spaces/member", "space: "+spaceSettingsKey+", person: $_sm.person, role: $_sm.role")
	spaceMembersSettled = Settle("_sm.op", "$_sm.msg = o.ok ? 'Saved.' : o.msg")
)

// SpaceTemplateValue is a space's template as the create dialog's choice.
func SpaceTemplateValue(id string) string { return "space:" + id }

// Templates of a space (FR-92): "Save as template" on a page, rename and
// delete in the space's settings.
var (
	saveTemplate        = Act("_tp.op", "/cmd/pages/template", "page: el.dataset.page, name: $_tp.name")
	saveTemplateSettled = Settle("_tp.op", "$_tp.ok = o.ok, $_tp.msg = o.ok ? 'Saved as a template of this space.' : o.msg, o.ok && document.getElementById('save-template')?.close()")

	templateRenameOpen    = `$_st.id = el.dataset.template, $_st.name = el.dataset.name, $_st.msg = '', document.getElementById('template-rename').showModal()`
	templateRename        = Act("_st.op", "/cmd/spaces/template/rename", "template: $_st.id, name: $_st.name")
	templateRenameSettled = Settle("_st.op", "$_st.msg = o.ok ? '' : o.msg, o.ok && document.getElementById('template-rename')?.close()")
	templateDelete        = Ask("Delete this template? Pages made from it keep their text.", "Delete", Act("_st.op", "/cmd/spaces/template/delete", "template: el.dataset.template"))
)
