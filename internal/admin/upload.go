package admin

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/RaulC-Pirvan/GameHungry/internal/content"
	"github.com/RaulC-Pirvan/GameHungry/internal/media"
	"github.com/RaulC-Pirvan/GameHungry/internal/mediapath"
)

// maxUploadBody leaves room for the other multipart fields and the boundaries.
const maxUploadBody = media.MaxSize + 1<<20

// mediaItem is one uploaded image as media.js receives it.
type mediaItem struct {
	Path     string `json:"path"`               // the largest variant: what goes into hero or Markdown
	Size     int64  `json:"size"`               // bytes of that variant
	Original int64  `json:"original,omitempty"` // bytes of the upload (only right after uploading)
	Variants []int  `json:"variants,omitempty"` // widths made (only right after uploading)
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

// uploadImage checks one image (type from its bytes, size, dimensions), makes its WebP
// variants and stores the original and the variants in the media bucket under the slug.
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
	if err == nil {
		var files []media.File
		files, err = media.Prepare(slug, header.Filename, img)
		if err == nil {
			a.storeUpload(w, r, img, files)
			return
		}
	}
	if errors.Is(err, media.ErrInvalid) {
		jsonError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	slog.Error("admin: upload", "slug", slug, "err", err)
	jsonError(w, http.StatusBadRequest, "could not process the upload: "+err.Error())
}

// storeUpload puts every file of one upload in the bucket and answers with the largest
// variant. Keys never change for given bytes, so a retry after a failure simply rewrites them.
func (a *Admin) storeUpload(w http.ResponseWriter, r *http.Request, img media.Image, files []media.File) {
	var widths []int
	for _, f := range files {
		if err := a.media.Put(r.Context(), f.Key, f.ContentType, f.Data); err != nil {
			slog.Error("admin: upload", "key", f.Key, "err", err)
			jsonError(w, http.StatusBadGateway, "the media bucket did not accept the file: "+err.Error())
			return
		}
		if f.ContentType == "image/webp" && f.Key != files[0].Key {
			widths = append(widths, f.Width)
		}
	}
	largest := files[len(files)-1]
	slog.Info("admin: image uploaded", "key", largest.Key, "type", img.ContentType,
		"width", img.Width, "height", img.Height, "original_bytes", len(img.Data), "variant_bytes", len(largest.Data))
	writeJSON(w, http.StatusCreated, mediaItem{
		Path:     mediapath.Prefix + largest.Key,
		Size:     int64(len(largest.Data)),
		Original: int64(len(img.Data)),
		Variants: widths,
	})
}

// listImages returns the review's images, one per upload (its largest variant), newest first.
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

	// Keep the widest variant of each stem; originals and smaller variants are not shown.
	best := map[string]media.Object{}
	widest := map[string]int{}
	var order []string // stems in the store's order (newest first)
	for _, o := range objs {
		stem, width, ok := mediapath.ParseVariant(o.Key)
		if !ok {
			continue
		}
		if _, seen := best[stem]; !seen {
			order = append(order, stem)
		}
		if width > widest[stem] {
			widest[stem], best[stem] = width, o
		}
	}
	items := make([]mediaItem, 0, len(order)) // [] rather than null in JSON
	for _, stem := range order {
		items = append(items, mediaItem{Path: mediapath.Prefix + best[stem].Key, Size: best[stem].Size})
	}
	writeJSON(w, http.StatusOK, items)
}
