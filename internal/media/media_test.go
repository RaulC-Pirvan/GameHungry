package media

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// tinyWebP is a valid 1x1 lossless WebP (no WebP encoder in Go, so a fixed fixture).
const tinyWebP = "UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA=="

// encode draws a w x h image with the given encoder.
func encode(t *testing.T, w, h int, enc func(io.Writer, image.Image) error) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 200, A: 255})
	var buf bytes.Buffer
	if err := enc(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func pngBytes(t *testing.T, w, h int) []byte { return encode(t, w, h, png.Encode) }

func jpegBytes(t *testing.T) []byte {
	return encode(t, 3, 2, func(w io.Writer, m image.Image) error { return jpeg.Encode(w, m, nil) })
}

func webpBytes(t *testing.T) []byte {
	b, err := base64.StdEncoding.DecodeString(tinyWebP)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestCheckAccepts: the three allowed formats, typed from their bytes.
func TestCheckAccepts(t *testing.T) {
	cases := map[string]struct {
		data        []byte
		contentType string
		ext         string
	}{
		"png":  {pngBytes(t, 4, 3), "image/png", "png"},
		"jpeg": {jpegBytes(t), "image/jpeg", "jpg"},
		"webp": {webpBytes(t), "image/webp", "webp"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			img, err := Check(bytes.NewReader(c.data))
			if err != nil {
				t.Fatal(err)
			}
			if img.ContentType != c.contentType || img.Ext != c.ext || img.Width == 0 || img.Height == 0 {
				t.Errorf("got %s .%s %dx%d", img.ContentType, img.Ext, img.Width, img.Height)
			}
		})
	}
}

// TestCheckRefuses: wrong types, fakes, broken files and limits are all ErrInvalid.
func TestCheckRefuses(t *testing.T) {
	var gifBuf bytes.Buffer
	if err := gif.Encode(&gifBuf, image.NewPaletted(image.Rect(0, 0, 2, 2), color.Palette{color.Black}), nil); err != nil {
		t.Fatal(err)
	}
	brokenPNG := append([]byte{}, pngBytes(t, 4, 3)[:20]...) // right magic bytes, cut header

	cases := map[string]struct {
		data []byte
		want string
	}{
		"empty":           {nil, "empty"},
		"text named .png": {[]byte("hello, I am not an image"), "not allowed"},
		"html":            {[]byte("<html><script>alert(1)</script></html>"), "not allowed"},
		"gif":             {gifBuf.Bytes(), "image/gif is not allowed"},
		"broken png":      {brokenPNG, "not a readable png"},
		"too large":       {bytes.Repeat([]byte{0}, MaxSize+1), "larger than 10 MiB"},
		"too wide":        {pngBytes(t, MaxDimension+1, 1), "larger than 8000 px"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Check(bytes.NewReader(c.data))
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("err = %v, want ErrInvalid", err)
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %q, want it to mention %q", err, c.want)
			}
		})
	}
}

// TestKey: slug prefix, cleaned name, content hash, extension from the real type.
func TestKey(t *testing.T) {
	img := Image{Ext: "webp", Data: []byte("same bytes")}
	cases := map[string]string{
		"Hero Shot (final).PNG":     "hero-shot-final",
		`C:\Users\me\Desktop\x.jpg`: "x",
		"../../etc/passwd":          "passwd",
		"çàñ.webp":                  "image",
		strings.Repeat("a", 80):     strings.Repeat("a", 50),
	}
	for filename, name := range cases {
		key := Key("my-game", filename, img)
		if !strings.HasPrefix(key, "my-game/"+name+"-") || !strings.HasSuffix(key, ".webp") {
			t.Errorf("Key(%q) = %q, want my-game/%s-<hash>.webp", filename, key, name)
		}
		if !keyRe.MatchString(key) {
			t.Errorf("Key(%q) = %q is not servable by Handler", filename, key)
		}
	}
	other := Image{Ext: "webp", Data: []byte("other bytes")}
	if Key("g", "a.png", img) == Key("g", "a.png", other) {
		t.Error("different content got the same key")
	}
}

// fakeStore keeps objects in memory and counts Get calls.
type fakeStore struct {
	objects map[string]Image
	gets    int
}

func (f *fakeStore) Put(_ context.Context, key string, img Image) error {
	f.objects[key] = img
	return nil
}

func (f *fakeStore) List(context.Context, string) ([]Object, error) { return nil, nil }

func (f *fakeStore) Get(_ context.Context, key string) (io.ReadCloser, string, error) {
	f.gets++
	img, ok := f.objects[key]
	if !ok {
		return nil, "", ErrNotFound
	}
	return io.NopCloser(bytes.NewReader(img.Data)), img.ContentType, nil
}

// TestHandler: stored images are served with their type; bad keys never reach the store.
func TestHandler(t *testing.T) {
	store := &fakeStore{objects: map[string]Image{
		"g/hero-0123456789.png": {ContentType: "image/png", Data: []byte("png bytes")},
		"g/evil-0123456789.png": {ContentType: "text/html", Data: []byte("<script>")},
	}}
	h := Handler(store)
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}

	rec := get("/media/g/hero-0123456789.png")
	if rec.Code != http.StatusOK || rec.Body.String() != "png bytes" || rec.Header().Get("Content-Type") != "image/png" {
		t.Errorf("image: %d %q %q", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("missing nosniff")
	}
	if ct := get("/media/g/evil-0123456789.png").Header().Get("Content-Type"); ct != "application/octet-stream" {
		t.Errorf("object stored as text/html served as %q", ct)
	}
	if rec := get("/media/g/missing-0123456789.png"); rec.Code != http.StatusNotFound {
		t.Errorf("missing: status = %d, want 404", rec.Code)
	}

	before := store.gets
	for _, p := range []string{"/media/", "/media/hero.png", "/media/../site/index.html", "/media/g/HERO-0123456789.png"} {
		if rec := get(p); rec.Code != http.StatusNotFound {
			t.Errorf("%s: status = %d, want 404", p, rec.Code)
		}
	}
	if store.gets != before {
		t.Error("malformed keys reached the store")
	}
}
