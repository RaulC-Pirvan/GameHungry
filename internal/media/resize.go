package media

import (
	"bytes"
	"fmt"
	"image"

	"github.com/gen2brain/webp"
	"golang.org/x/image/draw"

	"github.com/RaulC-Pirvan/GameHungry/internal/mediapath"
)

// webpQuality: 80 keeps screenshots sharp at a fraction of a PNG's size.
const webpQuality = 80

// processing lets one upload be decoded and resized at a time: a large image needs ~100 MB.
var processing = make(chan struct{}, 1)

// File is one object to store.
type File struct {
	Key         string
	ContentType string
	Width       int
	Data        []byte
}

// Prepare turns a checked upload into the files to store: the untouched original (an archive,
// so variants can be made again later) and one WebP per width from mediapath.VariantWidths,
// smallest first. The last file is the largest variant: the path reviews use.
func Prepare(slug, filename string, img Image) ([]File, error) {
	processing <- struct{}{}
	defer func() { <-processing }()

	src, _, err := image.Decode(bytes.NewReader(img.Data))
	if err != nil {
		return nil, fmt.Errorf("%w: could not decode the %s file", ErrInvalid, img.Ext)
	}
	stem := mediapath.Stem(slug, filename, img.Data)
	files := []File{{
		Key:         mediapath.OriginalKey(stem, img.Ext),
		ContentType: img.ContentType,
		Width:       img.Width,
		Data:        img.Data,
	}}

	b := src.Bounds()
	for _, w := range mediapath.VariantWidths(b.Dx()) {
		h := max(1, b.Dy()*w/b.Dx()) // same aspect ratio
		dst := src                   // image.Image: the original, or the scaled copy below
		if w != b.Dx() {             // a variant at the original width is only re-encoded
			scaled := image.NewRGBA(image.Rect(0, 0, w, h))
			// Catmull-Rom: a sharp, high-quality downscale (text in screenshots stays readable).
			draw.CatmullRom.Scale(scaled, scaled.Bounds(), src, b, draw.Src, nil)
			dst = scaled
		}
		var buf bytes.Buffer
		if err := webp.Encode(&buf, dst, webp.Options{Quality: webpQuality}); err != nil {
			return nil, fmt.Errorf("encode %d px webp: %w", w, err)
		}
		files = append(files, File{
			Key:         mediapath.VariantKey(stem, w),
			ContentType: "image/webp",
			Width:       w,
			Data:        buf.Bytes(),
		})
	}
	return files, nil
}
