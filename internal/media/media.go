// Package media checks uploaded images and stores them in the media bucket (S3; Floci locally).
// Reviews refer to them as /media/<key>; the key is "<slug>/<name>-<hash>.<ext>".
package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // registers the JPEG decoder for image.DecodeConfig
	_ "image/png"  // registers the PNG decoder
	"io"
	"net/http"
	"path"
	"regexp"
	"strings"
	"time"

	_ "golang.org/x/image/webp" // registers the WebP decoder (not in the standard library)
)

const (
	MaxSize      = 10 << 20 // largest accepted file: 10 MiB
	MaxDimension = 8000     // largest width or height; also bounds the memory resizing needs (11.8)
	PathPrefix   = "/media/"
)

// Types maps the accepted content types to the file extension stored in the key.
var Types = map[string]string{
	"image/jpeg": "jpg",
	"image/png":  "png",
	"image/webp": "webp",
}

// ErrInvalid wraps every reason an upload is refused; the message is safe to show the user.
var ErrInvalid = errors.New("invalid image")

// Image is a checked upload.
type Image struct {
	ContentType string // detected from the bytes, never taken from the client
	Ext         string
	Width       int
	Height      int
	Data        []byte
}

// Check reads at most MaxSize+1 bytes and accepts only a real JPEG, PNG or WebP image within
// the limits. The type comes from the file's own bytes: a renamed file can't sneak through.
func Check(r io.Reader) (Image, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxSize+1))
	if err != nil {
		return Image{}, err
	}
	if len(data) == 0 {
		return Image{}, fmt.Errorf("%w: the file is empty", ErrInvalid)
	}
	if len(data) > MaxSize {
		return Image{}, fmt.Errorf("%w: larger than %d MiB", ErrInvalid, MaxSize>>20)
	}

	ct := http.DetectContentType(data) // magic bytes, e.g. "\x89PNG" -> image/png
	ext, ok := Types[ct]
	if !ok {
		return Image{}, fmt.Errorf("%w: %s is not allowed, only JPEG, PNG or WebP", ErrInvalid, ct)
	}
	// Reads only the header: proves it parses and gives the size without decoding the pixels.
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return Image{}, fmt.Errorf("%w: not a readable %s file", ErrInvalid, ext)
	}
	if cfg.Width > MaxDimension || cfg.Height > MaxDimension {
		return Image{}, fmt.Errorf("%w: %dx%d px is larger than %d px on a side",
			ErrInvalid, cfg.Width, cfg.Height, MaxDimension)
	}
	return Image{ContentType: ct, Ext: ext, Width: cfg.Width, Height: cfg.Height, Data: data}, nil
}

var notNameChars = regexp.MustCompile(`[^a-z0-9]+`)

// Key builds "<slug>/<name>-<hash>.<ext>" from the uploaded file name. The short content hash
// makes keys unique (no overwrites) and lets the files be cached forever.
func Key(slug, filename string, img Image) string {
	base := strings.ToLower(path.Base(strings.ReplaceAll(filename, `\`, "/")))
	base = strings.TrimSuffix(base, path.Ext(base))
	name := strings.Trim(notNameChars.ReplaceAllString(base, "-"), "-")
	if len(name) > 50 {
		name = strings.Trim(name[:50], "-")
	}
	if name == "" {
		name = "image"
	}
	sum := sha256.Sum256(img.Data)
	return fmt.Sprintf("%s/%s-%s.%s", slug, name, hex.EncodeToString(sum[:])[:10], img.Ext)
}

// Object is one stored file.
type Object struct {
	Key      string
	Path     string // what a review uses: /media/<key>
	Size     int64
	Modified time.Time
}

// Store is where images live. The S3 implementation is in s3.go; tests use a fake.
type Store interface {
	Put(ctx context.Context, key string, img Image) error
	List(ctx context.Context, prefix string) ([]Object, error)
	// Get streams one object; ErrNotFound if there is no such key.
	Get(ctx context.Context, key string) (io.ReadCloser, string, error)
}

// ErrNotFound is returned by Store.Get for a missing key.
var ErrNotFound = errors.New("media object not found")
