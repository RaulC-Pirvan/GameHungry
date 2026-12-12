package content

import (
	"fmt"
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
	// A failed setup must stop the test, or it could pass for the wrong reason.
	if err := os.WriteFile(filepath.Join(dir, "good.md"), []byte(good), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bad.md"), []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}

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

// writeReview writes a minimal valid review file; tests override what they need.
func writeReview(t *testing.T, dir, name, date string, score float64) {
	t.Helper() // failures point at the caller, not this line
	data := fmt.Sprintf("---\ntitle: T\ngame: G\nplatforms: [PC]\nscore: %v\nverdict: ok\nstatus: draft\ndate: %s\n---\nbody\n", score, date)
	if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestValidateScoreBoundaries: the edges of the 0–10 range are valid.
func TestValidateScoreBoundaries(t *testing.T) {
	for _, s := range []float64{0, 0.1, 9.9, 10} {
		r := validReview()
		r.Score = s
		if err := r.Validate(); err != nil {
			t.Errorf("score %v rejected: %v", s, err)
		}
	}
}

// TestLoadReviewsSortedNewestFirst checks the list order.
func TestLoadReviewsSortedNewestFirst(t *testing.T) {
	dir := t.TempDir()
	writeReview(t, dir, "older.md", "2026-01-01", 7)
	writeReview(t, dir, "newer.md", "2026-06-01", 8)

	reviews, err := LoadReviews(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(reviews) != 2 || reviews[0].Slug != "newer" || reviews[1].Slug != "older" {
		t.Errorf("order = %v, want [newer older]", slugs(reviews))
	}
}

// TestLoadReviewsCaseDuplicate: on Linux both files can exist; the uppercase one is rejected.
func TestLoadReviewsCaseDuplicate(t *testing.T) {
	dir := t.TempDir()
	writeReview(t, dir, "battlefield.md", "2026-01-01", 7)
	writeReview(t, dir, "Battlefield.md", "2026-01-01", 7)

	_, err := LoadReviews(dir)
	if err == nil || !strings.Contains(err.Error(), "Battlefield.md") {
		t.Errorf("got %v, want an error naming Battlefield.md", err)
	}
}

// slugs is a small helper for readable failure messages.
func slugs(rs []Review) []string {
	out := make([]string, 0, len(rs))
	for _, r := range rs {
		out = append(out, r.Slug)
	}
	return out
}
