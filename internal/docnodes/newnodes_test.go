package docnodes

import (
	"slices"
	"strings"
	"testing"

	"github.com/zweiundeins/prosemirror-go/adf"
)

func heading(level int, s string) string {
	return `{"type":"heading","attrs":{"level":` + string(rune('0'+level)) + `},"content":[` + text(s) + `]}`
}

// FR-82.1: headings of six levels, panels, statuses, a table of contents
// and text colours, as docs/editor.md's table writes them.
func TestRenderNewNodes(t *testing.T) {
	d := mustDoc(t, docOf(
		`{"type":"toc"}`,
		heading(1, "Intro"),
		heading(4, "Deep & <low>"),
		heading(6, "Sixth"),
		heading(2, "Intro"),
		`{"type":"panel","attrs":{"kind":"warning"},"content":[`+heading(3, "In a panel")+`,`+para+`]}`,
		`{"type":"paragraph","content":[{"type":"status","attrs":{"text":"In <review>","color":"blue"}},`+text("red", `{"type":"text_color","attrs":{"color":"red"}}`, strong)+`]}`,
	))
	want := `<nav class="doc-toc" aria-label="Contents"><ol><li><a href="#h-intro">Intro</a><ol><li><a href="#h-deep-low">Deep &amp; &lt;low&gt;</a><ol><li><a href="#h-sixth">Sixth</a></li></ol></li></ol><ol><li><a href="#h-intro-2">Intro</a><ol><li><a href="#h-in-a-panel">In a panel</a></li></ol></li></ol></li></ol></nav>` +
		`<h2 id="h-intro">Intro</h2><h5 id="h-deep-low">Deep &amp; &lt;low&gt;</h5><p role="heading" aria-level="7" id="h-sixth">Sixth</p><h3 id="h-intro-2">Intro</h3>` +
		`<div class="doc-panel" data-panel="warning" role="note" aria-label="Warning"><h4 id="h-in-a-panel">In a panel</h4><p>hi</p></div>` +
		`<p><span class="tk-lozenge doc-status" data-color="blue">In &lt;review&gt;</span><strong><span class="doc-color" data-color="red">red</span></strong></p>`
	if got := RenderHTML(d, nil); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got := RenderHTML(mustDoc(t, docOf(`{"type":"toc"}`, para)), nil); got != `<nav class="doc-toc" aria-label="Contents"><p class="doc-toc__empty">No headings yet</p></nav><p>hi</p>` {
		t.Errorf("empty toc: %s", got)
	}
	o := Outline(d)
	if len(o) != 5 || o[3] != (Heading{Level: 2, Text: "Intro", ID: "h-intro-2"}) {
		t.Errorf("outline %+v", o)
	}
}

// A toc renders again when a heading changes, and a heading when the
// one before it takes its id; other blocks stay cached.
func TestBlockCacheOutline(t *testing.T) {
	var c BlockCache
	render := func(blocks ...string) {
		t.Helper()
		d := mustDoc(t, docOf(blocks...))
		if got, want := c.Render(d, testResolver), RenderHTML(d, testResolver); got != want {
			t.Errorf("cache:\n got %s\nwant %s", got, want)
		}
	}
	render(`{"type":"toc"}`, heading(1, "A"), para, heading(1, "B"))
	render(`{"type":"toc"}`, heading(1, "A"), para, heading(1, "C"))
	render(`{"type":"toc"}`, heading(1, "C"), para, heading(1, "C"))
	render(`{"type":"toc"}`, heading(1, "D"), para, heading(1, "C"))
}

func TestMarkdownNewNodes(t *testing.T) {
	d := mustDoc(t, docOf(
		`{"type":"toc"}`,
		heading(1, "Plan"),
		heading(2, "Plan"),
		heading(6, "Six, *really*"),
		`{"type":"panel","attrs":{"kind":"success"},"content":[`+para+`,{"type":"bullet_list","content":[{"type":"list_item","content":[`+para+`]}]}]}`,
		`{"type":"paragraph","content":[{"type":"status","attrs":{"text":"DONE","color":"green"}},`+text(" red", `{"type":"text_color","attrs":{"color":"red"}}`)+`]}`,
	))
	want := "- [Plan](#plan)\n  - [Plan](#plan-1)\n    - [Six, \\*really\\*](#six-really)\n\n## Plan\n\n### Plan\n\n###### Six, \\*really\\*\n\n> [!TIP]\n> hi\n>\n> - hi\n\n\\[DONE\\] red\n"
	if got := PageMarkdown(d, nil); got != want {
		t.Errorf("markdown:\n%s\nwant\n%s", got, want)
	}
	if got, want := Text(d), "Plan\nPlan\nSix, *really*\nhi\nhi\nDONE red"; got != want {
		t.Errorf("Text: %q, want %q", got, want)
	}
}

// The lists of schema.json are the converter's: what an import gives
// passes the rules.
func TestLimitsMatchADF(t *testing.T) {
	lim := SchemaLimits()
	if !slices.Equal(lim.TextColors, adf.Colors) || !slices.Equal(lim.PanelKinds, adf.PanelKinds) || !slices.Equal(lim.StatusColors, adf.StatusColors) {
		t.Errorf("schema.json %v %v %v, adf %v %v %v", lim.TextColors, lim.PanelKinds, lim.StatusColors, adf.Colors, adf.PanelKinds, adf.StatusColors)
	}
}

// Two documents rendered together name their headings apart.
func TestHeadingIDsAs(t *testing.T) {
	d := mustDoc(t, docOf(`{"type":"toc"}`, heading(1, "Steps")))
	a := RenderHTML(d, As(DocName("d", "0192f0c4-7b1e-7cc3-9d2a-5f6e7a8b9c0d"), testResolver))
	b := RenderHTML(d, As(DocName("c", "0192f0c4-7b1e-7cc3-9d2a-5f6e7a8b9c0e"), nil))
	if !strings.Contains(a, `<h2 id="h-d-7a8b9c0d-steps">`) || !strings.Contains(a, `href="#h-d-7a8b9c0d-steps"`) || !strings.Contains(b, `<h2 id="h-c-7a8b9c0e-steps">`) {
		t.Errorf("ids:\n%s\n%s", a, b)
	}
	if o := OutlineAs(d, "p-x"); o[0].ID != "h-p-x-steps" {
		t.Errorf("OutlineAs %+v", o)
	}
}

// Dates and collapsible sections: their HTML, Markdown, text and rules.
func TestDateAndDetails(t *testing.T) {
	d := mustDoc(t, docOf(
		`{"type":"paragraph","content":[`+text("due ")+`,{"type":"date","attrs":{"date":"2026-11-13"}}]}`,
		`{"type":"details","attrs":{"summary":"Why <so>?","open":true},"content":[`+para+`]}`,
		`{"type":"details","content":[`+para+`]}`,
	))
	want := `<p>due <time class="doc-date" datetime="2026-11-13">13 Nov 2026</time></p>` +
		`<details class="doc-details" open=""><summary>Why &lt;so&gt;?</summary><div class="doc-details__body"><p>hi</p></div></details>` +
		`<details class="doc-details"><summary>Details</summary><div class="doc-details__body"><p>hi</p></div></details>`
	if got := RenderHTML(d, nil); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	md := "due 13 Nov 2026\n\n<details open>\n<summary>Why &lt;so&gt;?</summary>\n\nhi\n\n</details>\n\n<details>\n<summary>Details</summary>\n\nhi\n\n</details>\n"
	if got := Markdown(d, nil); got != md {
		t.Errorf("markdown:\n%q\nwant\n%q", got, md)
	}
	if got := Text(d); got != "due 13 Nov 2026\nhi\nhi\nWhy <so>?" {
		t.Errorf("Text: %q", got)
	}
	for doc, msg := range map[string]string{
		inPara(`{"type":"date","attrs":{"date":"2026-13-01"}}`):                                                     "A date is a day such as 2026-11-13.",
		inPara(`{"type":"date","attrs":{"date":"13.11.2026"}}`):                                                     "A date is a day such as 2026-11-13.",
		docOf(`{"type":"details","attrs":{"summary":"` + strings.Repeat("s", 201) + `"},"content":[` + para + `]}`): "A section's summary has at most 200 characters.",
		docOf(`{"type":"details","attrs":{"summary":"a\u0007"},"content":[` + para + `]}`):                          "A section's summary holds a control character.",
	} {
		if err := library.Check(nil, mustDoc(t, doc)); err == nil || err.Error() != msg {
			t.Errorf("%s: %v, want %q", doc, err, msg)
		}
	}
	if err := library.Check(nil, d); err != nil {
		t.Error(err)
	}
}

// PI-18: a private instance's pages hold 1 MB and 10,000 blocks, the
// demo's 200 KB and 2,000.
func TestPrivateLimits(t *testing.T) {
	d := mustDoc(t, docOf(strings.Repeat(`{"type":"horizontal_rule"},`, 2500)+para))
	if err := library.Check(nil, d); err == nil || err.Error() != "The page is at its limit of 2,000 blocks." {
		t.Errorf("demo: %v", err)
	}
	UsePrivateLimits(true)
	defer UsePrivateLimits(false)
	if l := SchemaLimits(); l.StoredBytes != 1<<20 || l.Blocks != 10000 || l.TableRows != 500 {
		t.Errorf("private limits %+v", l)
	}
	if err := library.Check(nil, d); err != nil {
		t.Errorf("private: %v", err)
	}
	big := mustDoc(t, docOf(strings.Repeat(`{"type":"code_block","content":[{"type":"text","text":"`+strings.Repeat("x", 1000)+`"}]},`, 1100)+para))
	if err := library.Check(nil, big); err == nil || err.Error() != "The page is at its limit of 1,024 KB." {
		t.Errorf("private, over 1 MB: %v", err)
	}
}
