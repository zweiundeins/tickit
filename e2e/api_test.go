package e2e

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/browsertest"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tabs"
	"github.com/zweiundeins/tickit/internal/tokens"
	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/web/webtest"
)

// FR-151.10: an issue page is open when a token's PATCH changes the
// summary; the page shows it within two ticks, and its history names the
// token's person.
func TestAPIChangeReachesPage(t *testing.T) {
	e := webtest.StartWith(t, webtest.Options{API: true, Private: true})
	ctx := context.Background()
	adaID := e.Account(t, "ada@example.com", "correct horse battery", people.NoRole)
	boID := e.Account(t, "bo@example.com", "correct horse battery", people.NoRole)
	ada, _ := people.Get(ctx, e.DB.R, adaID)
	bo, _ := people.Get(ctx, e.DB.R, boID)
	by := func(p people.Person, op string) tabs.By { return tabs.By{Actor: p, Op: op, At: time.Now()} }
	project := tracker.NewID()
	e.Do(t, tracker.CreateProject{By: by(ada, "p1"), ID: project, Key: "WEB", Name: "Website", Lead: adaID})
	e.Do(t, writer.Func(func(tx *writer.Tx) error {
		return access.SetMember(tx, access.ProjectScope(project), boID, access.Member, adaID, time.Now())
	}))
	e.Do(t, tracker.CreateIssue{By: by(ada, "i1"), Project: project, Type: tracker.Task, Summary: "Before the script"})
	token, hash := tokens.New()
	webtest.Secret(token)
	e.Do(t, tokens.Create{By: by(bo, "t1"), Name: "script", Write: true, Days: 90, Hash: hash})

	p := staffPage(t, e, browsertest.Start(t), "ada@example.com", 1280)
	p.Navigate(t, e.URL+"/WEB-1")
	p.Wait(t, `document.getElementById('reconnecting')?.hidden && document.getElementById('issue-summary-text')?.textContent === 'Before the script'`, 10*time.Second)

	req, _ := http.NewRequest("PATCH", e.URL+"/api/v1/issues/WEB-1", strings.NewReader(`{"summary":"Changed by the script"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("PATCH: %d %s", res.StatusCode, body)
	}
	// webtest ticks every 10 ms; the bound leaves room for a loaded machine.
	p.Wait(t, `document.getElementById('issue-summary-text').textContent === 'Changed by the script'`, 2*time.Second)
	p.Eval(t, `([...document.querySelector('.tk-issue__tabs').shadowRoot.querySelectorAll('[role=tab]')].find(b => b.textContent.includes('History')).click(), true)`, nil)
	p.Wait(t, `[...document.querySelectorAll('#issue-history .tk-feed__item')].some(li => li.textContent.includes(`+jsQuote(bo.Name)+`) && li.textContent.includes('Changed by the script'))`, 2*time.Second)
	noErrors(t, p)
}
