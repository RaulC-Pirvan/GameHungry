package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"github.com/RaulC-Pirvan/GameHungry/internal/media"
)

// memObject is one object in memStore.
type memObject struct {
	contentType string
	data        []byte
}

// memStore is an in-memory media.Store.
type memStore struct{ objects map[string]memObject }

func (m *memStore) Put(_ context.Context, key, contentType string, data []byte) error {
	m.objects[key] = memObject{contentType, data}
	return nil
}

func (m *memStore) List(_ context.Context, prefix string) ([]media.Object, error) {
	var out []media.Object
	for k, o := range m.objects {
		if strings.HasPrefix(k, prefix) {
			out = append(out, media.Object{Key: k, Size: int64(len(o.data))})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

func (m *memStore) Get(context.Context, string) (io.ReadCloser, string, error) {
	return nil, "", media.ErrNotFound
}

// newMediaAdmin is a logged-in admin with an empty in-memory media bucket.
func newMediaAdmin(t *testing.T) (*testAdmin, *http.Cookie, *memStore) {
	t.Helper()
	ta, c, _ := newFormAdmin(t)
	store := &memStore{objects: map[string]memObject{}}
	ta.media = store
	return ta, c, store
}

// smallPNG is a valid 2x2 PNG.
func smallPNG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// upload posts a multipart form like media.js does; csrf "" means the session's real token.
func (ta *testAdmin) upload(t *testing.T, c *http.Cookie, slug, filename string, data []byte, csrf string) *httptest.ResponseRecorder {
	t.Helper()
	if csrf == "" {
		csrf = csrfToken(t, ta.do(http.MethodGet, "/admin/", nil, c).Body.String())
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("csrf", csrf)
	_ = mw.WriteField("slug", slug)
	fw, err := mw.CreateFormFile("image", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/admin/media", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(c)
	rec := httptest.NewRecorder()
	ta.ServeHTTP(rec, req)
	return rec
}

// widePNG is a valid PNG of the given size.
func widePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// TestUploadImage: the original and its WebP variants are stored; the answer and the list
// give the largest variant.
func TestUploadImage(t *testing.T) {
	ta, c, store := newMediaAdmin(t)
	rec := ta.upload(t, c, "full-game", "Hero Shot.png", widePNG(t, 1000, 500), "")

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	var item mediaItem
	if err := json.Unmarshal(rec.Body.Bytes(), &item); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(item.Path, "/media/full-game/hero-shot-") || !strings.HasSuffix(item.Path, "-1000.webp") {
		t.Errorf("path = %q, want the 1000 px variant", item.Path)
	}
	if fmt.Sprint(item.Variants) != "[480 960 1000]" || item.Original == 0 || item.Size == 0 {
		t.Errorf("item = %+v", item)
	}

	var originals, variants int
	for key, o := range store.objects {
		switch {
		case strings.HasSuffix(key, ".png") && o.contentType == "image/png":
			originals++
		case strings.HasSuffix(key, ".webp") && o.contentType == "image/webp":
			variants++
		default:
			t.Errorf("unexpected object %q (%s)", key, o.contentType)
		}
	}
	if originals != 1 || variants != 3 {
		t.Errorf("stored %d originals and %d variants, want 1 and 3", originals, variants)
	}

	list := ta.do(http.MethodGet, "/admin/media?slug=full-game", nil, c)
	var items []mediaItem
	if err := json.Unmarshal(list.Body.Bytes(), &items); err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Path != item.Path {
		t.Errorf("list = %+v, want only %s", items, item.Path)
	}
	if empty := ta.do(http.MethodGet, "/admin/media?slug=other", nil, c).Body.String(); strings.TrimSpace(empty) != "[]" {
		t.Errorf("other slug lists %s, want []", empty)
	}
}

// TestUploadRefused: wrong type, bad slug, missing token or session, too big; nothing stored.
func TestUploadRefused(t *testing.T) {
	ta, c, store := newMediaAdmin(t)

	if rec := ta.upload(t, c, "full-game", "fake.png", []byte("not an image at all"), ""); rec.Code != http.StatusUnprocessableEntity ||
		!strings.Contains(rec.Body.String(), "only JPEG, PNG or WebP") {
		t.Errorf("text file: %d %s", rec.Code, rec.Body)
	}
	if rec := ta.upload(t, c, "../x", "a.png", smallPNG(t), ""); rec.Code != http.StatusBadRequest {
		t.Errorf("bad slug: status = %d, want 400", rec.Code)
	}
	if rec := ta.upload(t, c, "full-game", "a.png", smallPNG(t), "wrong-token"); rec.Code != http.StatusForbidden {
		t.Errorf("bad CSRF token: status = %d, want 403", rec.Code)
	}
	big := append(smallPNG(t), bytes.Repeat([]byte{0}, maxUploadBody)...)
	if rec := ta.upload(t, c, "full-game", "big.png", big, ""); rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("too big: status = %d, want 413", rec.Code)
	}
	if len(store.objects) != 0 {
		t.Errorf("stored %d objects, want 0", len(store.objects))
	}

	req := httptest.NewRequest(http.MethodPost, "/admin/media", strings.NewReader(""))
	rec := httptest.NewRecorder()
	ta.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("no session: status = %d, want 401", rec.Code)
	}
}

// TestUploadDisabled: without a bucket the API says so and the form explains it.
func TestUploadDisabled(t *testing.T) {
	ta, c, _ := newFormAdmin(t) // no media store
	if rec := ta.upload(t, c, "full-game", "a.png", smallPNG(t), ""); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", rec.Code)
	}
	body := ta.do(http.MethodGet, "/admin/reviews/full-game/edit", nil, c).Body.String()
	if !strings.Contains(body, "Image uploads are disabled") || strings.Contains(body, "data-media-input") {
		t.Error("edit page does not explain that uploads are off")
	}
}

// TestEditPageHasUpload: with a bucket, the form gets the upload box tied to the review's slug.
func TestEditPageHasUpload(t *testing.T) {
	ta, c, _ := newMediaAdmin(t)
	body := ta.do(http.MethodGet, "/admin/reviews/full-game/edit", nil, c).Body.String()
	for _, want := range []string{`data-slug="full-game"`, `accept="image/jpeg,image/png,image/webp"`, `src="/admin/assets/media.js"`} {
		if !strings.Contains(body, want) {
			t.Errorf("edit page does not contain %q", want)
		}
	}
	if strings.Contains(body, `name="image"`) {
		t.Error("the file input has a name: it would be sent with the review form")
	}
}

// failingStore is a media bucket that refuses every call.
type failingStore struct{ memStore }

func (f *failingStore) Put(context.Context, string, string, []byte) error {
	return fmt.Errorf("SlowDown: please reduce your request rate")
}

func (f *failingStore) List(context.Context, string) ([]media.Object, error) {
	return nil, fmt.Errorf("connection refused")
}

// TestUploadNoFile: a form without the "image" part says so (400) instead of failing later.
func TestUploadNoFile(t *testing.T) {
	ta, c, store := newMediaAdmin(t)
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("csrf", csrfToken(t, ta.do(http.MethodGet, "/admin/", nil, c).Body.String()))
	_ = mw.WriteField("slug", "full-game")
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/admin/media", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(c)
	rec := ta.serve(req)

	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `no file in the \"image\" field`) {
		t.Errorf("status = %d, body = %s", rec.Code, rec.Body)
	}
	if len(store.objects) != 0 {
		t.Error("something was stored")
	}
}

// TestUploadCorruptImage: a PNG whose header is fine but whose pixels are cut off passes the
// header checks and fails decoding: 422 like any invalid image, and nothing is stored.
func TestUploadCorruptImage(t *testing.T) {
	ta, c, store := newMediaAdmin(t)
	png := smallPNG(t)
	rec := ta.upload(t, c, "full-game", "cut.png", png[:len(png)-20], "")
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "could not decode") {
		t.Errorf("status = %d, body = %s, want 422 with the decode error", rec.Code, rec.Body)
	}
	if len(store.objects) != 0 {
		t.Errorf("%d objects stored from a corrupt image", len(store.objects))
	}
}

// TestUploadBucketFails: when the bucket refuses, the answer is 502 with the bucket's reason,
// so the editor can tell "your file is wrong" from "storage is down".
func TestUploadBucketFails(t *testing.T) {
	ta, c, _ := newFormAdmin(t)
	ta.media = &failingStore{}
	rec := ta.upload(t, c, "full-game", "shot.png", smallPNG(t), "")
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "did not accept the file: SlowDown") {
		t.Errorf("status = %d, body = %s", rec.Code, rec.Body)
	}
}

// TestListImagesErrors: listing needs a bucket, a valid slug and a reachable bucket; each
// failure has its own status and a JSON error for media.js.
func TestListImagesErrors(t *testing.T) {
	ta, c, _ := newFormAdmin(t)
	check := func(name, target string, status int, want string) {
		t.Helper()
		rec := ta.do(http.MethodGet, target, nil, c)
		var got struct {
			Error string `json:"error"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != status || !strings.Contains(got.Error, want) {
			t.Errorf("%s: status = %d, body = %s; want %d with %q", name, rec.Code, rec.Body, status, want)
		}
	}
	check("no bucket", "/admin/media?slug=full-game", http.StatusServiceUnavailable, "MEDIA_BUCKET is not set")
	ta.media = &failingStore{}
	check("bad slug", "/admin/media?slug=../etc", http.StatusBadRequest, "valid slug")
	check("bucket down", "/admin/media?slug=full-game", http.StatusBadGateway, "connection refused")
}
