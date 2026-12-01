package e2e

import (
	"encoding/json"
	"testing"

	"github.com/zweiundeins/tickit/internal/browsertest"
)

// axName is the accessible name Chromium computes for the first element
// that matches selector, as a screen reader gets it.
func axName(t testing.TB, p *browsertest.Page, selector string) string {
	t.Helper()
	var ev struct {
		Result struct {
			ObjectID string `json:"objectId"`
		} `json:"result"`
	}
	json.Unmarshal(p.Call(t, "Runtime.evaluate", map[string]any{"expression": `document.querySelector(` + jsString(selector) + `)`}), &ev)
	if ev.Result.ObjectID == "" {
		t.Fatalf("no element matches %s", selector)
	}
	p.Call(t, "DOM.enable", nil)
	p.Call(t, "Accessibility.enable", nil)
	var tree struct {
		Nodes []struct {
			Name struct {
				Value string `json:"value"`
			} `json:"name"`
		} `json:"nodes"`
	}
	json.Unmarshal(p.Call(t, "Accessibility.getPartialAXTree", map[string]any{"objectId": ev.Result.ObjectID, "fetchRelatives": false}), &tree)
	if len(tree.Nodes) == 0 {
		return ""
	}
	return tree.Nodes[0].Name.Value
}
