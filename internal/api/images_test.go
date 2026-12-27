package api_test

import (
	"bytes"
	"crypto/sha256"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zweiundeins/lith/writer"

	"github.com/zweiundeins/tickit/internal/api"
	"github.com/zweiundeins/tickit/internal/images"
)

// testImage is a small generated image, as PNG or as JPEG.
func testImage(t *testing.T, asJPEG bool) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 24, 16))
	for x := range 24 {
		for y := range 16 {
			img.Set(x, y, color.RGBA{uint8(x * 10), uint8(y * 15), 90, 255})
		}
	}
	var b bytes.Buffer
	var err error
	if asJPEG {
		err = jpeg.Encode(&b, img, nil)
	} else {
		err = png.Encode(&b, img)
	}
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// uploadURL asks for an upload URL and answers it.
func (w *world) uploadURL(token, body string) api.ImageUpload {
	w.t.Helper()
	var u api.ImageUpload
	w.want(201, &u, "POST", "/api/v1/images/uploads", token, body)
	return u
}

// put sends an upload URL the bytes, without a bearer token.
func (w *world) put(u api.ImageUpload, data []byte) (int, string) {
	w.t.Helper()
	pu, err := url.Parse(u.URL)
	if err != nil {
		w.t.Fatal(err)
	}
	res, body := w.call("PUT", pu.RequestURI(), "", string(data))
	return res.StatusCode, body
}

// FR-151.16: an upload URL into a page, as its editor asks for it: the
// curl line and markup, a PUT without a bearer token that stores the
// image once, an append that embeds it, and the page that shows it.
func TestAPIImageUploadPage(t *testing.T) {
	w := pageWorld(t)
	u := w.uploadURL(tokOwner, `{"page":"`+w.ids["plans"]+`","name":"shots/The board.png"}`)
	if !strings.HasPrefix(u.URL, w.e.URL+"/api/v1/images/uploads?token=") || u.Method != "PUT" || !images.IsUpload(u.ID) ||
		u.Markup != "![The board](lib:"+u.ID+")" || u.Curl != "curl -fsS -T 'shots/The board.png' '"+u.URL+"'" {
		t.Fatalf("the upload URL: %+v", u)
	}
	if d := time.Until(u.Expires); d < 9*time.Minute || d > 10*time.Minute {
		t.Errorf("expires in %v", d)
	}
	sum := sha256.Sum256([]byte(strings.Split(u.URL, "token=")[1]))
	var n int
	w.e.DB.R.QueryRow(`SELECT count(*) FROM api_uploads WHERE hash = ?`, sum[:]).Scan(&n)
	if n != 1 {
		t.Error("NFR-08: the token is not stored as its hash")
	}
	status, body := w.put(u, testImage(t, false))
	if status != 201 || !strings.Contains(body, `"markup":"![The board](lib:`+u.ID+`)"`) || !strings.Contains(body, `"width":24`) {
		t.Fatalf("PUT: %d %s", status, body)
	}
	if status, body := w.put(u, testImage(t, false)); status != 410 || errorOf(t, body).Code != api.CodeRefused {
		t.Errorf("a used URL: %d %s", status, body)
	}
	var page api.Page
	w.want(200, nil, "POST", "/api/v1/pages/"+w.ids["plans"]+"/append", tokOwner, `{"body":"Before.\n\n`+u.Markup+`"}`)
	w.get("/api/v1/pages/"+w.ids["plans"], tokOwner, 200, &page)
	if !strings.Contains(page.Body, u.Markup) || !strings.Contains(page.BodyMarkdown, "/img/lib/"+u.ID) {
		t.Errorf("the page: %q %q", page.Body, page.BodyMarkdown)
	}
	if code, _ := w.call("GET", "/img/lib/"+u.ID, "", ""); code.StatusCode == 404 {
		t.Error("the image is not served")
	}

	// A reader of the space may not add images; a read-only token none.
	res, body := w.call("POST", "/api/v1/images/uploads", tokMember, `{"page":"`+w.ids["plans"]+`","name":"a.png"}`)
	if res.StatusCode != 403 {
		t.Errorf("a reader's upload URL: %d %s", res.StatusCode, body)
	}
	if res, body := w.call("POST", "/api/v1/images/uploads", tokOther, `{"page":"`+w.ids["plans"]+`","name":"a.png"}`); res.StatusCode != 404 {
		t.Errorf("an upload URL into a page other may not read: %d %s", res.StatusCode, body)
	}
	if res, _ := w.call("POST", "/api/v1/images/uploads", tokReadOnly, `{"page":"`+w.ids["plans"]+`","name":"a.png"}`); res.StatusCode != 403 {
		t.Errorf("a read-only token: %d", res.StatusCode)
	}
	for _, bad := range []string{`{"name":"a.png"}`, `{"page":"x","issue":"OPN-1","name":"a.png"}`, `{"page":"x"}`} {
		if res, body := w.call("POST", "/api/v1/images/uploads", tokOwner, bad); res.StatusCode != 400 {
			t.Errorf("%s: %d %s", bad, res.StatusCode, body)
		}
	}
	// The limits count characters, as the messages say (K24).
	w.uploadURL(tokOwner, `{"page":"`+w.ids["plans"]+`","name":"`+strings.Repeat("ä", 400)+`.png","alt":"`+strings.Repeat("ü", 500)+`"}`)
	if res, body := w.call("POST", "/api/v1/images/uploads", tokOwner, `{"page":"`+w.ids["plans"]+`","name":"a.png","alt":"`+strings.Repeat("a", 501)+`"}`); res.StatusCode != 400 {
		t.Errorf("an alt of 501 characters: %d %s", res.StatusCode, body)
	}
	// The answer holds a secret: a key never answers it again.
	in := `{"page":"` + w.ids["plans"] + `","name":"a.png"}`
	a, b := w.uploadURL(tokOwner, in), api.ImageUpload{}
	w.want(201, &b, "POST", "/api/v1/images/uploads", tokOwner, in, "Idempotency-Key", "k1")
	res = w.want(201, &a, "POST", "/api/v1/images/uploads", tokOwner, in, "Idempotency-Key", "k1")
	if a.URL == b.URL || res.Header.Get("Idempotent-Replayed") != "" {
		t.Error("an upload URL kept for its key")
	}
}

// FR-151.16: into an issue's description; a file that is not an image, or
// too large, leaves the URL to try again.
func TestAPIImageUploadIssue(t *testing.T) {
	w := newWorld(t, worldOptions{})
	u := w.uploadURL(tokOwner, `{"issue":"opn-2","name":"board.jpg","alt":"The [new] board"}`)
	if u.Markup != "![The new board](lib:"+u.ID+")" {
		t.Errorf("markup %q", u.Markup)
	}
	if status, body := w.put(u, []byte("GIF89a not an image at all")); status != 422 || errorOf(t, body).Message != images.MsgFormat {
		t.Errorf("a GIF: %d %s", status, body)
	}
	if status, body := w.put(u, bytes.Repeat([]byte{0xff}, images.MaxBytes+1)); status != 413 {
		t.Errorf("a file too large: %d %s", status, body)
	}
	if status, body := w.put(u, testImage(t, true)); status != 201 {
		t.Fatalf("PUT: %d %s", status, body)
	}
	w.want(200, nil, "PATCH", "/api/v1/issues/OPN-2", tokOwner, `{"description":"Some text\n\n`+u.Markup+`"}`)
	var is api.Issue
	w.get("/api/v1/issues/OPN-2", tokOwner, 200, &is)
	if !strings.Contains(is.Description, u.Markup) {
		t.Errorf("the description: %q", is.Description)
	}
	// other reads OPN but SEC not.
	if res, _ := w.call("POST", "/api/v1/images/uploads", tokOther, `{"issue":"SEC-1","name":"a.png"}`); res.StatusCode != 404 {
		t.Errorf("an issue other may not read: %d", res.StatusCode)
	}
	if status, body := w.call("PUT", "/api/v1/images/uploads?token=nothing", "", "x"); status.StatusCode != 404 {
		t.Errorf("an unknown token: %d %s", status.StatusCode, body)
	}
}

// FR-151.16: an upload URL expires after UploadTTL, and stops working for
// a person deactivated since.
func TestAPIImageUploadExpires(t *testing.T) {
	var mu sync.Mutex
	now := time.Now()
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	w := newWorld(t, worldOptions{now: clock})
	u := w.uploadURL(tokOwner, `{"issue":"OPN-2","name":"a.png"}`)
	v := w.uploadURL(tokOwner, `{"issue":"OPN-2","name":"b.png"}`)
	mu.Lock()
	now = now.Add(api.UploadTTL)
	mu.Unlock()
	if status, body := w.put(u, testImage(t, false)); status != 410 || !strings.Contains(body, "expired") {
		t.Errorf("an expired URL: %d %s", status, body)
	}
	mu.Lock()
	now = now.Add(-time.Minute)
	mu.Unlock()
	w.e.Do(t, writer.Func(func(tx *writer.Tx) error {
		_, err := tx.Exec(`UPDATE accounts SET status = 'inactive' WHERE person_id = ?`, w.p["owner"].ID)
		return err
	}))
	if status, body := w.put(v, testImage(t, false)); status != 403 {
		t.Errorf("a deactivated person's URL: %d %s", status, body)
	}
}

// FR-151.16, FR-153.8: upload URLs that do not work make the address wait,
// but a valid URL from it still uploads.
func TestAPIImageUploadAfterFailures(t *testing.T) {
	w := newWorld(t, worldOptions{})
	u := w.uploadURL(tokOwner, `{"issue":"OPN-2","name":"a.png"}`)
	var last int
	for range 10 {
		res, _ := w.call("PUT", "/api/v1/images/uploads?token=nothing", "", "x")
		last = res.StatusCode
	}
	if last != 429 {
		t.Errorf("the tenth unknown token: %d, want 429", last)
	}
	if status, body := w.put(u, testImage(t, false)); status != 201 {
		t.Errorf("a valid URL after failures: %d %s", status, body)
	}
}
