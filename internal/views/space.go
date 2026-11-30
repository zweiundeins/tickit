package views

import (
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/wiki"
)

// A space's settings (FR-77): its name and description, its members with
// their roles, as a project's (FR-05), and its archive. The page is for
// the space's Admins, an archived space's too; the view
// spacesettings:<KEY> (key spacesettings:<spaceID>) patches the members.

// SpaceSettingsID is the id of the settings' shared region.
const SpaceSettingsID = "space-settings"

// SpaceSettings is a space's settings page.
type SpaceSettings struct {
	Space      wiki.Space
	Live       SpaceSettingsLive
	Candidates []people.Person // whom the members' picker offers
}

// SpaceSettingsLive is the settings' shared region: the members.
type SpaceSettingsLive struct {
	Members []wiki.Member
	People  map[string]people.Person
}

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
