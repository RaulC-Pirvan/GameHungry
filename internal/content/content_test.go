package content

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestLoadReviewPlaceholder parses the real placeholder review.
func TestLoadReviewPlaceholder(t *testing.T) {
	r, err := LoadReview("../../content/reviews/battlefield-3-campaign.md")
	if err != nil {
		t.Fatal(err) // stop: nothing else can be checked
	}

	if r.Slug != "battlefield-3-campaign" {
		t.Errorf("slug = %q", r.Slug)
	}
	if r.Game != "Battlefield 3" {
		t.Errorf("game = %q", r.Game)
	}
	if r.Score != 6.5 {
		t.Errorf("score = %v", r.Score)
	}
	if got := r.Date.Format("2006-01-02"); got != "2026-12-15" {
		t.Errorf("date = %s", got)
	}
	if !strings.Contains(r.Body, "## Introduction") {
		t.Errorf("body does not contain the Markdown content")
	}
	if !strings.Contains(string(r.HTML), `<h2 id="introduction">`) {
		t.Errorf("HTML does not contain the rendered heading")
	}
}

// TestParseReviewUnknownField checks that a typo in a key is rejected.
func TestParseReviewUnknownField(t *testing.T) {
	data := []byte("---\ntitle: X\nverdcit: typo\n---\nbody\n")
	if _, err := ParseReview(data); err == nil {
		t.Fatal("expected an error for unknown field 'verdcit'")
	}
}

// TestSplitFrontmatter covers the happy path, Windows line endings and malformed files.
func TestSplitFrontmatter(t *testing.T) {
	cases := []struct {
		name      string
		input     string
		wantFront string
		wantBody  string
		wantErr   bool
	}{
		{"normal", "---\na: 1\n---\nbody\n", "a: 1", "body\n", false},
		{"windows line endings", "---\r\na: 1\r\n---\r\nbody\r\n", "a: 1", "body\n", false},
		{"no body", "---\na: 1\n---", "a: 1", "", false},
		{"missing frontmatter", "a: 1\nbody\n", "", "", true},
		{"unterminated", "---\na: 1\nbody\n", "", "", true},
		{"empty file", "", "", "", true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			front, body, err := splitFrontmatter([]byte(tc.input))
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected an error")
				}
				return // nothing else to check on error cases
			}
			if err != nil {
				t.Fatal(err)
			}
			if string(front) != tc.wantFront {
				t.Errorf("front = %q, want %q", front, tc.wantFront)
			}
			if string(body) != tc.wantBody {
				t.Errorf("body = %q, want %q", body, tc.wantBody)
			}
		})
	}
}

// TestLoadAbout loads a valid about box and rejects a relative link.
func TestLoadAbout(t *testing.T) {
	dir := t.TempDir()

	good := "---\nlinks:\n  - name: YouTube\n    url: https://youtube.com/@x\n---\nHi, I'm **Raul**.\n"
	goodPath := filepath.Join(dir, "good.md")
	if err := os.WriteFile(goodPath, []byte(good), 0o644); err != nil {
		t.Fatal(err)
	}
	a, err := LoadAbout(goodPath)
	if err != nil {
		t.Fatalf("valid about rejected: %v", err)
	}
	if len(a.Links) != 1 || a.Links[0].Name != "YouTube" {
		t.Errorf("links = %+v", a.Links)
	}
	if !strings.Contains(string(a.HTML), "<strong>Raul</strong>") {
		t.Errorf("HTML = %q", a.HTML)
	}

	bad := "---\nlinks:\n  - name: YouTube\n    url: youtube.com/@x\n---\nHi\n"
	badPath := filepath.Join(dir, "bad.md")
	if err := os.WriteFile(badPath, []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadAbout(badPath); err == nil || !strings.Contains(err.Error(), "must be absolute") {
		t.Errorf("relative url: got %v, want 'must be absolute' error", err)
	}
}
