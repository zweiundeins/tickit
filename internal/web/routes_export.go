package web

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/docnodes"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/wiki"
)

// routesExport registers the exports that are no list's (FR-152): a page
// as Markdown, a read that writes nothing. The issue list's CSV is
// routes_issues.go's.
func (s *Server) routesExport() {
	s.get("GET /pages/{id}/markdown", http.HandlerFunc(s.pageMarkdown), "/pages/0192d000-0000-7000-8000-000000000001/markdown")
}

// pageMarkdown is a page's document as it is now, as CommonMark with
// GitHub's tables and task lists (docnodes.Markdown) under its title, for
// whoever may read the page; anyone else hears 404, as for a page that
// does not exist.
func (s *Server) pageMarkdown(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := people.Actor(ctx)
	var title, body string
	err := s.db.View(ctx, func(tx *sql.Tx) error {
		p, _, err := s.readable(ctx, tx, me, r.PathValue("id"))
		if err != nil {
			return err
		}
		title = p.Title
		h, err := wiki.HeadOf(ctx, tx, p.ID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		can, err := actorCan(ctx, tx, me)
		if err != nil {
			return err
		}
		res, err := resolveFaces(ctx, tx, docnodes.References(h.Doc), can)
		if err != nil {
			return err
		}
		body = docnodes.PageMarkdown(h.Doc, res)
		return nil
	})
	switch {
	case errors.Is(err, access.ErrNotFound):
		s.notFound(w, r)
		return
	case err != nil:
		s.fail(w, r, err)
		return
	}
	name := wiki.Slug(title)
	if name == "" {
		name = "page"
	}
	h := w.Header()
	h.Set("Content-Type", "text/markdown; charset=utf-8")
	h.Set("Content-Disposition", `attachment; filename="`+name+`.md"`)
	h.Set("Cache-Control", "private, no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	w.Write([]byte("# " + strings.TrimSpace(title) + "\n\n" + body))
}
