package admin

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/RaulC-Pirvan/GameHungry/internal/content"
	"github.com/RaulC-Pirvan/GameHungry/internal/publish"
)

// publishTimeout bounds one Publish: fetch, push and three API calls.
const publishTimeout = 2 * time.Minute

// Publisher is the Git side of the admin (internal/publish.Repo); nil disables publishing.
type Publisher interface {
	CanPublish() bool
	Changes() ([]publish.Change, error)
	Publish(ctx context.Context) (*publish.Result, error)
	Discard(ctx context.Context, paths []string) error
	Last() *publish.Result
}

// changeRow is one unpublished change as the templates show it.
type changeRow struct {
	publish.Change
	Slug string // review slug when the file is a review that still exists (for the Edit link)
}

// publishPanel is the "Unpublished changes" box of the dashboard.
type publishPanel struct {
	CanPublish bool
	Changes    []changeRow
	Last       *publish.Result
	Published  bool   // just published: show the result as a notice
	Discarded  string // path just discarded, for the notice
	NoChange   bool   // Publish was clicked with nothing to publish
}

// publishError is what publish.html receives when Publish stopped.
type publishError struct {
	Conflict []changeRow // files changed here and on GitHub; empty for other errors
	Message  string      // any other error
}

// panel builds the dashboard's publish box. No network: only the clone's state.
func (a *Admin) panel(q url.Values) (*publishPanel, error) {
	if a.publisher == nil {
		return nil, nil
	}
	changes, err := a.publisher.Changes()
	if err != nil {
		return nil, err
	}
	p := &publishPanel{
		CanPublish: a.publisher.CanPublish(),
		Changes:    rows(changes),
		Last:       a.publisher.Last(),
		Published:  q.Get("published") == "1",
		NoChange:   q.Get("published") == "none",
	}
	// Only a path that is still a change is echoed: the URL can't inject text.
	if d := q.Get("discarded"); d != "" && strings.HasPrefix(d, publish.ContentPrefix) && !strings.Contains(d, "..") {
		p.Discarded = d
	}
	return p, nil
}

// rows adds the review slug to changes that are existing reviews.
func rows(changes []publish.Change) []changeRow {
	out := make([]changeRow, 0, len(changes))
	for _, c := range changes {
		row := changeRow{Change: c}
		if dir, file := path.Split(c.Path); dir == publish.ContentPrefix+"reviews/" && c.Kind != publish.Deleted {
			if slug := strings.TrimSuffix(file, ".md"); content.ValidSlug(slug) && strings.HasSuffix(file, ".md") {
				row.Slug = slug
			}
		}
		out = append(out, row)
	}
	return out
}

// publishContent runs Publish: pull, commit, push, pull request. Success goes back to the list
// (Post/Redirect/Get); a conflict or any other failure gets its own page with what to do.
func (a *Admin) publishContent(w http.ResponseWriter, r *http.Request) {
	if a.publisher == nil {
		a.notFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), publishTimeout)
	defer cancel()
	res, err := a.publisher.Publish(ctx)
	var conflict *publish.ConflictError
	switch {
	case err == nil:
		slog.Info("admin: published", "pr", res.PR.Number, "changes", len(res.Changes))
		http.Redirect(w, r, "/admin/?published=1", http.StatusSeeOther)
	case errors.Is(err, publish.ErrNoChange):
		http.Redirect(w, r, "/admin/?published=none", http.StatusSeeOther)
	case errors.As(err, &conflict):
		slog.Warn("admin: publish conflict", "files", conflict.Files)
		var cs []publish.Change
		for _, f := range conflict.Files {
			cs = append(cs, publish.Change{Path: f, Kind: publish.Modified})
		}
		a.render(w, http.StatusConflict, "publish", Page{Title: "Publish: conflict", CSRF: currentSession(r).csrf,
			Data: publishError{Conflict: rows(cs)}})
	default:
		slog.Error("admin: publish failed", "err", err)
		status := http.StatusBadGateway // GitHub or the network failed
		if errors.Is(err, publish.ErrDisabled) {
			status = http.StatusServiceUnavailable
		}
		a.render(w, status, "publish", Page{Title: "Publish failed", CSRF: currentSession(r).csrf,
			Data: publishError{Message: err.Error()}})
	}
}

// confirmDiscard asks before throwing away the local change of one file. GET never discards.
func (a *Admin) confirmDiscard(w http.ResponseWriter, r *http.Request) {
	row, ok := a.findChange(w, r, r.URL.Query().Get("path"))
	if !ok {
		return
	}
	a.render(w, http.StatusOK, "discard", Page{Title: "Discard change", CSRF: currentSession(r).csrf, Data: row})
}

// discardChanges throws away the local changes of the posted paths (one from the confirmation
// page, or every conflicting file from the conflict page), then pulls.
func (a *Admin) discardChanges(w http.ResponseWriter, r *http.Request) {
	paths := r.PostForm["path"]
	if a.publisher == nil || len(paths) == 0 {
		a.notFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), publishTimeout)
	defer cancel()
	if err := a.publisher.Discard(ctx, paths); err != nil {
		slog.Error("admin: discard failed", "paths", paths, "err", err)
		a.render(w, http.StatusBadGateway, "publish", Page{Title: "Discard failed", CSRF: currentSession(r).csrf,
			Data: publishError{Message: err.Error()}})
		return
	}
	http.Redirect(w, r, "/admin/?discarded="+url.QueryEscape(paths[0]), http.StatusSeeOther)
}

// findChange returns the unpublished change with this path, or answers 404.
func (a *Admin) findChange(w http.ResponseWriter, r *http.Request, p string) (changeRow, bool) {
	if a.publisher == nil {
		a.notFound(w, r)
		return changeRow{}, false
	}
	changes, err := a.publisher.Changes()
	if err != nil {
		slog.Error("admin: git status", "err", err)
		http.Error(w, err.Error(), http.StatusInternalServerError) // local tool: show the reason
		return changeRow{}, false
	}
	i := slices.IndexFunc(changes, func(c publish.Change) bool { return c.Path == p })
	if i < 0 {
		a.notFound(w, r)
		return changeRow{}, false
	}
	return rows(changes[i : i+1])[0], true
}
