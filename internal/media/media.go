// Package media checks uploaded images, makes their resized WebP variants and stores them in
// the media bucket (S3; Floci locally). Naming lives in internal/mediapath.
package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // registers the JPEG decoder for image.Decode / DecodeConfig
	_ "image/png"  // registers the PNG decoder
	"io"
	"net/http"
	"time"

	_ "golang.org/x/image/webp" // registers the WebP decoder (not in the standard library)
)

const (
	MaxSize      = 10 << 20   // largest accepted file: 10 MiB
	MaxDimension = 8000       // largest width or height
	MaxPixels    = 25_000_000 // decoding needs ~4 bytes per pixel: this caps it near 100 MB
)

// Types maps the accepted content types to the file extension of the original's key.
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
	if cfg.Width*cfg.Height > MaxPixels {
		return Image{}, fmt.Errorf("%w: %dx%d px is more than %d megapixels",
			ErrInvalid, cfg.Width, cfg.Height, MaxPixels/1_000_000)
	}
	return Image{ContentType: ct, Ext: ext, Width: cfg.Width, Height: cfg.Height, Data: data}, nil
}

// Object is one stored file.
type Object struct {
	Key      string
	Size     int64
	Modified time.Time
}

// Store is where images live. The S3 implementation is in s3.go; tests use a fake.
type Store interface {
	Put(ctx context.Context, key, contentType string, data []byte) error
	List(ctx context.Context, prefix string) ([]Object, error)
	// Get streams one object; ErrNotFound if there is no such key.
	Get(ctx context.Context, key string) (io.ReadCloser, string, error)
}

// ErrNotFound is returned by Store.Get for a missing key.
var ErrNotFound = errors.New("media object not found")
