package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/zweiundeins/lith/edge"

	"github.com/zweiundeins/tickit/internal/images"
	"github.com/zweiundeins/tickit/internal/people"
)

// The routes of the upload URLs (FR-151.16).

// uploadLimits bound the PUTs of an address: a rate, and a wait after
// tokens that name nothing, as the Gate waits after bad bearer tokens.
type uploadLimits struct {
	puts  *edge.Limiter
	fails *people.Lockout
}

func newUploadLimits() uploadLimits {
	return uploadLimits{puts: edge.NewLimiter(0.5, 20), fails: people.NewLockout()}
}

func (h *Handler) registerImages() {
	// The answer holds the URL's token, so it is never kept.
	h.writeWith("POST "+UploadPath, ClassCreate, false, h.createUpload)
	h.routes = append(h.routes, "PUT "+UploadPath)
	h.mux.HandleFunc("PUT "+UploadPath, h.putImage)
}

func (h *Handler) createUpload(ctx context.Context, r *http.Request, c Caller, body []byte) Reply {
	var in ImageUploadIn
	if err := decode(body, &in); err != nil {
		return ReplyOf(0, nil, err)
	}
	in.Site = h.site(r)
	u, err := h.svc.CreateImageUpload(ctx, c, in)
	return ReplyOf(http.StatusCreated, u, err)
}

// site is the start of the URLs the API makes: the -base-url, else the
// request's host (FR-151.15).
func (h *Handler) site(r *http.Request) string {
	if h.baseURL != "" {
		return h.baseURL
	}
	scheme := "http"
	if h.secure || r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// putImage is PUT /api/v1/images/uploads?token=: the token in the query
// alone authenticates it, and the request log writes the path without it.
func (h *Handler) putImage(w http.ResponseWriter, r *http.Request) {
	addr, now := edge.ClientKey(r), h.now()
	if !h.uploads.puts.Allow(addr, 1, now) {
		h.fail(w, &Error{Status: http.StatusTooManyRequests, Code: CodeRateLimited, Message: "Too many uploads. Wait a moment.", RetryAfter: 2 * time.Second})
		return
	}
	read := func() ([]byte, error) {
		body, err := edge.Upload(w, r, edge.UploadLimits{Max: images.MaxBytes})
		if err != nil {
			h.log.Debug("upload deadlines", "err", err) // the body, still capped, reads without them
		}
		b, err := io.ReadAll(body)
		switch {
		case edge.TooLarge(err):
			return nil, &Error{Status: http.StatusRequestEntityTooLarge, Code: CodeRefused, Message: images.MsgTooLarge}
		case err != nil:
			return nil, invalid("", "The body did not arrive.")
		}
		return b, nil
	}
	img, err := h.svc.PutImage(r.Context(), r.URL.Query().Get("token"), now, read)
	// A valid URL passes whatever the address did, as a bearer token does (FR-153.8).
	if errors.Is(err, ErrUploadToken) {
		if h.uploads.fails.Locked(addr, now) {
			err = &Error{Status: http.StatusTooManyRequests, Code: CodeRateLimited, Message: "Too many requests with upload URLs that do not work.", RetryAfter: BlockedWait}
		} else {
			h.uploads.fails.Fail(addr, now)
		}
	}
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, img)
}
