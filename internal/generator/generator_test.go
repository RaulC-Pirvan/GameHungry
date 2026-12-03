package generator

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/RaulC-Pirvan/GameHungry/internal/site"
)

// writeFile is a small helper for building a fake content folder.
func writeFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestGenerate builds a site from one published review and one draft.
func TestGenerate(t *testing.T) {
	contentDir := t.TempDir()
	outDir := filepath.Join(t.TempDir(), "dist")

	review := "---\ntitle: T\ngame: G\nplatforms: [PC]\nscore: 8\nverdict: ok\nstatus: %s\ndate: 2026-01-01\n---\nbody\n"
	writeFile(t, filepath.Join(contentDir, "reviews", "published-game.md"), sprintf(review, "published"))
	writeFile(t, filepath.Join(contentDir, "reviews", "draft-game.md"), sprintf(review, "draft"))
	writeFile(t, filepath.Join(contentDir, "about.md"), "---\nlinks: []\n---\nHi.\n")

	s, err := site.New()
	if err != nil {
		t.Fatal(err)
	}
	res, err := Generate(s, contentDir, outDir)
	if err != nil {
		t.Fatal(err)
	}

	if res.Reviews != 1 || res.Drafts != 1 || res.Pages != 3 {
		t.Errorf("result = %+v, want 1 review, 1 draft, 3 pages", res)
	}

	// These must exist.
	for _, rel := range []string{
		"index.html",
		"404.html",
		"reviews/published-game/index.html",
		"static/style.css",
		"static/fonts/JetBrainsMono-Regular.woff2",
	} {
		if _, err := os.Stat(filepath.Join(outDir, rel)); err != nil {
			t.Errorf("missing %s", rel)
		}
	}

	// The draft must not be published.
	if _, err := os.Stat(filepath.Join(outDir, "reviews", "draft-game")); !os.IsNotExist(err) {
		t.Errorf("draft was published")
	}

	// NEW: the home page must not link to the draft either (that would be a public 404).
	home, err := os.ReadFile(filepath.Join(outDir, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(home), "draft-game") {
		t.Errorf("home page links to a draft")
	}
	if !strings.Contains(string(home), "/reviews/published-game/") {
		t.Errorf("home page does not link to the published review")
	}
}

// TestGenerateRefusesDangerousOut makes sure "." or "/" are never emptied.
func TestGenerateRefusesDangerousOut(t *testing.T) {
	s, err := site.New()
	if err != nil {
		t.Fatal(err)
	}
	for _, out := range []string{"", ".", "/", ".."} {
		if _, err := Generate(s, t.TempDir(), out); err == nil {
			t.Errorf("Generate accepted dangerous out %q", out)
		}
	}
}

// TestOpenGraph checks a published review gets absolute link-preview tags.
func TestOpenGraph(t *testing.T) {
	contentDir := t.TempDir()
	outDir := filepath.Join(t.TempDir(), "dist")

	review := "---\ntitle: Great Game\ngame: G\nplatforms: [PC]\nscore: 9\nverdict: A short verdict.\nhero: /media/great/hero.jpg\nstatus: published\ndate: 2026-01-01\n---\nbody\n"
	writeFile(t, filepath.Join(contentDir, "reviews", "great-game.md"), review)
	writeFile(t, filepath.Join(contentDir, "about.md"), "---\nlinks: []\n---\nHi.\n")

	s, err := site.New()
	if err != nil {
		t.Fatal(err)
	}
	s.BaseURL = "https://example.com"
	if _, err := Generate(s, contentDir, outDir); err != nil {
		t.Fatal(err)
	}

	page, err := os.ReadFile(filepath.Join(outDir, "reviews", "great-game", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<meta property="og:title" content="Great Game">`,
		`<meta property="og:description" content="A short verdict.">`,
		`<meta property="og:url" content="https://example.com/reviews/great-game/">`,
		`<meta property="og:image" content="https://example.com/media/great/hero.jpg">`,
		`<meta name="twitter:card" content="summary_large_image">`,
		`<link rel="canonical" href="https://example.com/reviews/great-game/">`,
	} {
		if !strings.Contains(string(page), want) {
			t.Errorf("review page missing %s", want)
		}
	}
}

// sprintf keeps the test lines short.
func sprintf(format string, a ...any) string { return fmt.Sprintf(format, a...) }
