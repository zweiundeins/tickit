package web_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"

	"github.com/zweiundeins/tickit/internal/demo"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/web/webtest"
	"github.com/zweiundeins/tickit/internal/wiki"
)

// lith v0.6.2: no data-signals on a page declares the signal of a
// text field, textarea or number field: data-bind makes it from the field,
// with what was typed before Datastar ran, which a declared value would
// overwrite. Every page of the seeded demo as a site admin sees it, the
// login page, and the account page of a private instance with tokens.
func TestFieldsKeepEarlyInput(t *testing.T) {
	st := wikiStore()
	e := webtest.StartWith(t, webtest.Options{Store: st})
	if _, err := demo.Seed(context.Background(), e.W, e.Server.Demo().Content(), time.Now(), 1); err != nil {
		t.Fatal(err)
	}
	guest := webtest.Client(t)
	checkEarlyInput(t, guest, e.URL, "/login")
	e.Account(t, "ada@example.com", "correct horse battery", people.Admin)
	c := webtest.Client(t)
	e.Login(t, c, "ada@example.com", "correct horse battery")
	var page, space, title, dash string
	e.DB.R.QueryRow(`SELECT p.id, s.key, p.title FROM pages p JOIN spaces s ON s.id = p.space_id WHERE p.state = 'current' ORDER BY p.title LIMIT 1`).Scan(&page, &space, &title)
	e.DB.R.QueryRow(`SELECT id FROM dashboards LIMIT 1`).Scan(&dash)
	urls := []string{"/", "/projects", "/projects/WEB", "/projects/WEB/board", "/projects/WEB/backlog", "/projects/WEB/settings", "/projects/WEB/people",
		"/WEB-3", "/issues", "/filters", "/search?q=checkout", "/moderation", "/admin", "/admin/categories", "/dashboards", "/spaces",
		"/spaces/" + space, "/spaces/" + space + "/settings", wiki.PageURL(space, page, title), "/spaces/" + space + "/pages/" + page + "/edit",
		"/spaces/" + space + "/pages/" + page + "/history", "/spaces/" + space + "/trash", "/account", "/privacy"}
	if dash != "" {
		urls = append(urls, "/dashboards/"+dash)
	}
	for _, u := range urls {
		checkEarlyInput(t, c, e.URL, u)
	}

	p := webtest.StartWith(t, webtest.Options{Private: true, API: true})
	p.Account(t, "ada@example.com", "correct horse battery", people.Admin)
	pc := webtest.Client(t)
	p.Login(t, pc, "ada@example.com", "correct horse battery")
	checkEarlyInput(t, pc, p.URL, "/account")
}

func checkEarlyInput(t *testing.T, c *http.Client, base, u string) {
	t.Helper()
	code, doc := webtest.Get(t, c, base+u)
	if code >= 300 {
		t.Errorf("%s: %d", u, code)
		return
	}
	root, err := html.Parse(strings.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}
	declared := map[string]bool{}
	var fields []string
	for n := range root.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		bind := ""
		for _, a := range n.Attr {
			switch {
			case a.Key == "data-signals" || a.Key == "data-signals__ifmissing":
				signalPaths(a.Val, "", declared)
			case strings.HasPrefix(a.Key, "data-signals:"):
				name, _, _ := strings.Cut(strings.TrimPrefix(a.Key, "data-signals:"), "__")
				signalPaths(a.Val, name, declared)
			case a.Key == "data-bind":
				bind = a.Val
			}
		}
		if bind != "" && textField(n) {
			fields = append(fields, bind)
		}
	}
	if len(fields) == 0 && u == "/login" {
		t.Errorf("%s: no field binds a signal", u)
	}
	for _, f := range fields {
		if declared[strings.TrimPrefix(f, "$")] {
			t.Errorf("%s: data-signals declares %s, which a text field binds", u, f)
		}
	}
}

// textField reports whether n is a field whose text data-bind takes as the
// signal's first value: a textarea or an input that takes text or a number.
func textField(n *html.Node) bool {
	if n.Data == "textarea" {
		return true
	}
	if n.Data != "input" {
		return false
	}
	for _, a := range n.Attr {
		if a.Key == "type" {
			switch a.Val {
			case "text", "search", "email", "password", "number", "url", "tel":
				return true
			}
			return false
		}
	}
	return true
}

// signalPaths adds the dotted paths of the leaves of the object literal
// src, under prefix, to out. Values other than objects are skipped as
// expressions; keys may be quoted, as from json.Marshal.
func signalPaths(src, prefix string, out map[string]bool) {
	p := &litParser{s: src}
	p.value(prefix, out)
}

type litParser struct {
	s string
	i int
}

func (p *litParser) ws() {
	for p.i < len(p.s) && strings.ContainsRune(" \t\r\n", rune(p.s[p.i])) {
		p.i++
	}
}

func (p *litParser) value(path string, out map[string]bool) {
	p.ws()
	if p.i < len(p.s) && p.s[p.i] == '{' {
		p.object(path, out)
		return
	}
	// A number field's signal is declared from the field, which keeps
	// what was typed: data-bind would make 0 of an empty one.
	if path != "" && !strings.HasPrefix(p.s[p.i:], "document.getElementById(") {
		out[path] = true
	}
	depth := 0
	for p.i < len(p.s) {
		switch ch := p.s[p.i]; ch {
		case '\'', '"', '`':
			p.str()
			continue
		case '(', '[', '{':
			depth++
		case ')', ']':
			depth--
		case '}':
			if depth == 0 {
				return
			}
			depth--
		case ',':
			if depth == 0 {
				return
			}
		}
		p.i++
	}
}

func (p *litParser) object(path string, out map[string]bool) {
	p.i++ // {
	for {
		p.ws()
		if p.i >= len(p.s) {
			return
		}
		if p.s[p.i] == '}' {
			p.i++
			return
		}
		var key string
		if q := p.s[p.i]; q == '\'' || q == '"' {
			start := p.i
			p.str()
			key = p.s[start+1 : p.i-1]
		} else {
			start := p.i
			for p.i < len(p.s) && p.s[p.i] != ':' && !strings.ContainsRune(" \t\r\n", rune(p.s[p.i])) {
				p.i++
			}
			key = p.s[start:p.i]
		}
		p.ws()
		if p.i >= len(p.s) || p.s[p.i] != ':' {
			return // not a literal this parser reads
		}
		p.i++
		sub := key
		if path != "" {
			sub = path + "." + key
		}
		p.value(sub, out)
		p.ws()
		if p.i < len(p.s) && p.s[p.i] == ',' {
			p.i++
		}
	}
}

// str skips a quoted string, escapes included.
func (p *litParser) str() {
	q := p.s[p.i]
	for p.i++; p.i < len(p.s); p.i++ {
		switch p.s[p.i] {
		case '\\':
			p.i++
		case q:
			p.i++
			return
		}
	}
}
