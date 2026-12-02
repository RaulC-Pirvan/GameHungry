package content

import (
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
	// NEW: the body is also rendered to HTML.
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
