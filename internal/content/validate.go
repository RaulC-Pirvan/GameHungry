package content

import (
	"errors"
	"fmt"
	"math"
	"net/url"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var (
	slugRe      = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`) // e.g. battlefield-3-campaign
	youtubeIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)      // YouTube IDs are 11 chars
)

// ValidSlug reports whether s can be a review's file name (and URL): lowercase letters,
// digits and single hyphens. It also rules out path tricks such as "../x".
func ValidSlug(s string) bool {
	return slugRe.MatchString(s)
}

// Validate checks a review against docs/content-format.md and returns all problems at once.
func (r Review) Validate() error {
	var errs []error

	if !ValidSlug(r.Slug) {
		errs = append(errs, fmt.Errorf("file name %q must be lowercase letters, digits and hyphens", r.Slug))
	}
	if strings.TrimSpace(r.Title) == "" {
		errs = append(errs, errors.New("title is required"))
	}
	if strings.TrimSpace(r.Game) == "" {
		errs = append(errs, errors.New("game is required"))
	}
	if len(r.Platforms) == 0 {
		errs = append(errs, errors.New("at least one platform is required"))
	}
	if r.Score < 0 || r.Score > 10 {
		errs = append(errs, fmt.Errorf("score %v is outside 0–10", r.Score))
	} else if !oneDecimal(r.Score) {
		errs = append(errs, fmt.Errorf("score %v has more than one decimal", r.Score))
	}
	if strings.TrimSpace(r.Verdict) == "" {
		errs = append(errs, errors.New("verdict is required"))
	}
	if r.Status != "draft" && r.Status != "published" {
		errs = append(errs, fmt.Errorf("status must be draft or published, got %q", r.Status))
	}
	if r.Date.IsZero() {
		errs = append(errs, errors.New("date is required (YYYY-MM-DD)"))
	}
	if r.YouTube != "" && !youtubeIDRe.MatchString(r.YouTube) {
		errs = append(errs, fmt.Errorf("youtube %q must be the 11-character video ID, not a URL", r.YouTube))
	}

	return errors.Join(errs...) // nil when errs is empty
}

// Validate checks the about box links.
func (a About) Validate() error {
	var errs []error
	for i, l := range a.Links {
		if strings.TrimSpace(l.Name) == "" {
			errs = append(errs, fmt.Errorf("links[%d]: name is required", i))
		}
		u, err := url.Parse(l.URL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			errs = append(errs, fmt.Errorf("links[%d]: url %q must be absolute (https://...)", i, l.URL))
		}
	}
	return errors.Join(errs...)
}

// oneDecimal reports whether s has at most one decimal (6.5 ok, 6.55 not).
// Uses a tolerance because floats like 7.3 are not stored exactly.
func oneDecimal(s float64) bool {
	return math.Abs(s*10-math.Round(s*10)) < 1e-9
}

// LoadReviews loads and validates every *.md in dir, newest first.
// If any file is invalid, it returns all problems and no reviews.
func LoadReviews(dir string) ([]Review, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.md"))
	if err != nil {
		return nil, err
	}

	var reviews []Review
	var errs []error
	for _, p := range paths {
		name := filepath.Base(p)

		r, err := LoadReview(p)
		if err != nil {
			errs = append(errs, err) // already prefixed with the file name
			continue
		}
		if err := r.Validate(); err != nil {
			// One line per file: "x.md: title is required; score 11 is outside 0–10"
			errs = append(errs, fmt.Errorf("%s: %s", name, strings.ReplaceAll(err.Error(), "\n", "; ")))
			continue
		}
		reviews = append(reviews, r)
	}

	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}

	// Newest first.
	sort.Slice(reviews, func(i, j int) bool { return reviews[i].Date.After(reviews[j].Date) })
	return reviews, nil
}
