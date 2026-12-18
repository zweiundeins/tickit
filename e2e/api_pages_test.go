package e2e

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/zweiundeins/tickit/internal/browsertest"
	"github.com/zweiundeins/tickit/internal/docnodes"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tabs"
	"github.com/zweiundeins/tickit/internal/tokens"
	"github.com/zweiundeins/tickit/internal/web/webtest"
	"github.com/zweiundeins/tickit/internal/wiki"
)

// FR-157.4: a page is open in an editor that types while a token appends
// to it; the editor shows the appended blocks, and its own text, made on
// the version before the append, rebases over it, so the page keeps both.
func TestAPIAppendReachesEditor(t *testing.T) {
	e := webtest.StartWith(t, webtest.Options{API: true, Private: true})
	ctx := context.Background()
	adaID := e.Account(t, "ada@example.com", "correct horse battery", people.NoRole)
	ada, _ := people.Get(ctx, e.DB.R, adaID)
	by := func(op string) tabs.By { return tabs.By{Actor: ada, Op: op, At: time.Now()} }
	space, page := wiki.NewID(), wiki.NewID()
	e.Do(t, wiki.CreateSpace{By: by("s1"), ID: space, Key: "LOG", Name: "Work log", Open: true})
	e.Do(t, wiki.CreatePage{By: by("p1"), ID: page, Space: space, Title: "Website", Doc: json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Start."}]}]}`)})
	token, hash := tokens.New()
	webtest.Secret(token)
	e.Do(t, tokens.Create{By: by("t1"), Name: "session", Write: true, Days: 90, Hash: hash})

	p := staffPage(t, e, browsertest.Start(t), "ada@example.com", 1280)
	p.Navigate(t, e.URL+wiki.EditURL("LOG", page))
	editorReady(t, p)
	p.Call(t, "Input.insertText", map[string]any{"text": "Typed "})

	req, _ := http.NewRequest("POST", e.URL+"/api/v1/pages/"+page+"/append", strings.NewReader(`{"body":"## Logged\n\nBy the session."}`))
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("append: %d %s", res.StatusCode, body)
	}
	p.Call(t, "Input.insertText", map[string]any{"text": "more "})
	p.Wait(t, `(() => { const t = document.getElementById('editor').text(); return t.includes('Typed more') && t.includes('Logged') && t.includes('By the session.') })()`, 5*time.Second)

	// The server's head holds both once the editor's commits are in.
	deadline := time.Now().Add(5 * time.Second)
	var text string
	for time.Now().Before(deadline) {
		if h, err := wiki.HeadOf(ctx, e.DB.R, page); err == nil {
			text = docnodes.Text(h.Doc)
		}
		if strings.Contains(text, "Typed more") && strings.Contains(text, "By the session.") {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(text, "Typed more") || strings.Index(text, "Typed") > strings.Index(text, "By the session.") {
		t.Errorf("the page after the append and the typing: %q", text)
	}
	noErrors(t, p)
}
