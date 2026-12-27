package web

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"log/slog"
	"net/http"

	"github.com/a-h/templ"
	"github.com/zweiundeins/lith/edge"

	"github.com/zweiundeins/tickit/internal/views"
)

type requestIDKey struct{}

// withRequestID gives every request an id of its own: the error page
// shows it, and the log's line of the panic names it (requestIDs).
func withRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b := make([]byte, 6)
		rand.Read(b)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestIDKey{}, hex.EncodeToString(b))))
	})
}

// RequestID is the request's id, "" outside withRequestID.
func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

// requestIDs adds the request's id to the lines of a log.
type requestIDs struct{ slog.Handler }

func (h requestIDs) Handle(ctx context.Context, r slog.Record) error {
	if id := RequestID(ctx); id != "" {
		r.AddAttrs(slog.String("request", id))
	}
	return h.Handler.Handle(ctx, r)
}

func (h requestIDs) WithAttrs(as []slog.Attr) slog.Handler {
	return requestIDs{h.Handler.WithAttrs(as)}
}

func (h requestIDs) WithGroup(name string) slog.Handler { return requestIDs{h.Handler.WithGroup(name)} }

// recoverPages turns a panic into a 500, logged with its stack and the
// request's id as before; a page load gets tickit's error page
// (errorPage), anything else the bare status.
func (s *Server) recoverPages(next http.Handler) http.Handler {
	return withRequestID(edge.RecoverWith(requestLog(slog.New(requestIDs{s.log.Handler()})), next, edge.RecoverOptions{Page: s.errorPage}))
}

// errorPage is the document of a page whose handler panicked: the
// shell, a short message, a link home and the request's id. It reads only
// what the shell reads; if that fails too, it writes nothing, and the
// answer is the bare 500.
func (s *Server) errorPage(w http.ResponseWriter, r *http.Request) {
	var buf bytes.Buffer
	err := s.db.View(r.Context(), func(tx *sql.Tx) error {
		shell, err := s.shell(r, tx, Page{Title: "Something went wrong", Create: templ.NopComponent})
		if err != nil {
			return err
		}
		return views.Layout(shell).Render(templ.WithChildren(r.Context(), views.ServerError(RequestID(r.Context()))), &buf)
	})
	if err != nil {
		s.log.Error("the error page failed", "path", r.URL.Path, "err", err)
		return
	}
	writeDocument(w, http.StatusInternalServerError, buf.Bytes())
}
