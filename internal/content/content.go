// Package content loads reviews and the about box from Markdown files with YAML frontmatter.
package content

import (
	"bytes"
	"errors"
	"fmt"
	"html/template" // NEW
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Review is one game review: frontmatter fields plus the Markdown body.
type Review struct {
	Slug      string        `yaml:"-"` // from the file name, not the YAML
	Title     string        `yaml:"title"`
	Subtitle  string        `yaml:"subtitle"`
	Game      string        `yaml:"game"`
	Platforms []string      `yaml:"platforms"`
	Score     float64       `yaml:"score"`
	Verdict   string        `yaml:"verdict"`
	Pros      []string      `yaml:"pros"`
	Cons      []string      `yaml:"cons"`
	Hero      string        `yaml:"hero"`
	YouTube   string        `yaml:"youtube"`
	Status    string        `yaml:"status"`
	Date      time.Time     `yaml:"date"`
	Body      string        `yaml:"-"` // raw Markdown
	HTML      template.HTML `yaml:"-"` // NEW: rendered body, safe to put in templates
}

// Link is a named URL shown in the about box.
type Link struct {
	Name string `yaml:"name"`
	URL  string `yaml:"url"`
}

// About is the author box shown under every review.
type About struct {
	Avatar string        `yaml:"avatar"`
	Links  []Link        `yaml:"links"`
	Body   string        `yaml:"-"` // raw Markdown
	HTML   template.HTML `yaml:"-"` // NEW: rendered body
}

// splitFrontmatter separates "---\n<yaml>\n---\n<body>" into its two parts.
func splitFrontmatter(data []byte) (front, body []byte, err error) {
	// Normalize Windows line endings so the "---" checks work either way.
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))

	if !bytes.HasPrefix(data, []byte("---\n")) {
		return nil, nil, errors.New("missing frontmatter: file must start with ---")
	}
	rest := data[len("---\n"):]

	end := bytes.Index(rest, []byte("\n---\n"))
	if end == -1 {
		// Closing "---" may be the very last line, with no body after it.
		if bytes.HasSuffix(rest, []byte("\n---")) {
			return rest[:len(rest)-len("\n---")], nil, nil
		}
		return nil, nil, errors.New("unterminated frontmatter: missing closing ---")
	}
	return rest[:end], rest[end+len("\n---\n"):], nil
}

// decodeStrict decodes YAML into v and rejects unknown keys (catches typos).
func decodeStrict(front []byte, v any) error {
	dec := yaml.NewDecoder(bytes.NewReader(front))
	dec.KnownFields(true)
	return dec.Decode(v)
}

// ParseReview parses a review file's contents. Slug is left empty.
func ParseReview(data []byte) (Review, error) {
	var r Review
	front, body, err := splitFrontmatter(data)
	if err != nil {
		return r, err
	}
	if err := decodeStrict(front, &r); err != nil {
		return r, fmt.Errorf("frontmatter: %w", err)
	}
	r.Body = string(body)

	// NEW: render the Markdown body to HTML.
	if r.HTML, err = renderMarkdown(r.Body); err != nil {
		return r, fmt.Errorf("markdown: %w", err)
	}
	return r, nil
}

// LoadReview reads a review from disk; the slug is the file name without ".md".
func LoadReview(path string) (Review, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Review{}, err
	}
	r, err := ParseReview(data)
	if err != nil {
		return r, fmt.Errorf("%s: %w", filepath.Base(path), err) // name the file in errors
	}
	r.Slug = strings.TrimSuffix(filepath.Base(path), ".md")
	return r, nil
}

// LoadAbout reads and validates the about box from disk.
func LoadAbout(path string) (About, error) {
	var a About
	data, err := os.ReadFile(path)
	if err != nil {
		return a, err
	}
	front, body, err := splitFrontmatter(data)
	if err != nil {
		return a, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	if err := decodeStrict(front, &a); err != nil {
		return a, fmt.Errorf("%s: frontmatter: %w", filepath.Base(path), err)
	}
	a.Body = string(body)

	// Render the Markdown body to HTML.
	if a.HTML, err = renderMarkdown(a.Body); err != nil {
		return a, fmt.Errorf("%s: markdown: %w", filepath.Base(path), err)
	}

	// NEW: validate links.
	if err := a.Validate(); err != nil {
		return a, fmt.Errorf("%s: %s", filepath.Base(path), strings.ReplaceAll(err.Error(), "\n", "; "))
	}
	return a, nil
}
