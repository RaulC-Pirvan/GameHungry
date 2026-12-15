package admin

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPreviewRendersPublicTemplate: the posted form comes back as the real review page.
func TestPreviewRendersPublicTemplate(t *testing.T) {
	ta, c, dir := newFormAdmin(t)
	about := "---\nlinks: []\n---\nI review games.\n"
	if err := os.WriteFile(filepath.Join(dir, "about.md"), []byte(about), 0o644); err != nil {
		t.Fatal(err)
	}
	form := validForm()
	form.Set("body", "## Gameplay\n\nVery **fast**.")
	form.Set("youtube", "dQw4w9WgXcQ")
	form.Set("pros", "Fast")

	code, body := ta.submit(t, c, "/admin/reviews/preview", form)

	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200", code)
	}
	for _, want := range []string{
		"New Game Review",                        // title
		`<h2 id="gameplay">Gameplay</h2>`,        // Markdown rendered
		"<strong>fast</strong>",                  // ...including inline marks
		"youtube-nocookie.com/embed/dQw4w9WgXcQ", // video embed
		"Fast",                                   // verdict box
		"I review games.",                        // about box
		`href="/static/style.css?v=`,             // the public stylesheet, not admin.css
	} {
		if !strings.Contains(body, want) {
			t.Errorf("preview does not contain %q", want)
		}
	}
	if strings.Contains(body, "admin.css") {
		t.Error("preview uses the admin layout")
	}
}

// TestPreviewHeaders: framable by the admin only, YouTube allowed, still not cached or indexed.
func TestPreviewHeaders(t *testing.T) {
	ta, c, _ := newFormAdmin(t)
	form := validForm()
	form.Set("csrf", csrfToken(t, ta.do(http.MethodGet, "/admin/", nil, c).Body.String()))
	rec := ta.do(http.MethodPost, "/admin/reviews/preview", form, c)

	csp := rec.Header().Get("Content-Security-Policy")
	for _, want := range []string{"frame-ancestors 'self'", "frame-src https://www.youtube-nocookie.com"} {
		if !strings.Contains(csp, want) {
			t.Errorf("CSP %q does not contain %q", csp, want)
		}
	}
	for _, bad := range []string{"frame-ancestors 'none'", "unsafe-inline"} {
		if strings.Contains(csp, bad) {
			t.Errorf("CSP %q contains %q", csp, bad)
		}
	}
	if rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("X-Robots-Tag") == "" {
		t.Error("preview lost the admin's no-store / noindex headers")
	}

	// Every inline script on the page must be allowed by its hash, or the browser blocks it.
	for _, m := range inlineScript.FindAllStringSubmatch(rec.Body.String(), -1) {
		sum := sha256.Sum256([]byte(m[1]))
		hash := "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
		if !strings.Contains(csp, hash) {
			t.Errorf("inline script %.40q... is not allowed by the CSP", m[1])
		}
	}
}

// TestPreviewHalfWrittenForm: invalid fields still preview; nothing is required.
func TestPreviewHalfWrittenForm(t *testing.T) {
	ta, c, _ := newFormAdmin(t)
	form := url.Values{"title": {"Just a title"}, "score": {"abc"}, "body": {"Draft *text*"}}

	code, body := ta.submit(t, c, "/admin/reviews/preview", form)

	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200", code)
	}
	if !strings.Contains(body, "Just a title") || !strings.Contains(body, "<em>text</em>") {
		t.Error("half-written form did not render")
	}
}

// TestPreviewProtected: like every action, the preview needs a session and the CSRF token.
func TestPreviewProtected(t *testing.T) {
	ta, c, _ := newFormAdmin(t)
	if rec := ta.do(http.MethodPost, "/admin/reviews/preview", validForm(), nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("no session: status = %d, want 401", rec.Code)
	}
	if rec := ta.do(http.MethodPost, "/admin/reviews/preview", validForm(), c); rec.Code != http.StatusForbidden {
		t.Errorf("no CSRF token: status = %d, want 403", rec.Code)
	}
}

// TestEditPageHasPreview: the form carries the preview button and script.
func TestEditPageHasPreview(t *testing.T) {
	ta, c, _ := newFormAdmin(t)
	body := ta.do(http.MethodGet, "/admin/reviews/full-game/edit", nil, c).Body.String()
	for _, want := range []string{
		`formaction="/admin/reviews/preview"`,
		`formtarget="admin-preview"`,
		`src="/admin/assets/preview.js"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("edit page does not contain %q", want)
		}
	}
}
