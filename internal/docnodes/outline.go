package docnodes

import (
	"crypto/sha256"
	"strconv"
	"strings"
	"unicode"

	"github.com/zweiundeins/prosemirror-go"
)

// Heading is a heading of a document's outline.
type Heading struct {
	Level int
	Text  string
	// ID is the id of the heading's element: h-, the document's name when
	// it is rendered As one and a hyphen, and a slug of its text, with -2,
	// -3 for the second and third of the same text.
	ID string
}

// Outline returns the document's headings in document order, wherever
// they are, with the ids RenderHTML gives their elements; a toc lists
// them.
func Outline(d prosemirror.Doc) []Heading { return newOutline(d, "").list }

// OutlineAs is Outline with the ids of a document rendered As doc.
func OutlineAs(d prosemirror.Doc, doc string) []Heading { return newOutline(d, doc).list }

// MaxTocs is how many tables of contents of a document list its
// headings; the ones after them say so instead, so that a document's HTML
// grows with its tocs and headings added, not multiplied.
const MaxTocs = 3

// MaxIssueLists is how many issue lists of a document show their rows;
// the ones after them show their filter, so a render runs at most this
// many searches.
const MaxIssueLists = 20

// outline is a document's headings for one render: their ids by node,
// a key of the whole list for the BlockCache of a toc, and the tocs and
// issue lists past their caps.
type outline struct {
	list []Heading
	ids  map[*prosemirror.Node]string
	key  string
	over map[*prosemirror.Node]bool
}

func newOutline(d prosemirror.Doc, doc string) *outline {
	prefix := "h-"
	if doc != "" {
		prefix = "h-" + doc + "-"
	}
	o := &outline{ids: map[*prosemirror.Node]string{}, over: map[*prosemirror.Node]bool{}}
	if d == nil {
		return o
	}
	used := map[string]bool{}
	next := map[string]int{} // the suffix to try first for a slug
	tocs, lists := 0, 0
	key := sha256.New()
	d.Descendants(func(n *prosemirror.Node, _ int, _ *prosemirror.Node, _ int) bool {
		switch n.Type().Name() {
		case "toc":
			// A node may sit in a document more than once: past the cap
			// at any place, it is past the cap at every place.
			if tocs++; tocs > MaxTocs {
				o.over[n] = true
			}
			return false
		case "issue_list":
			if lists++; lists > MaxIssueLists {
				o.over[n] = true
			}
			return false
		case "heading":
		default:
			return !n.Type().InlineContent()
		}
		if _, seen := o.ids[n]; seen {
			return false
		}
		text := headingText(n)
		base := prefix + slug(text)
		id := base
		if used[id] {
			i := max(next[base], 2)
			for used[base+"-"+strconv.Itoa(i)] {
				i++
			}
			id = base + "-" + strconv.Itoa(i)
			next[base] = i + 1
		}
		used[id] = true
		l := headingLevel(n)
		o.ids[n] = id
		o.list = append(o.list, Heading{Level: l, Text: text, ID: id})
		key.Write([]byte(strconv.Itoa(l) + id + "\x00" + text + "\x00"))
		return false
	})
	o.key = string(key.Sum(nil))
	return o
}

// past reports whether a toc or an issue list is past its cap.
func (o *outline) past(n *prosemirror.Node) bool { return o != nil && o.over[n] }

// id is the id of a heading's element: from the outline when the render
// has one, else from the heading's own text.
func (o *outline) id(n *prosemirror.Node) string {
	if o != nil {
		if id, ok := o.ids[n]; ok {
			return id
		}
	}
	return "h-" + slug(headingText(n))
}

func headingLevel(n *prosemirror.Node) int {
	l, _ := n.AttrInt("level")
	return min(max(l, 1), 6)
}

// headingText is a heading's text on one line, its atoms as Text writes
// them.
func headingText(n *prosemirror.Node) string {
	return strings.Join(strings.Fields(n.TextBetween(0, n.Content().Size(), " ", leaves.Leaf)), " ")
}

// slug is text in lower case with each run of characters other than
// letters and digits as one hyphen, at most 60 characters; "section"
// when nothing is left. The editor's toc writes the same (editor/src/schema.js).
func slug(text string) string {
	var b strings.Builder
	dash, n := false, 0
	for _, r := range strings.ToLower(text) {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			dash = true
			continue
		}
		if dash && n > 0 {
			b.WriteByte('-')
			n++
		}
		dash = false
		b.WriteRune(r)
		if n++; n >= 60 {
			break
		}
	}
	if b.Len() == 0 {
		return "section"
	}
	return b.String()
}

// tocHTML writes a toc's list: a nested <ol> of links to the headings,
// a deeper level inside the item before it.
func tocHTML(w *writer, hs []Heading) {
	if len(hs) == 0 {
		w.Raw(`<p class="doc-toc__empty">No headings yet</p>`)
		return
	}
	var stack []int
	for _, h := range hs {
		switch {
		case len(stack) == 0:
			w.Raw("<ol>")
			stack = append(stack, h.Level)
		case h.Level > stack[len(stack)-1]:
			w.Raw("<ol>")
			stack = append(stack, h.Level)
		default:
			for len(stack) > 1 && h.Level < stack[len(stack)-1] {
				w.Raw("</li></ol>")
				stack = stack[:len(stack)-1]
			}
			if h.Level > stack[len(stack)-1] {
				w.Raw("<ol>")
				stack = append(stack, h.Level)
			} else {
				w.Raw("</li>")
			}
		}
		w.Raw(`<li><a href="#`)
		w.Text(h.ID)
		w.Raw(`">`)
		w.Text(h.Text)
		w.Raw(`</a>`)
	}
	for range stack {
		w.Raw("</li></ol>")
	}
}
