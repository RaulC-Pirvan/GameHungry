package admin

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/RaulC-Pirvan/GameHungry/internal/content"
)

const dateLayout = "2006-01-02" // the frontmatter date format and <input type="date">

// reviewForm holds the form fields as typed, so an invalid value (score "abc") is shown
// back to the user unchanged instead of being lost in a conversion.
type reviewForm struct {
	IsNew     bool // create form: the slug is editable and must not exist yet
	Slug      string
	Title     string
	Subtitle  string
	Game      string
	Platforms string // comma-separated
	Score     string
	Verdict   string
	Pros      string // one per line
	Cons      string // one per line
	Hero      string
	YouTube   string
	Status    string
	Date      string // YYYY-MM-DD
	Body      string // Markdown
}

// editData is what edit.html receives.
type editData struct {
	Form         reviewForm
	Errors       []string // problems to fix; empty when the form is valid
	Notice       string   // shown when the form is valid
	MediaEnabled bool     // a media bucket is configured
}

// formFromReview fills the form from a review loaded from disk.
func formFromReview(r content.Review) reviewForm {
	return reviewForm{
		Slug:      r.Slug,
		Title:     r.Title,
		Subtitle:  r.Subtitle,
		Game:      r.Game,
		Platforms: strings.Join(r.Platforms, ", "),
		Score:     r.ScoreText(),
		Verdict:   r.Verdict,
		Pros:      strings.Join(r.Pros, "\n"),
		Cons:      strings.Join(r.Cons, "\n"),
		Hero:      r.Hero,
		YouTube:   r.YouTube,
		Status:    r.Status,
		Date:      r.Date.Format(dateLayout),
		Body:      r.Body,
	}
}

// formFromRequest reads the posted fields. Browsers send textarea newlines as \r\n.
func formFromRequest(r *http.Request) reviewForm {
	v := func(name string) string {
		return strings.ReplaceAll(r.PostFormValue(name), "\r\n", "\n")
	}
	return reviewForm{
		Slug:      strings.TrimSpace(v("slug")),
		Title:     v("title"),
		Subtitle:  v("subtitle"),
		Game:      v("game"),
		Platforms: v("platforms"),
		Score:     v("score"),
		Verdict:   v("verdict"),
		Pros:      v("pros"),
		Cons:      v("cons"),
		Hero:      strings.TrimSpace(v("hero")),
		YouTube:   strings.TrimSpace(v("youtube")),
		Status:    v("status"),
		Date:      v("date"),
		Body:      v("body"),
	}
}

// splitList turns "a, b" (sep ",") or one item per line (sep "\n") into trimmed, non-empty items.
func splitList(s, sep string) []string {
	var out []string
	for _, item := range strings.Split(s, sep) {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

// review converts the form into a content.Review and checks it with the same rules the
// generator uses. It returns every problem at once, as messages for the user.
func (f reviewForm) review() (content.Review, []string) {
	var problems []string
	r := content.Review{
		Slug:      f.Slug,
		Title:     strings.TrimSpace(f.Title),
		Subtitle:  strings.TrimSpace(f.Subtitle),
		Game:      strings.TrimSpace(f.Game),
		Platforms: splitList(f.Platforms, ","),
		Verdict:   strings.TrimSpace(f.Verdict),
		Pros:      splitList(f.Pros, "\n"),
		Cons:      splitList(f.Cons, "\n"),
		Hero:      f.Hero,
		YouTube:   f.YouTube,
		Status:    f.Status,
		Body:      f.Body,
	}

	// Score and date are text in the form; Validate only sees them once they parse.
	if s := strings.TrimSpace(f.Score); s == "" {
		problems = append(problems, "score is required")
	} else if score, err := strconv.ParseFloat(s, 64); err != nil {
		problems = append(problems, fmt.Sprintf("score %q is not a number", s))
	} else {
		r.Score = score
	}
	if d := strings.TrimSpace(f.Date); d != "" {
		if date, err := time.Parse(dateLayout, d); err != nil {
			problems = append(problems, fmt.Sprintf("date %q is not YYYY-MM-DD", d))
		} else {
			r.Date = date
		}
	}

	if err := r.Validate(); err != nil {
		for _, line := range strings.Split(err.Error(), "\n") {
			// Skip what was already reported above in clearer words.
			if r.Date.IsZero() && strings.TrimSpace(f.Date) != "" && strings.HasPrefix(line, "date is required") {
				continue
			}
			problems = append(problems, line)
		}
	}
	return r, problems
}

// reviewPath is the file of a slug. Only call it with a slug that passed content.ValidSlug.
func (a *Admin) reviewPath(slug string) string {
	return filepath.Join(a.reviewsDir, slug+".md")
}

// loadForEdit loads the review named in the URL; false (and a 404 already written) if
// the slug is malformed or there is no such file.
func (a *Admin) loadForEdit(w http.ResponseWriter, r *http.Request) (content.Review, bool) {
	slug := r.PathValue("slug")
	if !content.ValidSlug(slug) {
		a.notFound(w, r)
		return content.Review{}, false
	}
	rv, err := content.LoadReview(a.reviewPath(slug))
	if errors.Is(err, os.ErrNotExist) {
		a.notFound(w, r)
		return content.Review{}, false
	}
	if err != nil {
		slog.Error("admin: load review", "slug", slug, "err", err)
		http.Error(w, err.Error(), http.StatusInternalServerError) // local tool: show the reason
		return content.Review{}, false
	}
	return rv, true
}

// newReviewForm shows an empty form: draft, dated today.
func (a *Admin) newReviewForm(w http.ResponseWriter, r *http.Request) {
	f := reviewForm{IsNew: true, Status: "draft", Date: a.now().Format(dateLayout)}
	a.renderEdit(w, r, http.StatusOK, editData{Form: f})
}

// editReviewForm shows the form filled from the review's file.
func (a *Admin) editReviewForm(w http.ResponseWriter, r *http.Request) {
	rv, ok := a.loadForEdit(w, r)
	if !ok {
		return
	}
	a.renderEdit(w, r, http.StatusOK, editData{Form: formFromReview(rv)})
}

// submitNewReview checks a new review; the slug must be free.
func (a *Admin) submitNewReview(w http.ResponseWriter, r *http.Request) {
	f := formFromRequest(r)
	f.IsNew = true
	_, problems := f.review()
	if content.ValidSlug(f.Slug) {
		if _, err := os.Stat(a.reviewPath(f.Slug)); err == nil {
			problems = append(problems, fmt.Sprintf("a review with the slug %q already exists", f.Slug))
		}
	}
	a.answerSubmit(w, r, f, problems)
}

// submitEditReview checks an edited review. The slug comes from the URL, never the form.
func (a *Admin) submitEditReview(w http.ResponseWriter, r *http.Request) {
	rv, ok := a.loadForEdit(w, r)
	if !ok {
		return
	}
	f := formFromRequest(r)
	f.Slug = rv.Slug
	_, problems := f.review()
	a.answerSubmit(w, r, f, problems)
}

// answerSubmit shows the form again: with the problems (422) or as valid (200).
// Writing the file is task 11.9; until then a valid form is only reported as valid.
func (a *Admin) answerSubmit(w http.ResponseWriter, r *http.Request, f reviewForm, problems []string) {
	if len(problems) > 0 {
		a.renderEdit(w, r, http.StatusUnprocessableEntity, editData{Form: f, Errors: problems})
		return
	}
	a.renderEdit(w, r, http.StatusOK, editData{Form: f, Notice: "The review is valid. Saving it to disk arrives in task 11.9."})
}

// renderEdit renders the create/edit page.
func (a *Admin) renderEdit(w http.ResponseWriter, r *http.Request, status int, d editData) {
	title := "New review"
	if !d.Form.IsNew {
		title = "Edit " + d.Form.Slug
	}
	d.MediaEnabled = a.media != nil
	a.render(w, status, "edit", Page{Title: title, CSRF: currentSession(r).csrf, Data: d})
}

// notFound renders the admin 404 for a logged-in user.
func (a *Admin) notFound(w http.ResponseWriter, r *http.Request) {
	a.render(w, http.StatusNotFound, "404", Page{Title: "Not found", CSRF: currentSession(r).csrf, Data: r.URL.Path})
}
