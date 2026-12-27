package markup_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/zweiundeins/tickit/internal/demo/seed"
	"github.com/zweiundeins/tickit/internal/markup"
)

// Every seeded description, comment and page reads back as the same
// document after Write: editing an existing text as markup loses nothing.
func TestWriteRoundTrip(t *testing.T) {
	c, err := seed.Load()
	if err != nil {
		t.Fatal(err)
	}
	var texts []struct {
		name, text, space string
	}
	for _, is := range c.Issues {
		texts = append(texts, struct{ name, text, space string }{is.Key, string(is.Description), ""})
		for i, cm := range is.Comments {
			texts = append(texts, struct{ name, text, space string }{is.Key + " comment " + string(rune('1'+i)), string(cm.Body), ""})
		}
	}
	for _, pg := range c.Pages {
		texts = append(texts, struct{ name, text, space string }{pg.Space + "/" + pg.Title, pg.Body, pg.Space})
	}
	if len(texts) < 50 {
		t.Fatalf("only %d texts", len(texts))
	}
	for _, x := range texts {
		r := c.Resolver(x.space, func(space, title string) string { return space + "/" + title })
		doc, err := markup.Parse(x.text, r)
		if err != nil {
			t.Errorf("%s: %v", x.name, err)
			continue
		}
		back, err := markup.Write(doc, func(id string) (string, bool) { return id, true })
		if err != nil {
			t.Errorf("%s: %v", x.name, err)
			continue
		}
		again, err := markup.Parse(back, r)
		if err != nil {
			t.Errorf("%s: Write wrote what Parse refuses: %v\n%s", x.name, err, back)
			continue
		}
		if string(again) != string(doc) {
			t.Errorf("%s: the round trip changed the document\nmarkup:\n%s\nwrote:\n%s\n got %s\nwant %s", x.name, x.text, back, again, doc)
		}
	}
}

type people map[string]string

func (people) Issue(key string) bool { return strings.HasPrefix(key, "WEB-") }
func (p people) Person(id string) (string, bool) {
	n, ok := p[id]
	return n, ok
}
func (people) Page(string) (string, bool) { return "", false }
func (people) Image(string) bool          { return false }

// What people type stays text where the markup does not read it, and
// comments hold no headings or tables.
func TestParseText(t *testing.T) {
	r := people{"g-aaaaaaaaaaaaaaaaaaaa": "Sunny Otter"}
	cases := []struct {
		mode     markup.Mode
		in, want string
	}{
		{markup.Text, "2 * 3 * 4 and a_b", `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"2 * 3 * 4 and a_b"}]}]}`},
		{markup.Text, "**open and `tick", `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"**open and ` + "`" + `tick"}]}]}`},
		{markup.Text, "see [[web-3]] and [[OPS-1]] [bare", `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"see "},{"type":"issue_chip","attrs":{"key":"WEB-3"}},{"type":"text","text":" and [[OPS-1]] [bare"}]}]}`},
		{markup.Comment, "# not a heading\n\nhi @g-aaaaaaaaaaaaaaaaaaaa, @g-bbbbbbbbbbbbbbbbbbbb", `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"# not a heading"}]},{"type":"paragraph","content":[{"type":"text","text":"hi "},{"type":"mention","attrs":{"personId":"g-aaaaaaaaaaaaaaaaaaaa","label":"Sunny Otter"}},{"type":"text","text":", @g-bbbbbbbbbbbbbbbbbbbb"}]}]}`},
		{markup.Text, "  indented\n#### four", `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"indented"}]},{"type":"heading","attrs":{"level":4},"content":[{"type":"text","text":"four"}]}]}`},
	}
	for _, c := range cases {
		got, err := markup.ParseMode(c.in, r, c.mode)
		if err != nil {
			t.Errorf("ParseMode(%q): %v", c.in, err)
			continue
		}
		if string(got) != c.want {
			t.Errorf("ParseMode(%q)\n got %s\nwant %s", c.in, got, c.want)
		}
	}
	if _, err := markup.ParseMode(strings.Repeat("x", 2001), r, markup.Comment); err == nil {
		t.Error("a text over the limit went through")
	}
}

// Panels, statuses, tables of contents, colours and dates in the markup,
// as the seed writes them, and what strict parsing refuses.
func TestParseNewNodes(t *testing.T) {
	r := people{}
	got, err := markup.Parse("[[toc]]\n\n> [!WARNING]\n> Careful [[status:red:Sev 1]] on [[date:2026-11-13]], [[color:teal:**bold** words]]", r)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"type":"doc","content":[{"type":"toc"},{"type":"panel","attrs":{"kind":"warning"},"content":[{"type":"paragraph","content":[{"type":"text","text":"Careful "},{"type":"status","attrs":{"text":"Sev 1","color":"red"}},{"type":"text","text":" on "},{"type":"date","attrs":{"date":"2026-11-13"}},{"type":"text","text":", "},{"type":"text","marks":[{"type":"strong"},{"type":"text_color","attrs":{"color":"teal"}}],"text":"bold"},{"type":"text","marks":[{"type":"text_color","attrs":{"color":"teal"}}],"text":" words"}]}]}]}`
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	back, err := markup.Write(got, nil)
	if again, _ := markup.Parse(back, r); err != nil || string(again) != want {
		t.Errorf("Write: %q %v", back, err)
	}
	for _, bad := range []string{"[[status:pink:x]]", "[[status:red:]]", "[[color:pink:x]]", "[[date:2026-02-30]]"} {
		if _, err := markup.Parse(bad, r); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

// FR-151.4: an image's alt with brackets or backslashes, or none, as the
// editor's uploads give it, reads back as Write wrote it.
func TestImageAltRoundTrip(t *testing.T) {
	for _, alt := range []string{"Diagram [draft]", "[", `C:\path\]`, ""} {
		doc := `{"type":"doc","content":[{"type":"image","attrs":{"imageId":"up-x","src":"/img/lib/up-x","alt":` + strconv.Quote(alt) + `}}]}`
		text, err := markup.Write([]byte(doc), nil)
		if err != nil {
			t.Fatal(err)
		}
		again, err := markup.ParseMode(text, nil, markup.Text)
		if err != nil {
			t.Fatal(err)
		}
		if string(again) != doc {
			t.Errorf("%q wrote %s, read back %s", alt, text, again)
		}
	}
	if _, err := markup.Parse("![](lib:up-x)", nil); err == nil {
		t.Error("Strict takes an image without alt text")
	}
}
