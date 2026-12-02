package content

import (
	"bytes"
	"html/template"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
)

// md is the shared Markdown converter, configured once.
var md = goldmark.New(
	goldmark.WithExtensions(
		extension.GFM,         // tables, strikethrough, task lists, autolinks
		extension.Typographer, // "quotes" -> smart quotes, -- -> en dash
	),
	goldmark.WithParserOptions(
		parser.WithAutoHeadingID(), // <h2 id="gameplay"> so sections can be linked
	),
)

// renderMarkdown converts Markdown to HTML.
// Raw HTML in the source is dropped (goldmark's safe default).
func renderMarkdown(src string) (template.HTML, error) {
	var buf bytes.Buffer
	if err := md.Convert([]byte(src), &buf); err != nil {
		return "", err
	}
	return template.HTML(buf.String()), nil
}
