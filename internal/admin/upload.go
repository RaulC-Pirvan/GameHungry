package admin

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/RaulC-Pirvan/GameHungry/internal/content"
	"github.com/RaulC-Pirvan/GameHungry/internal/media"
)

// maxUploadBody leaves room for the other multipart fields and the boundaries.
const maxUploadBody = media.MaxSize + 1<<20

// mediaItem is one image as media.js receives it.
type mediaItem struct {
	Path string `json:"path"` // what goes into hero or Markdown: /media/<key>
	Size int64  `json:"size"`
}

// writeJSON sends v with status; the admin's security headers are already set.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Debug("admin: write json failed", "err", err)
	}
}

// jsonError is how every media endpoint reports a problem.
func jsonError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// mediaSlug reads and checks the review slug the images belong to (their key prefix).
func mediaSlug(w http.ResponseWriter, slug string) (string, bool) {
	if !content.ValidSlug(slug) {
		jsonError(w, http.StatusBadRequest, "fill in a valid slug first: the images are stored under it")
		return "", false
	}
	return slug, true
}

// uploadImage checks one image (type from its bytes, size, dimensions) and stores it in the
// media bucket under the review's slug.
func (a *Admin) uploadImage(w http.ResponseWriter, r *http.Request) {
	if a.media == nil {
		jsonError(w, http.StatusServiceUnavailable, "uploads are disabled: MEDIA_BUCKET is not set")
		return
	}
	slug, ok := mediaSlug(w, r.PostForm.Get("slug"))
	if !ok {
		return
	}
	file, header, err := r.FormFile("image")
	if err != nil {
		jsonError(w, http.StatusBadRequest, "no file in the \"image\" field")
		return
	}
	defer func() { _ = file.Close() }() // in-memory part: closing can't lose data

	img, err := media.Check(file)
	if errors.Is(err, media.ErrInvalid) {
		jsonError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if err != nil {
		jsonError(w, http.StatusBadRequest, "could not read the upload")
		return
	}

	key := media.Key(slug, header.Filename, img)
	if err := a.media.Put(r.Context(), key, img); err != nil {
		slog.Error("admin: upload", "key", key, "err", err)
		jsonError(w, http.StatusBadGateway, "the media bucket did not accept the file: "+err.Error())
		return
	}
	slog.Info("admin: image uploaded", "key", key, "type", img.ContentType, "bytes", len(img.Data),
		"width", img.Width, "height", img.Height)
	writeJSON(w, http.StatusCreated, mediaItem{Path: media.PathPrefix + key, Size: int64(len(img.Data))})
}

// listImages returns the images already uploaded for a slug, newest first.
func (a *Admin) listImages(w http.ResponseWriter, r *http.Request) {
	if a.media == nil {
		jsonError(w, http.StatusServiceUnavailable, "uploads are disabled: MEDIA_BUCKET is not set")
		return
	}
	slug, ok := mediaSlug(w, r.URL.Query().Get("slug"))
	if !ok {
		return
	}
	objs, err := a.media.List(r.Context(), slug+"/")
	if err != nil {
		slog.Error("admin: list media", "slug", slug, "err", err)
		jsonError(w, http.StatusBadGateway, "could not list the media bucket: "+err.Error())
		return
	}
	items := make([]mediaItem, 0, len(objs)) // [] rather than null in JSON
	for _, o := range objs {
		items = append(items, mediaItem{Path: o.Path, Size: o.Size})
	}
	writeJSON(w, http.StatusOK, items)
}
