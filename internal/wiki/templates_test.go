package wiki

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// FR-92: a space's Admin saves a page's document as a template of the
// space, renames and deletes it; a new page made from it holds the
// document as it was saved. Names are unique in a space, checked against
// the word list, and nobody but its Admin changes them.
func TestSpaceTemplates(t *testing.T) {
	e := newEnv(t)
	space, home := e.space("ENG", false)
	page := e.page(member, CreatePage{Space: space, Parent: home, Title: "Retro"})
	e.must(SetDocument{By: e.by(member), Page: page, Doc: json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"What went well"}]}]}`), Message: "Body"})

	if err := e.do(SaveTemplate{By: e.by(member), Page: page}); !isDenied(err) {
		t.Errorf("a Member saves a template: %v", err)
	}
	e.must(SaveTemplate{By: e.by(admin), Page: page})
	list, err := SpaceTemplates(context.Background(), e.DB.R, space)
	if err != nil || len(list) != 1 || list[0].Name != "Retro" || list[0].CreatedBy != admin.ID {
		t.Fatalf("the templates: %+v %v", list, err)
	}
	id := list[0].ID
	if got := refusal(t, e.do(SaveTemplate{By: e.by(admin), Page: page, Name: "retro"})); got != `A template named "retro" exists in this space.` {
		t.Errorf("a taken name: %q", got)
	}
	if got := refusal(t, e.do(SaveTemplate{By: e.by(admin), Page: page, Name: strings.Repeat("x", MaxTemplateName+1)})); got != "A template's name has 1 to 100 characters." {
		t.Errorf("a long name: %q", got)
	}

	// The document as saved, whatever the page says later.
	e.must(SetDocument{By: e.by(member), Page: page, Doc: json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Changed"}]}]}`), Message: "Later"})
	name, doc, err := SpaceTemplateDoc(context.Background(), e.DB.R, space, id)
	if err != nil || name != "Retro" || !strings.Contains(string(doc), "What went well") {
		t.Fatalf("the template's document: %q %s %v", name, doc, err)
	}
	other, _ := e.space("OPS", true)
	if _, _, err := SpaceTemplateDoc(context.Background(), e.DB.R, other, id); err == nil {
		t.Error("another space's template was found")
	}
	made := e.page(member, CreatePage{Space: space, Parent: home, Title: "Retro 2", Doc: doc, Template: name})
	if !strings.Contains(e.head(made), "What went well") {
		t.Errorf("the page made from it: %s", e.head(made))
	}

	if err := e.do(RenameTemplate{By: e.by(member), Template: id, Name: "Mine"}); !isDenied(err) {
		t.Errorf("a Member renames: %v", err)
	}
	e.must(RenameTemplate{By: e.by(admin), Template: id, Name: "Retrospective"})
	if list, _ := SpaceTemplates(context.Background(), e.DB.R, space); list[0].Name != "Retrospective" {
		t.Errorf("renamed: %+v", list)
	}
	if err := e.do(DeleteTemplate{By: e.by(viewer), Template: id}); !isDenied(err) {
		t.Errorf("a Viewer deletes: %v", err)
	}
	e.must(DeleteTemplate{By: e.by(admin), Template: id})
	if list, _ := SpaceTemplates(context.Background(), e.DB.R, space); len(list) != 0 {
		t.Errorf("after the delete: %+v", list)
	}
}
