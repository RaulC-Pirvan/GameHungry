package admin

import (
	"bytes"
	"context"
	"encoding/json"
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

// memStore is an in-memory media.Store.
type memStore struct{ objects map[string]media.Image }

func (m *memStore) Put(_ context.Context, key string, img media.Image) error {
	m.objects[key] = img
	return nil
}

func (m *memStore) List(_ context.Context, prefix string) ([]media.Object, error) {
	var out []media.Object
	for k, img := range m.objects {
		if strings.HasPrefix(k, prefix) {
			out = append(out, media.Object{Key: k, Path: media.PathPrefix + k, Size: int64(len(img.Data))})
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
	store := &memStore{objects: map[string]media.Image{}}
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

// TestUploadImage: a real PNG is stored under the slug and listed.
func TestUploadImage(t *testing.T) {
	ta, c, store := newMediaAdmin(t)
	rec := ta.upload(t, c, "full-game", "Hero Shot.png", smallPNG(t), "")

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	var item mediaItem
	if err := json.Unmarshal(rec.Body.Bytes(), &item); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(item.Path, "/media/full-game/hero-shot-") || !strings.HasSuffix(item.Path, ".png") {
		t.Errorf("path = %q", item.Path)
	}
	stored, ok := store.objects[strings.TrimPrefix(item.Path, "/media/")]
	if !ok || stored.ContentType != "image/png" {
		t.Errorf("stored = %v %q", ok, stored.ContentType)
	}

	list := ta.do(http.MethodGet, "/admin/media?slug=full-game", nil, c)
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), item.Path) {
		t.Errorf("list: %d %s", list.Code, list.Body)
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
