package e2e

import (
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/browsertest"
)

// FR-103.1: the editor's link dialog searches pages by title as one
// types; Down and Enter link the page chosen as a page link, and the
// dialog has no "Link a page instead".
func TestLinkDialogFindsPages(t *testing.T) {
	s := newRealServer(t)
	page, edit := s.wikiPage(t)
	b := browsertest.Start(t)
	p := b.NewPage(t, 1280, 900)
	p.Navigate(t, edit)
	editorReady(t, p)
	typeText(t, p, "See ")
	ui := `document.getElementById('editor').shadowRoot`
	p.Eval(t, `(`+ui+`.querySelector('.toolbar [value=link]').click(), true)`, nil)
	p.Wait(t, `!`+ui+`.getElementById('link-dialog').hidden && `+ui+`.activeElement?.id === 'href'`, 3*time.Second)
	if evalBool(t, p, `!!`+ui+`.querySelector('#link-dialog [value=page]')`) {
		t.Error(`the dialog still offers "Link a page instead"`)
	}
	typeText(t, p, "typing")
	p.Wait(t, ui+`.querySelectorAll('#link-pages [role=option]').length === 1 && `+ui+`.getElementById('href').getAttribute('aria-activedescendant') === 'link-page-0'`, 3*time.Second)
	enterKey(t, p)
	p.Wait(t, ui+`.getElementById('link-dialog').hidden && JSON.stringify(document.getElementById('editor').json()).includes('"pageId":"`+page+`"')`, 3*time.Second)
	noErrors(t, p)
}
