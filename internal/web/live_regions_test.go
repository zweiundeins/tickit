package web_test

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"

	"github.com/zweiundeins/tickit/internal/demo"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/web/webtest"
	"github.com/zweiundeins/tickit/internal/wiki"
)

// NFR-48 (lith v0.5.12's rule of live regions): a live region is on the
// page from the start, empty, and its text changes. One shown with its
// text (itself or a part around it hidden, data-show, display: none) or
// inserted by a frame with its text is often silent. Every page of the
// seeded demo, as a site admin sees it, and the first frames of its views.
func TestLiveRegionsOnThePage(t *testing.T) {
	st := wikiStore()
	e := webtest.StartWith(t, webtest.Options{Store: st})
	if _, err := demo.Seed(context.Background(), e.W, e.Server.Demo().Content(), time.Now(), 1); err != nil {
		t.Fatal(err)
	}
	e.Account(t, "ada@example.com", "correct horse battery", people.Admin)
	c := webtest.Client(t)
	e.Login(t, c, "ada@example.com", "correct horse battery")
	var page, space, title string
	e.DB.R.QueryRow(`SELECT p.id, s.key, p.title FROM pages p JOIN spaces s ON s.id = p.space_id WHERE p.state = 'current' ORDER BY p.title LIMIT 1`).Scan(&page, &space, &title)
	urls := []string{"/", "/projects", "/projects/WEB/board", "/projects/WEB/backlog", "/projects/WEB/settings", "/projects/WEB/activity",
		"/WEB-3", "/issues", "/filters", "/search?q=checkout", "/moderation", "/admin", "/dashboards", "/spaces",
		wiki.PageURL(space, page, title), "/spaces/" + space + "/pages/" + page + "/edit", "/spaces/" + space + "/trash", "/account", "/privacy", "/design"}
	viewsRe := regexp.MustCompile(`_views: "([^"]*)"`)
	for i, u := range urls {
		code, doc := webtest.Get(t, c, e.URL+u)
		if code >= 300 {
			t.Errorf("%s: %d", u, code)
			continue
		}
		ids := map[string]bool{}
		for _, bad := range liveRegions(t, doc, ids, nil) {
			t.Errorf("%s: %s", u, bad)
		}
		m := viewsRe.FindStringSubmatch(doc)
		if m == nil || m[1] == "" {
			continue
		}
		events, stop := webtest.Open(t, c, e.URL+"/stream?tab=lr"+string(rune('a'+i))+"&v="+m[1], nil)
		deadline := time.After(time.Second)
	read:
		for {
			select {
			case ev, ok := <-events:
				if !ok {
					break read
				}
				for _, bad := range liveRegions(t, frameHTML(ev), nil, ids) {
					t.Errorf("%s, a frame: %s", u, bad)
				}
			case <-deadline:
				break read
			}
		}
		stop()
	}
}

// frameHTML is the elements an SSE event patches, or "".
func frameHTML(ev string) string {
	var b strings.Builder
	for line := range strings.Lines(ev) {
		if el, ok := strings.CutPrefix(strings.TrimRight(line, "\n"), "data: elements "); ok {
			b.WriteString(el)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// liveRegions lists the live regions of doc that break the rule. It fills
// ids with the regions' ids when ids is set (a document); with known set
// (a frame), a region with text whose id the document did not hold was
// inserted with it.
func liveRegions(t *testing.T, doc string, ids, known map[string]bool) []string {
	t.Helper()
	root, err := html.Parse(strings.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	attr := func(n *html.Node, k string) (string, bool) {
		for _, a := range n.Attr {
			if a.Key == k {
				return a.Val, true
			}
		}
		return "", false
	}
	live := func(n *html.Node) bool {
		role, _ := attr(n, "role")
		l, _ := attr(n, "aria-live")
		return role == "status" || role == "alert" || role == "log" || l == "polite" || l == "assertive"
	}
	// hiddenBy is what hides n while the page loads, and the expression
	// that shows it: "" for a part shown by the person (a form, a tab),
	// which a region inside may well be in.
	hiddenBy := func(n *html.Node) (how, show string) {
		show, _ = attr(n, "data-show")
		if h, ok := attr(n, "data-attr:hidden"); ok {
			show += " " + h
		}
		if _, ok := attr(n, "hidden"); ok {
			return "hidden", show
		}
		if show != "" {
			return "data-show", show
		}
		if s, ok := attr(n, "style"); ok && strings.Contains(strings.ReplaceAll(s, " ", ""), "display:none") {
			return "display: none", show
		}
		return "", ""
	}
	signalRe := regexp.MustCompile(`\$[\w.]+`)
	// texts are the signals a region's text comes from, its own and its
	// parts'.
	var texts func(n *html.Node) []string
	texts = func(n *html.Node) []string {
		var out []string
		if n.Type == html.ElementNode {
			if v, ok := attr(n, "data-text"); ok {
				out = signalRe.FindAllString(v, -1)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			out = append(out, texts(c)...)
		}
		return out
	}
	// showsWithText: the part around the region shows with the signals its
	// text comes from, or by a script (hidden with no expression).
	showsWithText := func(show string, text []string) bool {
		if strings.TrimSpace(show) == "" {
			return true
		}
		for _, s := range signalRe.FindAllString(show, -1) {
			for _, t := range text {
				if s == t || strings.HasPrefix(s, t+".") || strings.HasPrefix(t, s+".") {
					return true
				}
			}
		}
		return false
	}
	var text func(*html.Node) string
	text = func(n *html.Node) string {
		if n.Type == html.TextNode {
			return n.Data
		}
		var b strings.Builder
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			b.WriteString(text(c))
		}
		return b.String()
	}
	describe := func(n *html.Node) string {
		var b strings.Builder
		b.WriteString("<" + n.Data)
		for _, a := range n.Attr {
			if a.Key == "id" || a.Key == "class" || a.Key == "role" || a.Key == "aria-live" {
				b.WriteString(" " + a.Key + "=" + a.Val)
			}
		}
		return b.String() + ">"
	}
	type cover struct{ how, show string }
	var walk func(n *html.Node, covers []cover)
	walk = func(n *html.Node, covers []cover) {
		if n.Type == html.ElementNode {
			if n.Data == "template" {
				return
			}
			if how, show := hiddenBy(n); how != "" {
				covers = append(covers[:len(covers):len(covers)], cover{how + " on " + describe(n), show})
			}
			if live(n) {
				id, _ := attr(n, "id")
				if ids != nil && id != "" {
					ids[id] = true
				}
				hidden := ""
				written := strings.TrimSpace(text(n)) != "" // text from the start: shown with it
				for _, c := range covers {
					if written || showsWithText(c.show, texts(n)) {
						hidden = c.how
					}
				}
				switch {
				case hidden != "":
					out = append(out, describe(n)+" is a live region shown by "+hidden)
				case known != nil && strings.TrimSpace(text(n)) != "" && (id == "" || !known[id]):
					out = append(out, describe(n)+" comes in a frame with its text: "+strings.TrimSpace(text(n)))
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, covers)
		}
	}
	walk(root, nil)
	return out
}
