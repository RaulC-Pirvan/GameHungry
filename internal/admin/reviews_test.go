package admin

import (
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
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

// editVersion reads the version field of the edit form, as the browser would send it back.
func editVersion(t *testing.T, ta *testAdmin, c *http.Cookie, slug string) string {
	t.Helper()
	body := ta.do(http.MethodGet, "/admin/reviews/"+slug+"/edit", nil, c).Body.String()
	m := regexp.MustCompile(`name="version" value="([0-9a-f]{64})"`).FindStringSubmatch(body)
	if m == nil {
		t.Fatal("edit form has no version field")
	}
	return m[1]
}

// noTempFiles fails if a temp file was left in content/reviews.
func noTempFiles(t *testing.T, dir string) {
	t.Helper()
	tmp, _ := filepath.Glob(filepath.Join(dir, "reviews", ".*.tmp"))
	if len(tmp) > 0 {
		t.Errorf("temp files left behind: %v", tmp)
	}
}

// TestSaveNewReview: a valid new review is written in the hand-written format, readable by
// the site, and the browser is sent to its edit page.
func TestSaveNewReview(t *testing.T) {
	ta, c, dir := newFormAdmin(t)
	rec := ta.do(http.MethodPost, "/admin/reviews/new", withCSRF(t, ta, c, validForm()), c)

	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/reviews/new-game/edit?saved=1" {
		t.Fatalf("status = %d, Location = %q", rec.Code, rec.Header().Get("Location"))
	}
	path := filepath.Join(dir, "reviews", "new-game.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := "---\ntitle: \"New Game Review\"\nsubtitle: \"\"\ngame: \"New Game\"\nplatforms: [PC, Switch]\n" +
		"score: 8\nverdict: \"Fun.\"\npros:\n  - \"Fast\"\n  - \"Pretty\"\ncons: []\nhero: \"\"\nyoutube: \"\"\n" +
		"status: draft\ndate: 2026-02-03\n---\n\nText\nmore\n"
	if string(data) != want {
		t.Errorf("file:\n%s\nwant:\n%s", data, want)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o644 {
		t.Errorf("mode = %v, want 0644", info.Mode().Perm())
	}
	if _, err := content.LoadReviews(filepath.Join(dir, "reviews")); err != nil {
		t.Errorf("the site can't load the saved review: %v", err)
	}
	noTempFiles(t, dir)

	page := ta.do(http.MethodGet, "/admin/reviews/new-game/edit?saved=1", nil, c).Body.String()
	if !strings.Contains(page, "Saved content/reviews/new-game.md") {
		t.Error("no saved notice after the redirect")
	}
}

// TestSaveEditedReview: the edit replaces the file; the slug in the form is ignored.
func TestSaveEditedReview(t *testing.T) {
	ta, c, dir := newFormAdmin(t)
	form := validForm()
	form.Set("slug", "something-else")
	form.Set("title", "Changed Title")
	form.Set("version", editVersion(t, ta, c, "full-game"))

	rec := ta.do(http.MethodPost, "/admin/reviews/full-game/edit", withCSRF(t, ta, c, form), c)

	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/reviews/full-game/edit?saved=1" {
		t.Fatalf("status = %d, Location = %q", rec.Code, rec.Header().Get("Location"))
	}
	got, err := content.LoadReview(filepath.Join(dir, "reviews", "full-game.md"))
	if err != nil || got.Title != "Changed Title" {
		t.Errorf("saved title = %q, err = %v", got.Title, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "reviews", "something-else.md")); !os.IsNotExist(err) {
		t.Error("the form's slug created another file")
	}
	noTempFiles(t, dir)
}

// TestSaveUnchangedKeepsFile: opening and saving without changes rewrites the same bytes.
func TestSaveUnchangedKeepsFile(t *testing.T) {
	ta, c, dir := newFormAdmin(t)
	path := filepath.Join(dir, "reviews", "full-game.md")
	before, _ := os.ReadFile(path)

	rv, err := content.ParseReview(before)
	if err != nil {
		t.Fatal(err)
	}
	rv.Slug = "full-game"
	f := formFromReview(rv)
	form := url.Values{
		"title": {f.Title}, "subtitle": {f.Subtitle}, "game": {f.Game}, "platforms": {f.Platforms},
		"score": {f.Score}, "verdict": {f.Verdict}, "pros": {f.Pros}, "cons": {f.Cons}, "hero": {f.Hero},
		"youtube": {f.YouTube}, "status": {f.Status}, "date": {f.Date}, "body": {f.Body},
		"version": {editVersion(t, ta, c, "full-game")},
	}
	if rec := ta.do(http.MethodPost, "/admin/reviews/full-game/edit", withCSRF(t, ta, c, form), c); rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d", rec.Code)
	}
	after, _ := os.ReadFile(path)
	if string(after) != string(before) {
		t.Errorf("unchanged save rewrote the file:\n%s\nwas:\n%s", after, before)
	}
}

// TestSaveConflict: if the file changed after the form was opened, Save refuses and keeps
// both the file and what was typed.
func TestSaveConflict(t *testing.T) {
	ta, c, dir := newFormAdmin(t)
	path := filepath.Join(dir, "reviews", "full-game.md")
	version := editVersion(t, ta, c, "full-game")

	changed := strings.Replace(fullReview, "Good, not great.", "Edited by hand.", 1)
	if err := os.WriteFile(path, []byte(changed), 0o644); err != nil {
		t.Fatal(err)
	}
	form := validForm()
	form.Set("title", "My edit")
	form.Set("version", version)
	rec := ta.do(http.MethodPost, "/admin/reviews/full-game/edit", withCSRF(t, ta, c, form), c)

	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "changed on disk") {
		t.Errorf("status = %d, want 409 with the explanation", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `value="My edit"`) {
		t.Error("the typed text was lost")
	}
	if data, _ := os.ReadFile(path); string(data) != changed {
		t.Error("the file edited by hand was overwritten")
	}

	// A form without any version (e.g. hand-crafted) can't overwrite either.
	form.Del("version")
	if rec := ta.do(http.MethodPost, "/admin/reviews/full-game/edit", withCSRF(t, ta, c, form), c); rec.Code != http.StatusConflict {
		t.Errorf("no version: status = %d, want 409", rec.Code)
	}
}

// TestSaveInvalidWritesNothing: problems are shown and nothing is written.
func TestSaveInvalidWritesNothing(t *testing.T) {
	ta, c, dir := newFormAdmin(t)
	form := validForm()
	form.Set("score", "11")
	if rec := ta.do(http.MethodPost, "/admin/reviews/new", withCSRF(t, ta, c, form), c); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want 422", rec.Code)
	}
	if _, err := os.Stat(filepath.Join(dir, "reviews", "new-game.md")); !os.IsNotExist(err) {
		t.Error("an invalid review was written")
	}
}

// TestWriteFileAtomicNoOverwrite: creating never replaces an existing file.
func TestWriteFileAtomicNoOverwrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "x.md")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(path, []byte("new"), false); !errors.Is(err, errExists) {
		t.Errorf("err = %v, want errExists", err)
	}
	if data, _ := os.ReadFile(path); string(data) != "old" {
		t.Errorf("file = %q, want it untouched", data)
	}
	if err := writeFileAtomic(path, []byte("new"), true); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != "new" {
		t.Errorf("file = %q after overwrite", data)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".*.tmp")); len(left) > 0 {
		t.Errorf("temp files left: %v", left)
	}
}

// withCSRF adds the session's CSRF token to a form.
func withCSRF(t *testing.T, ta *testAdmin, c *http.Cookie, form url.Values) url.Values {
	t.Helper()
	form.Set("csrf", csrfToken(t, ta.do(http.MethodGet, "/admin/", nil, c).Body.String()))
	return form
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

// TestCreateExistingSlug: "New review" with the slug of an existing review is listed as a
// problem (422), keeps the typed text and never touches the existing file. (A file appearing
// between that check and the write is caught by writeFileAtomic: TestWriteFileAtomicNoOverwrite.)
func TestCreateExistingSlug(t *testing.T) {
	ta, c, dir := newFormAdmin(t)
	form := validForm()
	form.Set("slug", "full-game")
	rec := ta.do(http.MethodPost, "/admin/reviews/new", withCSRF(t, ta, c, form), c)

	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `the slug &#34;full-game&#34; already exists`) {
		t.Errorf("status = %d, want 422 with the explanation", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `value="New Game Review"`) {
		t.Error("the typed text was lost")
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "reviews", "full-game.md")); string(data) != fullReview {
		t.Error("the existing review was changed")
	}
	noTempFiles(t, dir)
}

// TestCreateMissingScore: an empty score is its own problem, not a parse error.
func TestCreateMissingScore(t *testing.T) {
	ta, c, _ := newFormAdmin(t)
	form := validForm()
	form.Set("score", "  ")
	rec := ta.do(http.MethodPost, "/admin/reviews/new", withCSRF(t, ta, c, form), c)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "score is required") {
		t.Errorf("status = %d, want 422 with %q", rec.Code, "score is required")
	}
}

// TestEditInvalidKeepsFile: an invalid edit of an existing review lists the problems, keeps
// what was typed and leaves the file as it was.
func TestEditInvalidKeepsFile(t *testing.T) {
	ta, c, dir := newFormAdmin(t)
	form := validForm()
	form.Set("version", editVersion(t, ta, c, "full-game"))
	form.Set("title", "Half-edited")
	form.Set("score", "11")
	form.Set("date", "yesterday")
	rec := ta.do(http.MethodPost, "/admin/reviews/full-game/edit", withCSRF(t, ta, c, form), c)

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{`value="Half-edited"`, "score", "date"} {
		if !strings.Contains(body, want) {
			t.Errorf("page does not contain %q", want)
		}
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "reviews", "full-game.md")); string(data) != fullReview {
		t.Error("an invalid edit changed the file")
	}
}

// TestEditMissingReview: saving a review that doesn't exist (deleted in another tab) is a 404
// and doesn't create it: only "New review" creates files.
func TestEditMissingReview(t *testing.T) {
	ta, c, dir := newFormAdmin(t)
	rec := ta.do(http.MethodPost, "/admin/reviews/gone/edit", withCSRF(t, ta, c, validForm()), c)
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
	if _, err := os.Stat(filepath.Join(dir, "reviews", "gone.md")); !os.IsNotExist(err) {
		t.Error("editing a missing review created it")
	}
}
