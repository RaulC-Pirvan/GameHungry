package content

import (
	"bytes"
	"html/template"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"github.com/RaulC-Pirvan/GameHungry/internal/mediapath"
)

// md is the shared Markdown converter, configured once.
var md = goldmark.New(
	goldmark.WithExtensions(
		extension.GFM,         // tables, strikethrough, task lists, autolinks
		extension.Typographer, // "quotes" -> smart quotes, -- -> en dash
	),
	goldmark.WithParserOptions(
		parser.WithAutoHeadingID(), // <h2 id="gameplay"> so sections can be linked
		// Runs after parsing, before rendering: adds srcset & co. to images.
		parser.WithASTTransformers(util.Prioritized(imageAttrs{}, 100)),
	),
)

// imageAttrs gives every image lazy loading, and uploaded images (largest WebP variant
// paths) their srcset and sizes, so a phone downloads the 480 px file, not the 1920 px one.
type imageAttrs struct{}

// Transform walks the parsed document and sets attributes on image nodes.
func (imageAttrs) Transform(doc *ast.Document, _ text.Reader, _ parser.Context) {
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		img, ok := n.(*ast.Image)
		if !ok || !entering {
			return ast.WalkContinue, nil
		}
		img.SetAttributeString("loading", []byte("lazy"))   // screenshots below the fold load on scroll
		img.SetAttributeString("decoding", []byte("async")) // decoding doesn't block the page
		if s := mediapath.Srcset(string(img.Destination)); s != "" {
			img.SetAttributeString("srcset", []byte(s))
			img.SetAttributeString("sizes", []byte(mediapath.Sizes))
		}
		return ast.WalkContinue, nil
	}) // the callback never returns an error
}

// RenderMarkdown converts Markdown to HTML (also used by the admin live preview).
// Raw HTML in the source is dropped (goldmark's safe default).
func RenderMarkdown(src string) (template.HTML, error) {
	var buf bytes.Buffer
	if err := md.Convert([]byte(src), &buf); err != nil {
		return "", err
	}
	return template.HTML(buf.String()), nil
}
