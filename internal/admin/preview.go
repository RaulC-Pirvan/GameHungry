package admin

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"regexp"
	"strings"

	"github.com/RaulC-Pirvan/GameHungry/internal/content"
	"github.com/RaulC-Pirvan/GameHungry/internal/site"
	"github.com/RaulC-Pirvan/GameHungry/web"
)

// inlineScript matches a <script> without src and captures its code.
var inlineScript = regexp.MustCompile(`(?s)<script>(.*?)</script>`)

// buildPreviewCSP returns the policy of the live preview page. Unlike every other admin page
// it may be framed by the admin itself, and it allows the YouTube embed. Inline scripts of
// the public layout (the theme snippet) are allowed by hash, never with 'unsafe-inline'.
func buildPreviewCSP() (string, error) {
	layout, err := fs.ReadFile(web.FS, "templates/base.html")
	if err != nil {
		return "", err
	}
	scripts := "'self'"
	for _, m := range inlineScript.FindAllSubmatch(layout, -1) {
		if strings.Contains(string(m[1]), "{{") {
			return "", fmt.Errorf("inline script in templates/base.html uses template actions: its hash would change per page")
		}
		sum := sha256.Sum256(m[1])
		scripts += " 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
	}
	return strings.Join([]string{
		"default-src 'self'",
		"script-src " + scripts,
		"img-src 'self' https: data:",                // hero images may be full URLs
		"frame-src https://www.youtube-nocookie.com", // the review's video
		"frame-ancestors 'self'",                     // only the admin's editor may frame it
		"base-uri 'none'",
		"form-action 'self'",
	}, "; "), nil
}

// previewReview renders the posted form with the public review template, exactly as the site
// will show it. The form does not have to be valid: the preview shows whatever parses.
func (a *Admin) previewReview(w http.ResponseWriter, r *http.Request) {
	rv, _ := formFromRequest(r).review() // problems are shown by "Check", not here
	html, err := content.RenderMarkdown(rv.Body)
	if err != nil {
		http.Error(w, "markdown: "+err.Error(), http.StatusUnprocessableEntity)
		return
	}
	rv.HTML = html

	// The author box is part of the real page; a broken about.md only hides it.
	var about *content.About
	if ab, err := content.LoadAbout(a.aboutPath); err != nil {
		slog.Warn("admin preview: about box skipped", "err", err)
	} else {
		about = &ab
	}

	w.Header().Set("Content-Security-Policy", a.previewCSP) // replaces the admin's frame-ancestors 'none'
	a.site.ServePage(w, "review", site.Page{
		Title:       rv.Title,
		Description: rv.Verdict,
		Path:        "/reviews/" + rv.Slug + "/",
		Image:       rv.Hero,
		Data:        rv,
		About:       about,
	})
}
