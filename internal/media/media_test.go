package media

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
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
		"too many pixels": {pngBytes(t, 6000, 5000), "more than 25 megapixels"},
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

// stored is one object in fakeStore.
type stored struct {
	contentType string
	data        []byte
}

// fakeStore keeps objects in memory and counts Get calls.
type fakeStore struct {
	objects map[string]stored
	gets    int
}

func (f *fakeStore) Put(_ context.Context, key, contentType string, data []byte) error {
	f.objects[key] = stored{contentType, data}
	return nil
}

func (f *fakeStore) List(context.Context, string) ([]Object, error) { return nil, nil }

func (f *fakeStore) Get(_ context.Context, key string) (io.ReadCloser, string, error) {
	f.gets++
	o, ok := f.objects[key]
	if !ok {
		return nil, "", ErrNotFound
	}
	return io.NopCloser(bytes.NewReader(o.data)), o.contentType, nil
}

// TestHandler: stored images are served with their type; bad keys never reach the store.
func TestHandler(t *testing.T) {
	store := &fakeStore{objects: map[string]stored{
		"g/hero-0123456789.png":      {"image/png", []byte("png bytes")},
		"g/hero-0123456789-480.webp": {"image/webp", []byte("webp bytes")},
		"g/evil-0123456789.png":      {"text/html", []byte("<script>")},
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
	if rec := get("/media/g/hero-0123456789-480.webp"); rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/webp" {
		t.Errorf("variant: %d %q", rec.Code, rec.Header().Get("Content-Type"))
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

// TestPrepare: the original is kept and WebP variants are made at every width, never wider
// than the original, with the same aspect ratio. The largest variant comes last.
func TestPrepare(t *testing.T) {
	cases := map[string]struct {
		w, h   int
		widths []int
	}{
		"large":  {2400, 1200, []int{480, 960, 1440, 1920}},
		"medium": {1000, 500, []int{480, 960, 1000}},
		"small":  {300, 200, []int{300}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			img, err := Check(bytes.NewReader(pngBytes(t, c.w, c.h)))
			if err != nil {
				t.Fatal(err)
			}
			files, err := Prepare("my-game", "Shot.png", img)
			if err != nil {
				t.Fatal(err)
			}
			if len(files) != 1+len(c.widths) {
				t.Fatalf("got %d files, want the original + %d variants", len(files), len(c.widths))
			}
			orig := files[0]
			if !strings.HasPrefix(orig.Key, "my-game/shot-") || !strings.HasSuffix(orig.Key, ".png") ||
				!bytes.Equal(orig.Data, img.Data) {
				t.Errorf("original: key %q, untouched %v", orig.Key, bytes.Equal(orig.Data, img.Data))
			}
			for i, w := range c.widths {
				f := files[1+i]
				if f.Width != w || f.ContentType != "image/webp" || !strings.HasSuffix(f.Key, fmt.Sprintf("-%d.webp", w)) {
					t.Errorf("variant %d: %q %s width %d", i, f.Key, f.ContentType, f.Width)
				}
				cfg, format, err := image.DecodeConfig(bytes.NewReader(f.Data))
				if err != nil || format != "webp" {
					t.Fatalf("variant %d does not decode as webp: %v %s", w, err, format)
				}
				if cfg.Width != w || cfg.Height != c.h*w/c.w {
					t.Errorf("variant %d is %dx%d, want %dx%d", w, cfg.Width, cfg.Height, w, c.h*w/c.w)
				}
			}
		})
	}
}
