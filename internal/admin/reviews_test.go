package admin

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/RaulC-Pirvan/GameHungry/internal/content"
)

// fullReview is a review file using every frontmatter field; the body starts with a blank line.
const fullReview = `---
title: "Full Game Review"
subtitle: "One line"
game: "Full Game"
platforms: [PC, PS5]
score: 7.5
verdict: "Good, not great."
pros:
  - "Pro one"
  - "Pro two"
cons:
  - "Con one"
hero: "/media/full-game/hero.webp"
youtube: "dQw4w9WgXcQ"
status: published
date: 2025-06-01
---

## Intro

Some **text** & more.
`

// newFormAdmin is a logged-in test admin on a content folder holding full-game.md.
func newFormAdmin(t *testing.T) (*testAdmin, *http.Cookie, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "reviews"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "reviews", "full-game.md"), []byte(fullReview), 0o644); err != nil {
		t.Fatal(err)
	}
	ta := newTestAdminIn(t, dir)
	return ta, ta.mustLogin(t), dir
}

// validForm is a complete, valid set of form fields.
func validForm() url.Values {
	return url.Values{
		"slug":      {"new-game"},
		"title":     {"New Game Review"},
		"game":      {"New Game"},
		"platforms": {"PC,  Switch ,"},
		"score":     {"8"},
		"verdict":   {"Fun."},
		"pros":      {"Fast\r\n\r\nPretty"},
		"status":    {"draft"},
		"date":      {"2026-02-03"},
		"body":      {"Text\r\nmore"},
	}
}

// submit posts the form fields (plus the CSRF token) to target.
func (ta *testAdmin) submit(t *testing.T, c *http.Cookie, target string, form url.Values) (int, string) {
	t.Helper()
	form.Set("csrf", csrfToken(t, ta.do(http.MethodGet, "/admin/", nil, c).Body.String()))
	rec := ta.do(http.MethodPost, target, form, c)
	return rec.Code, rec.Body.String()
}

// TestNewReviewForm: an empty draft form dated today, with the slug field and the editor.
func TestNewReviewForm(t *testing.T) {
	ta, c, _ := newFormAdmin(t)
	rec := ta.do(http.MethodGet, "/admin/reviews/new", nil, c)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`action="/admin/reviews/new"`,
		`name="slug"`,
		`<option value="draft" selected>`,
		`value="2026-01-01"`, // the test clock's today
		`name="csrf"`,
		`data-markdown-editor`,
		`src="/admin/assets/editor.js"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("new form does not contain %q", want)
		}
	}
}

// TestEditReviewForm: every field is filled from the file; the slug is fixed by the URL.
func TestEditReviewForm(t *testing.T) {
	ta, c, _ := newFormAdmin(t)
	rec := ta.do(http.MethodGet, "/admin/reviews/full-game/edit", nil, c)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`action="/admin/reviews/full-game/edit"`,
		`value="Full Game Review"`,
		`value="One line"`,
		`value="PC, PS5"`,
		`value="7.5"`,
		`<option value="published" selected>`,
		`value="2025-06-01"`,
		`value="dQw4w9WgXcQ"`,
		`value="/media/full-game/hero.webp"`,
		"Pro one\nPro two</textarea>",
		"Good, not great.</textarea>",
		// The extra newline after <textarea> keeps the body's own leading blank line.
		"spellcheck=\"true\">\n\n## Intro\n\nSome **text** &amp; more.\n</textarea>",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("edit form does not contain %q", want)
		}
	}
	if strings.Contains(body, `name="slug"`) {
		t.Error("edit form lets you change the slug")
	}
}

// TestEditUnknownReview: missing files and malformed slugs (including path tricks) get the 404.
func TestEditUnknownReview(t *testing.T) {
	ta, c, _ := newFormAdmin(t)
	for _, target := range []string{
		"/admin/reviews/nope/edit",
		"/admin/reviews/Full-Game/edit",
		"/admin/reviews/..%2Fabout/edit",
	} {
		if rec := ta.do(http.MethodGet, target, nil, c); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s: status = %d, want 404", target, rec.Code)
		}
	}
	if code, _ := ta.submit(t, c, "/admin/reviews/nope/edit", validForm()); code != http.StatusNotFound {
		t.Errorf("POST to a missing review: status = %d, want 404", code)
	}
}

// TestSubmitInvalid: every problem is listed at once and what was typed is kept.
func TestSubmitInvalid(t *testing.T) {
	ta, c, _ := newFormAdmin(t)
	form := validForm()
	form.Set("slug", "full-game") // taken
	form.Set("title", " ")
	form.Set("score", "abc")
	form.Set("youtube", "https://youtu.be/x")
	form.Set("date", "03/02/2026")

	code, body := ta.submit(t, c, "/admin/reviews/new", form)

	if code != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want 422", code)
	}
	for _, want := range []string{
		"title is required",
		"score &#34;abc&#34; is not a number",
		"date &#34;03/02/2026&#34; is not YYYY-MM-DD",
		"must be the 11-character video ID",
		"a review with the slug &#34;full-game&#34; already exists",
		`value="abc"`, // kept as typed
	} {
		if !strings.Contains(body, want) {
			t.Errorf("response does not contain %q", want)
		}
	}
	if strings.Contains(body, "date is required") {
		t.Error("a bad date is reported twice")
	}
}

// TestSubmitValid: a valid form is reported as valid and nothing is written yet (11.9 saves).
func TestSubmitValid(t *testing.T) {
	ta, c, dir := newFormAdmin(t)

	code, body := ta.submit(t, c, "/admin/reviews/new", validForm())
	if code != http.StatusOK || !strings.Contains(body, "The review is valid.") {
		t.Errorf("new: status = %d, want 200 with the notice", code)
	}
	if _, err := os.Stat(filepath.Join(dir, "reviews", "new-game.md")); !os.IsNotExist(err) {
		t.Error("a file was written; saving belongs to task 11.9")
	}

	// On edit, a slug in the form is ignored: the URL decides which review this is.
	form := validForm()
	form.Set("slug", "something-else")
	code, body = ta.submit(t, c, "/admin/reviews/full-game/edit", form)
	if code != http.StatusOK || !strings.Contains(body, `action="/admin/reviews/full-game/edit"`) {
		t.Errorf("edit: status = %d, want 200 for full-game", code)
	}
}

// TestFormTooLarge: bodies over maxFormBody are refused with 413, not a misleading CSRF error.
func TestFormTooLarge(t *testing.T) {
	ta, c, _ := newFormAdmin(t)
	form := validForm()
	form.Set("body", strings.Repeat("x", maxFormBody))

	if code, _ := ta.submit(t, c, "/admin/reviews/new", form); code != http.StatusRequestEntityTooLarge {
		t.Errorf("status = %d, want 413", code)
	}
}

// TestEditorScript: the editor is served as JavaScript, without a session (like the CSS).
func TestEditorScript(t *testing.T) {
	ta := newTestAdmin(t)
	rec := ta.do(http.MethodGet, "/admin/assets/editor.js", nil, nil)

	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "javascript") {
		t.Errorf("status = %d, content-type = %q", rec.Code, rec.Header().Get("Content-Type"))
	}
}

// TestFormRoundTrip: file -> form -> review gives back the same review, with no problems.
func TestFormRoundTrip(t *testing.T) {
	want, err := content.ParseReview([]byte(fullReview))
	if err != nil {
		t.Fatal(err)
	}
	want.Slug = "full-game"

	got, problems := formFromReview(want).review()
	if len(problems) > 0 {
		t.Fatalf("problems: %v", problems)
	}
	got.HTML = want.HTML // the form never carries rendered HTML
	if !reviewsEqual(got, want) {
		t.Errorf("round trip changed the review:\n got %+v\nwant %+v", got, want)
	}
}

// reviewsEqual compares the fields the form edits.
func reviewsEqual(a, b content.Review) bool {
	return a.Slug == b.Slug && a.Title == b.Title && a.Subtitle == b.Subtitle && a.Game == b.Game &&
		strings.Join(a.Platforms, "|") == strings.Join(b.Platforms, "|") && a.Score == b.Score &&
		a.Verdict == b.Verdict && strings.Join(a.Pros, "|") == strings.Join(b.Pros, "|") &&
		strings.Join(a.Cons, "|") == strings.Join(b.Cons, "|") && a.Hero == b.Hero &&
		a.YouTube == b.YouTube && a.Status == b.Status && a.Date.Equal(b.Date) && a.Body == b.Body
}
