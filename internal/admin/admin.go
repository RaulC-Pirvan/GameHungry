// Package admin is the content editor under /admin/ (phase 11). "blog serve" runs it next to the
// preview, but it is a separate handler with its own routes, templates, styles and security
// headers, and it is never part of the generated public site.
package admin

import (
	"bytes"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"path/filepath"

	"github.com/RaulC-Pirvan/GameHungry/internal/content"
	"github.com/RaulC-Pirvan/GameHungry/web"
)

// pageNames lists every admin page template; each is parsed together with base.html.
var pageNames = []string{"index", "404"}

// Page is the data every admin template receives.
type Page struct {
	Title string // in <title>; empty means just "GameHungry admin"
	Data  any    // page-specific data
}

// Stats is the dashboard's data.
type Stats struct {
	Published int
	Drafts    int
}

// Admin serves everything under /admin/.
type Admin struct {
	reviewsDir string
	pages      map[string]*template.Template
	mux        *http.ServeMux
}

// New parses the admin templates and registers the routes. contentDir is the same folder the
// preview reads (content/).
func New(contentDir string) (*Admin, error) {
	a := &Admin{
		reviewsDir: filepath.Join(contentDir, "reviews"),
		pages:      make(map[string]*template.Template),
		mux:        http.NewServeMux(),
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
	a.mux.HandleFunc("GET /admin/{$}", a.dashboard)
	// Only the stylesheet: the templates live in the same folder and must not be served.
	a.mux.HandleFunc("GET /admin/assets/admin.css", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFileFS(w, r, assets, "admin.css")
	})
	// Anything else under /admin/, any method: the admin's own 404.
	a.mux.HandleFunc("/admin/", func(w http.ResponseWriter, r *http.Request) {
		a.render(w, http.StatusNotFound, "404", Page{Title: "Not found", Data: r.URL.Path})
	})
	return a, nil
}

// ServeHTTP adds the admin's security headers, then routes the request.
func (a *Admin) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")         // drafts and (later) sessions: never kept by browsers or proxies
	h.Set("X-Robots-Tag", "noindex, nofollow") // never in search engines, even if reachable
	h.Set("X-Content-Type-Options", "nosniff") // files are only what their Content-Type says
	h.Set("Referrer-Policy", "same-origin")    // admin URLs never leak to other sites
	h.Set("Content-Security-Policy",           // only our own files; no framing (clickjacking on the forms to come)
		"default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
	a.mux.ServeHTTP(w, r)
}

// dashboard shows how many reviews are published and how many are drafts.
func (a *Admin) dashboard(w http.ResponseWriter, r *http.Request) {
	reviews, err := content.LoadReviews(a.reviewsDir)
	if err != nil {
		slog.Error("admin: load reviews", "err", err)
		http.Error(w, err.Error(), http.StatusInternalServerError) // local tool: show the reason
		return
	}
	var st Stats
	for _, rv := range reviews {
		if rv.Status == "draft" {
			st.Drafts++
		} else {
			st.Published++
		}
	}
	a.render(w, http.StatusOK, "index", Page{Title: "Dashboard", Data: st})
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
