package web_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/web/webtest"
)

// FR-121: the person's menu offers the palette's colours, each named;
// a pick sets the person's face hue, and a colour not in the palette is
// refused beside the choice. An account's menu links its own page.
func TestColourChoice(t *testing.T) {
	e := webtest.Start(t)
	c := webtest.Client(t)
	_, page := webtest.Get(t, c, e.URL+"/")
	if n := strings.Count(page, `name="colour"`); n != len(people.Colours) {
		t.Errorf("%d colours in the menu", n)
	}
	for _, k := range people.Colours {
		if !strings.Contains(page, `value="`+strings.ToLower(k.Name)+`"`) {
			t.Errorf("no %s", k.Name)
		}
	}
	if strings.Contains(page, `href="/account"`) {
		t.Error("a guest's menu links /account")
	}
	events := webtest.Listen(t, c, e.URL+"/stream?tab=tab1", nil)
	webtest.Next(t, events, `"_outcomes"`)
	if code, _ := webtest.Post(t, c, e.URL+"/cmd/people/colour", `{"tab":"tab1","op":"c1","colour":"Purple"}`); code != http.StatusNoContent {
		t.Fatalf("colour: %d", code)
	}
	webtest.Next(t, events, `"c1":{"ok":true`)
	g := guestOf(t, e, c)
	found, err := people.Lookup(context.Background(), e.DB.R, g.ID)
	if col, ok := people.ColourOf(found[g.ID].Hue); err != nil || !ok || col.Name != "Purple" {
		t.Errorf("the hue is %d", found[g.ID].Hue)
	}
	if _, page := webtest.Get(t, c, e.URL+"/"); !strings.Contains(page, `value="purple" checked`) {
		t.Error("the menu does not check the person's colour")
	}
	webtest.Post(t, c, e.URL+"/cmd/people/colour", `{"tab":"tab1","op":"c2","colour":"mauve"}`)
	webtest.Next(t, events, `"c2":{"ok":false,"msg":"Pick one of the colours.","field":"colour"}`)

	e.Account(t, "ada@example.com", "correct horse battery", people.NoRole)
	a := webtest.Client(t)
	e.Login(t, a, "ada@example.com", "correct horse battery")
	if _, page := webtest.Get(t, a, e.URL+"/"); !strings.Contains(page, `href="/account"`) {
		t.Error("an account's menu does not link /account")
	}
}
