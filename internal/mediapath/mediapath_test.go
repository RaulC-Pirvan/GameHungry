package mediapath

import (
	"reflect"
	"strings"
	"testing"
)

// TestStem: slug prefix, cleaned name, 10-hex hash of the content.
func TestStem(t *testing.T) {
	data := []byte("same bytes")
	cases := map[string]string{
		"Hero Shot (final).PNG":     "hero-shot-final",
		`C:\Users\me\Desktop\x.jpg`: "x",
		"../../etc/passwd":          "passwd",
		"çàñ.webp":                  "image",
		strings.Repeat("a", 80):     strings.Repeat("a", 50),
	}
	for filename, name := range cases {
		stem := Stem("my-game", filename, data)
		if !strings.HasPrefix(stem, "my-game/"+name+"-") || len(stem) != len("my-game/"+name+"-")+10 {
			t.Errorf("Stem(%q) = %q, want my-game/%s-<10 hex>", filename, stem, name)
		}
		if !ValidKey(OriginalKey(stem, "png")) || !ValidKey(VariantKey(stem, 960)) {
			t.Errorf("keys of %q are not valid", stem)
		}
	}
	if Stem("g", "a.png", data) == Stem("g", "a.png", []byte("other bytes")) {
		t.Error("different content got the same stem")
	}
}

// TestVariantWidths: no upscaling, capped at 1920, and the largest determines the rest.
func TestVariantWidths(t *testing.T) {
	cases := map[int][]int{
		300:  {300},
		480:  {480},
		1000: {480, 960, 1000},
		1920: {480, 960, 1440, 1920},
		3840: {480, 960, 1440, 1920},
	}
	for width, want := range cases {
		got := VariantWidths(width)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("VariantWidths(%d) = %v, want %v", width, got, want)
		}
		// Srcset only knows the largest width: it must find the same set.
		largest := got[len(got)-1]
		if again := VariantWidths(largest); !reflect.DeepEqual(again, got) {
			t.Errorf("from the largest (%d): %v, want %v", largest, again, got)
		}
	}
}

// TestSrcset: variants of the largest width only; everything else has no srcset.
func TestSrcset(t *testing.T) {
	got := Srcset("/media/g/hero-0123456789-1000.webp")
	want := "/media/g/hero-0123456789-480.webp 480w, /media/g/hero-0123456789-960.webp 960w, " +
		"/media/g/hero-0123456789-1000.webp 1000w"
	if got != want {
		t.Errorf("Srcset = %q\nwant      %q", got, want)
	}
	for _, p := range []string{
		"",
		"/media/g/hero-0123456789.png",       // an original
		"https://example.com/hero-1000.webp", // external
		"/static/x-0123456789-480.webp",      // not media
		"/media/g/hero-0123456789-480.png",   // variants are WebP
	} {
		if s := Srcset(p); s != "" {
			t.Errorf("Srcset(%q) = %q, want empty", p, s)
		}
	}
}

// TestValidKey: only the two shapes this package produces.
func TestValidKey(t *testing.T) {
	for _, k := range []string{"g/hero-0123456789.png", "g/hero-0123456789-480.webp", "my-game/a-b-0123456789.jpg"} {
		if !ValidKey(k) {
			t.Errorf("ValidKey(%q) = false", k)
		}
	}
	for _, k := range []string{"", "hero.png", "../site/index.html", "g/HERO-0123456789.png", "g/hero-0123456789.gif", "g/hero-0123456789-480.png"} {
		if ValidKey(k) {
			t.Errorf("ValidKey(%q) = true", k)
		}
	}
}
