// Package mediapath names uploaded images and their resized WebP variants, and derives the
// srcset of a variant from its path alone. No dependencies, so content and site can use it.
//
// One upload of "Hero Shot.png" (1600 px wide) for the review "my-game" is stored as:
//
//	my-game/hero-shot-<hash>.png        the original, kept as an archive
//	my-game/hero-shot-<hash>-480.webp   variants, never wider than the original
//	my-game/hero-shot-<hash>-960.webp
//	my-game/hero-shot-<hash>-1440.webp
//	my-game/hero-shot-<hash>-1600.webp  the largest: the path reviews use
package mediapath

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// Prefix is where media is served: /media/<key>.
const Prefix = "/media/"

// Widths are the variant widths in pixels; the largest variant is capped at the last one.
var Widths = []int{480, 960, 1440, 1920}

// Sizes tells the browser how wide images are shown: the full screen on phones, at most the
// 760 px content column otherwise. With srcset it picks the smallest file that is sharp enough.
const Sizes = "(max-width: 760px) 100vw, 760px"

const (
	stemPattern = `[a-z0-9]+(?:-[a-z0-9]+)*/[a-z0-9]+(?:-[a-z0-9]+)*-[0-9a-f]{10}`
	maxName     = 50
)

var (
	originalRe = regexp.MustCompile(`^` + stemPattern + `\.(?:jpg|png|webp)$`)
	variantRe  = regexp.MustCompile(`^(` + stemPattern + `)-([0-9]{2,5})\.webp$`)
	notName    = regexp.MustCompile(`[^a-z0-9]+`)
)

// Stem returns "<slug>/<name>-<hash>", shared by every file of one upload. The name is the
// cleaned file name; the hash (of the original bytes) makes stems unique and their files
// immutable, so they can be cached forever.
func Stem(slug, filename string, data []byte) string {
	base := strings.ToLower(path.Base(strings.ReplaceAll(filename, `\`, "/")))
	base = strings.TrimSuffix(base, path.Ext(base))
	name := strings.Trim(notName.ReplaceAllString(base, "-"), "-")
	if len(name) > maxName {
		name = strings.Trim(name[:maxName], "-")
	}
	if name == "" {
		name = "image"
	}
	sum := sha256.Sum256(data)
	return fmt.Sprintf("%s/%s-%s", slug, name, hex.EncodeToString(sum[:])[:10])
}

// OriginalKey is the key of the uploaded file itself.
func OriginalKey(stem, ext string) string { return stem + "." + ext }

// VariantKey is the key of the WebP variant of the given width.
func VariantKey(stem string, width int) string { return fmt.Sprintf("%s-%d.webp", stem, width) }

// VariantWidths are the widths made for an image this wide: every standard width below it,
// plus its own width capped at the largest standard one. Never wider than the original.
func VariantWidths(width int) []int {
	top := min(width, Widths[len(Widths)-1])
	var out []int
	for _, w := range Widths {
		if w < top {
			out = append(out, w)
		}
	}
	return append(out, top)
}

// ValidKey reports whether key is an original or a variant this package names.
func ValidKey(key string) bool {
	return originalRe.MatchString(key) || variantRe.MatchString(key)
}

// ParseVariant splits a variant key into its stem and width.
func ParseVariant(key string) (stem string, width int, ok bool) {
	m := variantRe.FindStringSubmatch(key)
	if m == nil {
		return "", 0, false
	}
	w, err := strconv.Atoi(m[2])
	if err != nil || w <= 0 {
		return "", 0, false
	}
	return m[1], w, true
}

// Srcset returns the srcset for the path of a largest variant (/media/<stem>-<w>.webp), e.g.
// "/media/g/x-…-480.webp 480w, /media/g/x-…-960.webp 960w". Any other path gives "": hand-typed
// or external images keep a plain src.
func Srcset(p string) string {
	stem, width, ok := ParseVariant(strings.TrimPrefix(p, Prefix))
	if !ok || !strings.HasPrefix(p, Prefix) {
		return ""
	}
	var parts []string
	for _, w := range VariantWidths(width) {
		parts = append(parts, fmt.Sprintf("%s%s %dw", Prefix, VariantKey(stem, w), w))
	}
	return strings.Join(parts, ", ")
}
