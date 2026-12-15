// Package admin is the content editor under /admin/ (phase 11). "blog serve" runs it next to the
// preview, but it is a separate handler with its own routes, templates, styles and security
// headers, and it is never part of the generated public site.
package admin

import (
	"bytes"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"path/filepath"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/RaulC-Pirvan/GameHungry/internal/content"
	"github.com/RaulC-Pirvan/GameHungry/internal/media"
	"github.com/RaulC-Pirvan/GameHungry/internal/site"
	"github.com/RaulC-Pirvan/GameHungry/web"
)

// pageNames lists every admin page template; each is parsed together with base.html.
var pageNames = []string{"index", "login", "edit", "delete", "publish", "discard", "404"}

// assetNames are the files under web/admin served at /admin/assets/.
var assetNames = []string{"admin.css", "editor.js", "preview.js", "media.js"}

// Config is what the admin needs from its environment.
type Config struct {
	ContentDir   string      // same folder the preview reads (content/)
	PasswordHash string      // bcrypt hash (ADMIN_PASSWORD_HASH); empty disables logging in
	Site         *site.Site  // the public site's templates, for the live preview
	Media        media.Store // the media bucket; nil disables image uploads
	Publisher    Publisher   // the Git clone ContentDir lives in; nil disables Publish
}

// Page is the data every admin template receives.
type Page struct {
	Title string // in <title>; empty means just "GameHungry admin"
	CSRF  string // session's CSRF token; empty when logged out (hides nav and logout)
	Data  any    // page-specific data
}

// Stats counts reviews by status.
type Stats struct {
	Published int
	Drafts    int
}

// Dashboard is the data of the admin home: counts plus every review, drafts included.
type Dashboard struct {
	Stats   Stats
	Reviews []content.Review // as LoadReviews returns them: newest first
	Deleted string           // slug just deleted, for the notice; empty otherwise
	Publish *publishPanel    // unpublished changes; nil when publishing is off
}

// Admin serves everything under /admin/.
type Admin struct {
	reviewsDir   string
	aboutPath    string
	site         *site.Site
	media        media.Store // nil: uploads disabled
	publisher    Publisher   // nil: Publish disabled
	previewCSP   string      // Content-Security-Policy of the live preview page
	passwordHash []byte      // nil: admin disabled
	pages        map[string]*template.Template
	sessions     *sessionStore
	limiter      *loginLimiter
	now          func() time.Time // the clock; tests replace it
	handler      http.Handler     // routes behind cross-origin protection
}

// New parses the admin templates, checks the password hash and registers the routes.
func New(cfg Config) (*Admin, error) {
	if cfg.Site == nil {
		return nil, errors.New("admin: Config.Site is required")
	}
	previewCSP, err := buildPreviewCSP()
	if err != nil {
		return nil, err
	}
	a := &Admin{
		reviewsDir: filepath.Join(cfg.ContentDir, "reviews"),
		aboutPath:  filepath.Join(cfg.ContentDir, "about.md"),
		site:       cfg.Site,
		media:      cfg.Media,
		publisher:  cfg.Publisher,
		previewCSP: previewCSP,
		pages:      make(map[string]*template.Template),
		sessions:   &sessionStore{m: make(map[string]session)},
		limiter:    &loginLimiter{m: make(map[string]failures)},
		now:        time.Now,
	}
	if cfg.PasswordHash != "" {
		// Fail at startup on a mangled hash (e.g. "$" eaten by the shell) instead of at login.
		if _, err := bcrypt.Cost([]byte(cfg.PasswordHash)); err != nil {
			return nil, fmt.Errorf("ADMIN_PASSWORD_HASH is not a valid bcrypt hash: %w", err)
		}
		a.passwordHash = []byte(cfg.PasswordHash)
	}
	for _, name := range pageNames {
		t, err := template.ParseFS(web.FS, "admin/base.html", "admin/"+name+".html")
		if err != nil {
			return nil, fmt.Errorf("admin template %s: %w", name, err)
		}
		a.pages[name] = t
	}

	assets, err := fs.Sub(web.FS, "admin")
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	// Public: the login form and the static files.
	mux.HandleFunc("GET /admin/login", a.loginPage)
	mux.HandleFunc("POST /admin/login", a.login)
	// Only the listed files: the templates live in the same folder and must not be served.
	for _, name := range assetNames {
		mux.HandleFunc("GET /admin/assets/"+name, func(w http.ResponseWriter, r *http.Request) {
			http.ServeFileFS(w, r, assets, name)
		})
	}
	// Everything else needs a session.
	mux.HandleFunc("GET /admin/{$}", a.requireAuth(a.dashboard))
	mux.HandleFunc("POST /admin/logout", a.requireAuth(a.logout))
	mux.HandleFunc("GET /admin/reviews/new", a.requireAuth(a.newReviewForm))
	mux.HandleFunc("POST /admin/reviews/new", a.requireAuth(a.submitNewReview))
	mux.HandleFunc("GET /admin/reviews/{slug}/edit", a.requireAuth(a.editReviewForm))
	mux.HandleFunc("POST /admin/reviews/{slug}/edit", a.requireAuth(a.submitEditReview))
	mux.HandleFunc("POST /admin/reviews/preview", a.requireAuth(a.previewReview))
	mux.HandleFunc("GET /admin/media", a.requireAuth(a.listImages))
	mux.HandleFunc("POST /admin/media", a.requireAuthLimit(maxUploadBody, a.uploadImage))
	mux.HandleFunc("GET /admin/reviews/{slug}/delete", a.requireAuth(a.confirmDelete))
	mux.HandleFunc("POST /admin/reviews/{slug}/delete", a.requireAuth(a.deleteReview))
	mux.HandleFunc("POST /admin/publish", a.requireAuth(a.publishContent))
	mux.HandleFunc("GET /admin/publish/discard", a.requireAuth(a.confirmDiscard))
	mux.HandleFunc("POST /admin/publish/discard", a.requireAuth(a.discardChanges))
	// Anything else under /admin/, any method: the admin's own 404 (only for logged-in users).
	mux.HandleFunc("/admin/", a.requireAuth(a.notFound))

	// Rejects unsafe cross-origin browser requests (Sec-Fetch-Site / Origin), login included.
	a.handler = http.NewCrossOriginProtection().Handler(mux)
	return a, nil
}

// ServeHTTP adds the admin's security headers, then routes the request.
func (a *Admin) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")         // drafts and sessions: never kept by browsers or proxies
	h.Set("X-Robots-Tag", "noindex, nofollow") // never in search engines, even if reachable
	h.Set("X-Content-Type-Options", "nosniff") // files are only what their Content-Type says
	h.Set("Referrer-Policy", "same-origin")    // admin URLs never leak to other sites
	h.Set("Content-Security-Policy",           // only our own files; no framing (clickjacking on the forms)
		"default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
	a.handler.ServeHTTP(w, r)
}

// dashboard lists every review (drafts and published) with its counts. Content is re-read on
// every request, like the preview, so edits made outside the admin show up on refresh.
func (a *Admin) dashboard(w http.ResponseWriter, r *http.Request) {
	reviews, err := content.LoadReviews(a.reviewsDir)
	if err != nil {
		slog.Error("admin: load reviews", "err", err)
		http.Error(w, err.Error(), http.StatusInternalServerError) // local tool: show the reason
		return
	}
	panel, err := a.panel(r.URL.Query())
	if err != nil {
		slog.Error("admin: git status", "err", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	d := Dashboard{Reviews: reviews, Publish: panel}
	// Set by the redirect after a delete. Only a valid slug is shown, so the URL can't inject text.
	if s := r.URL.Query().Get("deleted"); content.ValidSlug(s) {
		d.Deleted = s
	}
	for _, rv := range reviews {
		if rv.Status == "draft" {
			d.Stats.Drafts++
		} else {
			d.Stats.Published++
		}
	}
	a.render(w, http.StatusOK, "index", Page{Title: "Reviews", CSRF: currentSession(r).csrf, Data: d})
}

// render writes an admin page with the given status. Renders into a buffer first,
// so a template error becomes a clean 500.
func (a *Admin) render(w http.ResponseWriter, status int, name string, p Page) {
	var buf bytes.Buffer
	if err := a.pages[name].ExecuteTemplate(&buf, "base", p); err != nil {
		slog.Error("admin: render failed", "page", name, "err", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if _, err := buf.WriteTo(w); err != nil {
		slog.Debug("admin: write response failed", "page", name, "err", err)
	}
}
