// Package site renders pages from the embedded templates.
// Both the preview server and (later) the static generator use it.
package site

import (
	"bytes"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"github.com/RaulC-Pirvan/GameHungry/internal/content"
	"github.com/RaulC-Pirvan/GameHungry/web"
)

// pageNames lists every page template; each is parsed together with base.html.
var pageNames = []string{"home", "review", "404"}

// Page is the data every template receives.
type Page struct {
	Title string         // shown in <title>; empty means just "GameHungry"
	Year  int            // footer year; filled in automatically
	Data  any            // page-specific data (e.g. the list of reviews)
	About *content.About // author box under reviews; nil = not shown
}

// Site holds one parsed template set per page.
type Site struct {
	pages map[string]*template.Template
}

// New parses all templates once, at startup.
func New() (*Site, error) {
	s := &Site{pages: make(map[string]*template.Template)}
	for _, name := range pageNames {
		t, err := template.ParseFS(web.FS, "templates/base.html", "templates/"+name+".html")
		if err != nil {
			return nil, fmt.Errorf("template %s: %w", name, err)
		}
		s.pages[name] = t
	}
	return s, nil
}

// Render writes a full page to w. Works for HTTP responses and for files.
func (s *Site) Render(w io.Writer, name string, p Page) error {
	t, ok := s.pages[name]
	if !ok {
		return fmt.Errorf("unknown page %q", name)
	}
	if p.Year == 0 {
		p.Year = time.Now().Year()
	}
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
	buf.WriteTo(w)
}

// Static returns the CSS, fonts and JS, served under /static/.
func Static() fs.FS {
	sub, err := fs.Sub(web.FS, "static")
	if err != nil {
		panic(err) // only fails if the embed is broken: a programming error
	}
	return sub
}
