package site

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"strings"
	"testing"
)

// The base template links CSS and JS with a version taken from the file's content.
func TestRenderLinksVersionedAssets(t *testing.T) {
	s, err := New()
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := s.Render(&buf, "404", Page{Title: "Not found"}); err != nil {
		t.Fatal(err)
	}
	html := buf.String()

	for _, file := range []string{"style.css", "theme.js"} {
		data, err := fs.ReadFile(Static(), file)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(data)
		want := "/static/" + file + "?v=" + hex.EncodeToString(sum[:])[:10]
		if !strings.Contains(html, want) {
			t.Errorf("rendered page does not link %s", want)
		}
	}
}

// Every static file gets a version; a path outside web/static has none.
func TestAssetVersions(t *testing.T) {
	versions, err := assetVersions()
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/static/style.css", "/static/theme.js", "/static/fonts/JetBrainsMono-Regular.woff2"} {
		if v := versions[path]; len(v) != 10 {
			t.Errorf("version of %s = %q, want 10 hex characters", path, v)
		}
	}
	if _, ok := versions["/static/missing.css"]; ok {
		t.Error("a missing file has a version")
	}
}
