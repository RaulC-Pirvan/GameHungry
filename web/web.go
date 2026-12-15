// Package web embeds the HTML templates and static assets into the binary.
package web

import "embed"

// FS holds templates/ and static/ (public site) and admin/ (admin UI, task 11.1), compiled into the binary.
// Only static/ is copied into the generated site: admin/ is never published.
//
//go:embed templates static admin
var FS embed.FS
