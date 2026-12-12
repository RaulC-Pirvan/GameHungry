// Package generator renders the whole public site into a folder of static files.
package generator

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/RaulC-Pirvan/GameHungry/internal/content"
	"github.com/RaulC-Pirvan/GameHungry/internal/site"
)

// Result summarizes what was written.
type Result struct {
	Pages   int // HTML files written
	Reviews int // published reviews
	Drafts  int // drafts skipped
}

// Generate renders all published content from contentDir into outDir.
// outDir is emptied first, so deleted reviews disappear from the site too.
func Generate(s *site.Site, contentDir, outDir string) (Result, error) {
	var res Result

	if err := checkOutDir(outDir); err != nil {
		return res, err
	}

	// Load and validate everything before touching the output folder.
	reviews, err := content.LoadReviews(filepath.Join(contentDir, "reviews"))
	if err != nil {
		return res, err
	}
	about, err := content.LoadAbout(filepath.Join(contentDir, "about.md"))
	if err != nil {
		return res, err
	}

	// Drafts never reach the public site.
	published := make([]content.Review, 0, len(reviews))
	for _, r := range reviews {
		if r.Status == "published" {
			published = append(published, r)
		} else {
			res.Drafts++
		}
	}
	res.Reviews = len(published)

	// Empty the folder but keep it: it may be a Docker volume mount, which can't be removed.
	if err := emptyDir(outDir); err != nil {
		return res, fmt.Errorf("clean %s: %w", outDir, err)
	}

	// writePage renders one template into outDir/rel.
	writePage := func(rel, name string, p site.Page) error {
		path := filepath.Join(outDir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		f, err := os.Create(path)
		if err != nil {
			return err
		}
		if err := s.Render(f, name, p); err != nil {
			_ = f.Close() // the render error is the one worth returning
			return fmt.Errorf("%s: %w", rel, err)
		}
		if err := f.Close(); err != nil { // Close can fail too (e.g. disk full)
			return err
		}
		res.Pages++
		return nil
	}

	if err := writePage("index.html", "home", site.Page{Path: "/", Data: published}); err != nil {
		return res, err
	}
	for _, r := range published {
		rel := filepath.Join("reviews", r.Slug, "index.html") // URL: /reviews/<slug>/
		p := site.Page{
			Title:       r.Title,
			Description: r.Verdict, // the verdict is the best one-line summary
			Path:        "/reviews/" + r.Slug + "/",
			Image:       r.Hero,
			Data:        r,
			About:       &about,
		}
		if err := writePage(rel, "review", p); err != nil {
			return res, err
		}
	}
	if err := writePage("404.html", "404", site.Page{Title: "Not found"}); err != nil {
		return res, err
	}

	// Same CSS, fonts and JS the preview serves under /static/.
	if err := os.CopyFS(filepath.Join(outDir, "static"), site.Static()); err != nil {
		return res, fmt.Errorf("copy static files: %w", err)
	}
	return res, nil
}

// checkOutDir refuses paths where emptying the folder would be a disaster.
func checkOutDir(outDir string) error {
	clean := filepath.Clean(outDir)
	if clean == "." || clean == "/" || clean == ".." || outDir == "" {
		return fmt.Errorf("refusing to use %q as output: it would be emptied", outDir)
	}
	return nil
}

// emptyDir deletes everything inside dir but keeps dir itself; creates it if missing.
func emptyDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return os.MkdirAll(dir, 0o755) // first run: nothing to clean
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}
	return nil
}
