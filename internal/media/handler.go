package media

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
)

// keyRe is the only key shape Key produces; anything else is a 404 without asking the store.
var keyRe = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*/[a-z0-9]+(-[a-z0-9]+)*-[0-9a-f]{10}\.(jpg|png|webp)$`)

// Handler serves GET /media/<key> from the store, so the preview shows uploaded images.
// The public site will get them from the CDN instead (later phase).
func Handler(store Store) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.URL.Path, PathPrefix)
		if !keyRe.MatchString(key) {
			http.NotFound(w, r)
			return
		}
		body, contentType, err := store.Get(r.Context(), key)
		if errors.Is(err, ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			slog.Error("media: get", "key", key, "err", err)
			http.Error(w, "media store unavailable", http.StatusBadGateway)
			return
		}
		defer func() { _ = body.Close() }() // read-only stream: nothing to report on close

		if _, ok := Types[contentType]; !ok {
			contentType = "application/octet-stream" // never let a stored object choose to be HTML
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", cacheControl)
		if _, err := io.Copy(w, body); err != nil {
			slog.Debug("media: write response failed", "key", key, "err", err)
		}
	})
}
