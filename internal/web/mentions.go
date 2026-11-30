package web

import (
	"context"
	"database/sql"
	"encoding/json"
	"regexp"

	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tracker"
)

// mentionID is a mention in a page comment's text: "@" and a person's id,
// which the comment box writes for a name its "@" list offered.
var mentionID = regexp.MustCompile(`@(s-[a-z]+|g-[a-z2-7]{20}|a-[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})`)

// plainDoc is a page comment's document: plain text, a paragraph per
// line, with "@<id>" of a person who exists as a mention of them
// (FR-67.2), which notifies them as an issue comment's does.
func (s *Server) plainDoc(ctx context.Context, text string) json.RawMessage {
	doc := tracker.PlainDoc(text)
	if doc == nil || !mentionID.MatchString(text) {
		return doc
	}
	type node struct {
		Type    string         `json:"type"`
		Text    string         `json:"text,omitempty"`
		Attrs   map[string]any `json:"attrs,omitempty"`
		Content []node         `json:"content,omitempty"`
	}
	var root node
	if json.Unmarshal(doc, &root) != nil {
		return doc
	}
	var ids []string
	for _, m := range mentionID.FindAllStringSubmatch(text, -1) {
		ids = append(ids, m[1])
	}
	var who map[string]people.Person
	if err := s.db.View(ctx, func(tx *sql.Tx) (err error) {
		who, err = people.Lookup(ctx, tx, ids...)
		return err
	}); err != nil {
		return doc
	}
	for i, para := range root.Content {
		var out []node
		for _, t := range para.Content {
			rest := t.Text
			for _, loc := range mentionID.FindAllStringSubmatchIndex(t.Text, -1) {
				p, ok := who[t.Text[loc[2]:loc[3]]]
				if !ok || p.Kind == people.Deleted {
					continue
				}
				start := loc[0] - (len(t.Text) - len(rest))
				if start > 0 {
					out = append(out, node{Type: "text", Text: rest[:start]})
				}
				out = append(out, node{Type: "mention", Attrs: map[string]any{"personId": p.ID, "label": p.Name}})
				rest = t.Text[loc[1]:]
			}
			if rest != "" {
				out = append(out, node{Type: "text", Text: rest})
			}
		}
		root.Content[i].Content = out
	}
	b, err := json.Marshal(root)
	if err != nil {
		return doc
	}
	return b
}
