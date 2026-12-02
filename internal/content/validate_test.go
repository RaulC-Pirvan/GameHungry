package content

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// validReview returns a review that passes validation; tests break one field at a time.
func validReview() Review {
	return Review{
		Slug:      "battlefield-3-campaign",
		Title:     "Battlefield 3 Campaign Review",
		Game:      "Battlefield 3",
		Platforms: []string{"PC"},
		Score:     6.5,
		Verdict:   "Loud and pretty.",
		Status:    "draft",
		Date:      time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC),
	}
}

func TestValidateOK(t *testing.T) {
	if err := validReview().Validate(); err != nil {
		t.Fatalf("valid review rejected: %v", err)
	}
}

// TestValidateErrors breaks one rule per case and checks the error mentions it.
func TestValidateErrors(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(r *Review)
		wantErr string
	}{
		{"bad slug", func(r *Review) { r.Slug = "Battlefield 3" }, "file name"},
		{"no title", func(r *Review) { r.Title = "  " }, "title is required"},
		{"no game", func(r *Review) { r.Game = "" }, "game is required"},
		{"no platforms", func(r *Review) { r.Platforms = nil }, "platform"},
		{"score too high", func(r *Review) { r.Score = 11 }, "outside 0–10"},
		{"score negative", func(r *Review) { r.Score = -1 }, "outside 0–10"},
		{"two decimals", func(r *Review) { r.Score = 6.55 }, "more than one decimal"},
		{"no verdict", func(r *Review) { r.Verdict = "" }, "verdict is required"},
		{"bad status", func(r *Review) { r.Status = "publish" }, "status"},
		{"no date", func(r *Review) { r.Date = time.Time{} }, "date is required"},
		{"youtube url", func(r *Review) { r.YouTube = "https://youtu.be/dQw4w9WgXcQ" }, "video ID"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := validReview()
			tc.mutate(&r)
			err := r.Validate()
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("got %v, want error containing %q", err, tc.wantErr)
			}
		})
	}
}

// TestLoadReviewsNamesBadFile checks that errors name the broken file and nothing is returned.
func TestLoadReviewsNamesBadFile(t *testing.T) {
	dir := t.TempDir() // deleted automatically after the test

	good := "---\ntitle: A\ngame: A\nplatforms: [PC]\nscore: 7\nverdict: ok\nstatus: draft\ndate: 2026-01-01\n---\nbody\n"
	bad := "---\ntitle: B\ngame: B\nplatforms: [PC]\nscore: 11\nverdict: ok\nstatus: draft\ndate: 2026-01-01\n---\nbody\n"
	os.WriteFile(filepath.Join(dir, "good.md"), []byte(good), 0o644)
	os.WriteFile(filepath.Join(dir, "bad.md"), []byte(bad), 0o644)

	reviews, err := LoadReviews(dir)
	if err == nil {
		t.Fatal("expected an error for bad.md")
	}
	if !strings.Contains(err.Error(), "bad.md") {
		t.Errorf("error does not name the file: %v", err)
	}
	if reviews != nil {
		t.Errorf("expected no reviews when any file is invalid, got %d", len(reviews))
	}
}
