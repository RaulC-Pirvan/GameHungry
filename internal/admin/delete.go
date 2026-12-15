package admin

import (
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"

	"github.com/RaulC-Pirvan/GameHungry/internal/content"
)

// deleteData is what delete.html receives.
type deleteData struct {
	Slug   string
	Title  string
	Status string
	Date   string
}

// confirmDelete shows what is about to be deleted and asks once more. GET never deletes.
func (a *Admin) confirmDelete(w http.ResponseWriter, r *http.Request) {
	rv, _, ok := a.loadForEdit(w, r)
	if !ok {
		return
	}
	a.render(w, http.StatusOK, "delete", Page{
		Title: "Delete " + rv.Slug,
		CSRF:  currentSession(r).csrf,
		Data:  deleteData{Slug: rv.Slug, Title: rv.Title, Status: rv.Status, Date: rv.Date.Format(dateLayout)},
	})
}

// deleteReview removes the review's file, then goes back to the list with a notice.
// The deletion is committed by Publish (11.10); until then "git restore" brings the file back.
func (a *Admin) deleteReview(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if !content.ValidSlug(slug) {
		a.notFound(w, r)
		return
	}
	path := a.reviewPath(slug)

	// Only a regular file: never follow a symlink out of content/reviews.
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		a.notFound(w, r)
		return
	}
	if err == nil && !info.Mode().IsRegular() {
		err = errors.New("not a regular file")
	}
	if err == nil {
		err = os.Remove(path)
	}
	if err != nil {
		slog.Error("admin: delete review", "slug", slug, "err", err)
		http.Error(w, "delete failed: "+err.Error(), http.StatusInternalServerError) // local tool: show the reason
		return
	}

	slog.Info("admin: review deleted", "slug", slug)
	// Post/Redirect/Get: a browser refresh reloads the list instead of re-posting the delete.
	http.Redirect(w, r, "/admin/?deleted="+url.QueryEscape(slug), http.StatusSeeOther)
}
