// Package site renders pages from the embedded templates.
// Both the preview server and the static generator use it.
package site

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/RaulC-Pirvan/GameHungry/internal/content"
	"github.com/RaulC-Pirvan/GameHungry/internal/mediapath"
	"github.com/RaulC-Pirvan/GameHungry/web"
)

// DefaultDescription is used for pages that don't set their own (e.g. the home page).
const DefaultDescription = "Written versions of my YouTube game reviews."

// pageNames lists every page template; each is parsed together with base.html.
var pageNames = []string{"home", "review", "404"}

// Page is the data every template receives.
type Page struct {
	Title       string         // shown in <title> and og:title; empty means just "GameHungry"
	Description string         // meta description and og:description; empty means DefaultDescription
	Path        string         // page path, e.g. "/reviews/x/"; used for canonical and og:url
	Image       string         // og:image; a path ("/media/...") or a full URL
	Year        int            // footer year; filled in automatically
	BaseURL     string         // public site URL; filled in from Site.BaseURL
	Data        any            // page-specific data (e.g. the list of reviews)
	About       *content.About // author box under reviews; nil = not shown
}

// AbsURL turns a path into a full URL using BaseURL. Full URLs are returned unchanged.
func (p Page) AbsURL(path string) string {
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		return path
	}
	return strings.TrimSuffix(p.BaseURL, "/") + path
}

// Site holds one parsed template set per page.
type Site struct {
	BaseURL string // e.g. https://gamehungry.example; empty in the local preview
	pages   map[string]*template.Template
}

// New parses all templates once, at startup.
func New() (*Site, error) {
	versions, err := assetVersions()
	if err != nil {
		return nil, fmt.Errorf("hash static files: %w", err)
	}
	funcs := template.FuncMap{
		// asset adds a content hash to a static file's URL: a changed file gets a new URL, so
		// browsers may cache it for a year. An unknown path fails the render instead of a broken link.
		"asset": func(path string) (string, error) {
			v, ok := versions[path]
			if !ok {
				return "", fmt.Errorf("asset %q not found in web/static", path)
			}
			return path + "?v=" + v, nil
		},
		// srcset lists the WebP variants of an uploaded image ("" for any other path), and
		// imageSizes says how wide images are shown, so browsers pick the smallest sharp file.
		"srcset":     mediapath.Srcset,
		"imageSizes": func() string { return mediapath.Sizes },
	}

	s := &Site{pages: make(map[string]*template.Template)}
	for _, name := range pageNames {
		t, err := template.New(name).Funcs(funcs).ParseFS(web.FS, "templates/base.html", "templates/"+name+".html")
		if err != nil {
			return nil, fmt.Errorf("template %s: %w", name, err)
		}
		s.pages[name] = t
	}
	return s, nil
}

// assetVersions maps every static file's URL ("/static/style.css") to a short hash of its content.
func assetVersions() (map[string]string, error) {
	static := Static()
	versions := make(map[string]string)
	err := fs.WalkDir(static, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(static, path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		versions["/static/"+path] = hex.EncodeToString(sum[:])[:10] // 10 hex chars: collisions are not a concern here
		return nil
	})
	return versions, err
}

// Render writes a full page to w. Works for HTTP responses and for files.
func (s *Site) Render(w io.Writer, name string, p Page) error {
	t, ok := s.pages[name]
	if !ok {
		return fmt.Errorf("unknown page %q", name)
	}
	// Fill in site-wide defaults.
	if p.Year == 0 {
		p.Year = time.Now().Year()
	}
	if p.Description == "" {
		p.Description = DefaultDescription
	}
	p.BaseURL = s.BaseURL
	return t.ExecuteTemplate(w, "base", p)
}

// ServePage renders a page with status 200.
func (s *Site) ServePage(w http.ResponseWriter, name string, p Page) {
	s.ServeStatus(w, http.StatusOK, name, p)
}

// ServeStatus renders a page with any status code (e.g. 404).
// Renders into a buffer first, so a template error becomes a clean 500.
func (s *Site) ServeStatus(w http.ResponseWriter, status int, name string, p Page) {
	var buf bytes.Buffer
	if err := s.Render(&buf, name, p); err != nil {
		slog.Error("render failed", "page", name, "err", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status) // must come after headers are set, before the body
	// The status is already sent, so a failed write (usually a client that left) can only be logged.
	if _, err := buf.WriteTo(w); err != nil {
		slog.Debug("write response failed", "page", name, "err", err)
	}
}

// Static returns the CSS, fonts and JS, served under /static/.
func Static() fs.FS {
	sub, err := fs.Sub(web.FS, "static")
	if err != nil {
		panic(err) // only fails if the embed is broken: a programming error
	}
	return sub
}
