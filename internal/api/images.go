package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"net/http"
	"path"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/zweiundeins/lith-coedit/collab"
	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/access"
	"github.com/zweiundeins/tickit/internal/images"
	"github.com/zweiundeins/tickit/internal/people"
	"github.com/zweiundeins/tickit/internal/tabs"
	"github.com/zweiundeins/tickit/internal/tracker"
	"github.com/zweiundeins/tickit/internal/wiki"
)

// Images through the API (FR-151.16): a write asks for a one-time upload
// URL into a page or an issue's description, and the client PUTs the
// file's bytes to it without its bearer token, so an agent never sends an
// image through its tool calls. The URL's token is bound to the person,
// the target and an expiry, and stores one image (images.Upload) as the
// web upload of FR-85 does.

// ImageService is the images' part of the Service.
type ImageService interface {
	// CreateImageUpload makes a one-time upload URL into in's target.
	CreateImageUpload(ctx context.Context, c Caller, in ImageUploadIn) (ImageUpload, error)
	// PutImage stores the image an upload URL's token stands for: it
	// checks the token, then reads the body with body, converts it and
	// stores it as the token's person.
	PutImage(ctx context.Context, token string, at time.Time, body func() ([]byte, error)) (UploadedImage, error)
}

// UploadTTL is how long an upload URL works.
const UploadTTL = 10 * time.Minute

// UploadPath is the path of the upload URLs; the token is its query's.
const UploadPath = Prefix + "images/uploads"

// ImageUploadIn is the body of POST /api/v1/images/uploads.
type ImageUploadIn struct {
	Page  string `json:"page,omitempty"`  // a page's id, or
	Issue string `json:"issue,omitempty"` // an issue's key
	Name  string `json:"name"`            // the file on the client's side, for the curl line
	Alt   string `json:"alt,omitempty"`   // the name without its extension when empty
	// Site is the start of the URL: the -base-url, or the request's host.
	Site string `json:"-"`
}

// ImageUpload is a one-time upload URL and the markup of the image it
// will store.
type ImageUpload struct {
	URL     string    `json:"url"`
	Method  string    `json:"method"`
	Expires time.Time `json:"expires"`
	Curl    string    `json:"curl"`
	ID      string    `json:"id"`
	Markup  string    `json:"markup"`
}

// UploadedImage is what an upload URL answers.
type UploadedImage struct {
	ID     string `json:"id"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Markup string `json:"markup"`
}

// imageMarkup is the line that embeds an image: alt without brackets or
// line breaks, which the line's syntax cannot hold.
func imageMarkup(alt, id string) string {
	alt = strings.Map(func(r rune) rune {
		if r == '[' || r == ']' || unicode.IsControl(r) {
			return ' '
		}
		return r
	}, alt)
	alt = strings.Join(strings.Fields(alt), " ")
	if alt == "" {
		alt = "Image"
	}
	return "![" + alt + "](lib:" + id + ")"
}

// shellQuote quotes s for a POSIX shell.
func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func uploadHash(token string) []byte { h := sha256.Sum256([]byte(token)); return h[:] }

// CreateImageUpload is POST /api/v1/images/uploads: the right to edit the
// target is checked now, and again when the image arrives.
func (s *Svc) CreateImageUpload(ctx context.Context, c Caller, in ImageUploadIn) (ImageUpload, error) {
	if err := canWrite(c); err != nil {
		return ImageUpload{}, err
	}
	in.Page, in.Issue, in.Name = strings.TrimSpace(in.Page), strings.TrimSpace(in.Issue), strings.TrimSpace(in.Name)
	switch {
	case (in.Page == "") == (in.Issue == ""):
		return ImageUpload{}, writeInvalid("page", "Name a page by its id or an issue by its key, one of them.")
	case in.Name == "" || utf8.RuneCountInString(in.Name) > 500 || strings.ContainsFunc(in.Name, unicode.IsControl):
		return ImageUpload{}, writeInvalid("name", "The name is the file's name or path, 1 to 500 characters.")
	case utf8.RuneCountInString(in.Alt) > 500:
		return ImageUpload{}, writeInvalid("alt", "The alt text has at most 500 characters.")
	}
	alt := strings.TrimSpace(in.Alt)
	if alt == "" {
		base := path.Base(strings.ReplaceAll(in.Name, `\`, "/"))
		alt = strings.TrimSuffix(base, path.Ext(base))
	}
	b := make([]byte, 32)
	rand.Read(b)
	token := base64.RawURLEncoding.EncodeToString(b)
	id := images.NewID()
	by := callerBy(c)
	expires := by.At.Add(UploadTTL)
	markup := imageMarkup(alt, id)
	_, err := s.do(ctx, func(tx *writer.Tx) ([]byte, error) {
		kind, on, err := uploadTarget(tx, by.Actor, in.Page, in.Issue)
		if err != nil {
			return nil, err
		}
		if err := uploadGate(kind, by, on)(tx); err != nil {
			return nil, err
		}
		_, err = tx.Exec(`INSERT INTO api_uploads (hash, person_id, subject_kind, subject_id, image_id, markup, created_at, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			uploadHash(token), by.Actor.ID, kind, on, id, markup, by.At.UnixMilli(), expires.UnixMilli())
		return nil, err
	})
	if err != nil {
		return ImageUpload{}, err
	}
	u := strings.TrimRight(in.Site, "/") + UploadPath + "?token=" + token
	return ImageUpload{URL: u, Method: http.MethodPut, Expires: expires.UTC(), ID: id, Markup: markup,
		Curl: "curl -fsS -T " + shellQuote(in.Name) + " " + shellQuote(u)}, nil
}

// uploadTarget resolves an upload's page or issue as actor may read it.
func uploadTarget(tx *writer.Tx, actor people.Person, page, issue string) (kind, id string, err error) {
	if page != "" {
		id, err = resolvePage(tx.Context(), tx, actor, PageRef{ID: page})
		return images.OnPage, id, err
	}
	id, err = readableIssueID(tx, actor, issue)
	if errors.Is(err, access.ErrNotFound) {
		return "", "", notFound("The issue " + issue)
	}
	return images.OnIssue, id, err
}

// uploadGate checks in the writer that by may change the subject's
// document now, as its commits do (the web upload's check).
func uploadGate(kind string, by tabs.By, id string) func(tx *writer.Tx) error {
	return func(tx *writer.Tx) error {
		var err error
		if kind == images.OnPage {
			err = wiki.DocEditable(tx, by, id)
		} else {
			err = tracker.DescriptionEditable(tx, by, id)
		}
		if errors.Is(err, collab.ErrGone) {
			return &writer.Refusal{Msg: "This " + kind + " was removed."}
		}
		return err
	}
}

// ErrUploadToken is an upload URL whose token names nothing: the
// handler counts it against the address.
var ErrUploadToken = &Error{Status: http.StatusNotFound, Code: CodeNotFound, Message: "This upload URL is unknown."}

// convertWait is how long an upload waits for another one's conversion.
const convertWait = 20 * time.Second

type uploadRow struct {
	person, kind, on, image, markup string
	expires                         int64
	used                            sql.NullInt64
}

func (s *Svc) PutImage(ctx context.Context, token string, at time.Time, body func() ([]byte, error)) (UploadedImage, error) {
	if token == "" || len(token) > 100 {
		return UploadedImage{}, ErrUploadToken
	}
	hash := uploadHash(token)
	var row uploadRow
	err := s.db.R.QueryRowContext(ctx, `SELECT person_id, subject_kind, subject_id, image_id, markup, expires_at, used_at FROM api_uploads WHERE hash = ?`, hash).
		Scan(&row.person, &row.kind, &row.on, &row.image, &row.markup, &row.expires, &row.used)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return UploadedImage{}, ErrUploadToken
	case err != nil:
		return UploadedImage{}, err
	case row.used.Valid:
		return UploadedImage{}, &Error{Status: http.StatusGone, Code: CodeRefused, Message: "This upload URL was used already: ask for a new one."}
	case at.UnixMilli() >= row.expires:
		return UploadedImage{}, &Error{Status: http.StatusGone, Code: CodeRefused, Message: "This upload URL expired: ask for a new one."}
	}
	actor, err := s.uploader(ctx, row.person)
	if err != nil {
		return UploadedImage{}, err
	}
	data, err := body()
	if err != nil {
		return UploadedImage{}, err
	}
	wait, cancel := context.WithTimeout(ctx, convertWait)
	img, err := images.Process(wait, data)
	cancel()
	var ref *writer.Refusal
	switch {
	case errors.As(err, &ref) && ref.Msg == images.MsgBusy:
		return UploadedImage{}, &Error{Status: http.StatusServiceUnavailable, Code: CodeInternal, Message: ref.Msg, RetryAfter: 5 * time.Second}
	case errors.As(err, &ref):
		return UploadedImage{}, &Error{Status: http.StatusUnprocessableEntity, Code: CodeRefused, Message: ref.Msg}
	case err != nil:
		return UploadedImage{}, err
	}
	by := tabs.By{Actor: actor, Op: NewOp(), At: at}
	_, err = s.do(context.WithoutCancel(ctx), func(tx *writer.Tx) ([]byte, error) {
		res, err := tx.Exec(`UPDATE api_uploads SET used_at = ? WHERE hash = ? AND used_at IS NULL`, at.UnixMilli(), hash)
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil, &Error{Status: http.StatusGone, Code: CodeRefused, Message: "This upload URL was used already: ask for a new one."}
		}
		up := images.Upload{By: by, ID: row.image, Subject: row.kind, On: row.on, Image: img, Gate: uploadGate(row.kind, by, row.on), Uncapped: !s.demo}
		if err := up.Validate(); err != nil {
			return nil, err
		}
		return up.ApplyResult(tx)
	})
	if err != nil {
		return UploadedImage{}, err
	}
	return UploadedImage{ID: row.image, Width: img.Width, Height: img.Height, Markup: row.markup}, nil
}

// uploader is an upload URL's person as they are now: an account that was
// deactivated or erased since may not use it.
func (s *Svc) uploader(ctx context.Context, id string) (people.Person, error) {
	var status string
	err := s.db.R.QueryRowContext(ctx, `SELECT status FROM accounts WHERE person_id = ?`, id).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) || err == nil && status != "active" {
		return people.Person{}, &Error{Status: http.StatusForbidden, Code: CodeForbidden, Message: "The account of this upload URL is not active."}
	}
	if err != nil {
		return people.Person{}, err
	}
	p, err := people.Get(ctx, s.db.R, id)
	if err != nil {
		return people.Person{}, err
	}
	if p.Kind != people.Account {
		return people.Person{}, &Error{Status: http.StatusForbidden, Code: CodeForbidden, Message: "The account of this upload URL is not active."}
	}
	if !s.demo {
		p = p.OffDemo()
	}
	return p, nil
}

func init() {
	// An erased account's upload URLs go with it (NFR-27).
	people.RegisterEraser(func(tx *writer.Tx, person string) error {
		_, err := tx.Exec(`DELETE FROM api_uploads WHERE person_id = ?`, person)
		return err
	})
}
