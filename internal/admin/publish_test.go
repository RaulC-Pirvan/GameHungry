package admin

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/RaulC-Pirvan/GameHungry/internal/publish"
)

// fakePublisher stands in for the Git clone: fixed changes, a scripted Publish result.
type fakePublisher struct {
	canPublish bool
	changes    []publish.Change
	err        error // returned by Publish
	last       *publish.Result
	published  int
	discarded  []string
}

func (f *fakePublisher) CanPublish() bool                   { return f.canPublish }
func (f *fakePublisher) Changes() ([]publish.Change, error) { return f.changes, nil }
func (f *fakePublisher) Last() *publish.Result              { return f.last }

func (f *fakePublisher) Publish(context.Context) (*publish.Result, error) {
	f.published++
	if f.err != nil {
		return nil, f.err
	}
	f.last = &publish.Result{Changes: f.changes, Pushed: true, AutoMerge: true, At: time.Now(),
		PR: publish.PullRequest{Number: 42, URL: "https://github.com/o/r/pull/42"}}
	return f.last, nil
}

func (f *fakePublisher) Discard(_ context.Context, paths []string) error {
	f.discarded = append(f.discarded, paths...)
	return nil
}

// newPublishAdmin is a logged-in admin with a fake publisher holding two changes.
func newPublishAdmin(t *testing.T) (*testAdmin, *http.Cookie, *fakePublisher, string) {
	t.Helper()
	ta, c, _ := newFormAdmin(t)
	fp := &fakePublisher{canPublish: true, changes: []publish.Change{
		{Path: "content/reviews/full-game.md", Kind: publish.Modified},
		{Path: "content/reviews/old.md", Kind: publish.Deleted, Sent: true},
	}}
	ta.publisher = fp
	csrf := csrfToken(t, ta.do(http.MethodGet, "/admin/", nil, c).Body.String())
	return ta, c, fp, csrf
}

func TestDashboardListsChanges(t *testing.T) {
	ta, c, _, _ := newPublishAdmin(t)
	body := ta.do(http.MethodGet, "/admin/", nil, c).Body.String()
	for _, want := range []string{
		"Unpublished changes",
		`action="/admin/publish"`,
		"content/reviews/full-game.md",
		`href="/admin/reviews/full-game/edit"`,
		`href="/admin/publish/discard?path=content%2freviews%2fold.md"`,
		">sent<",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("dashboard does not contain %q", want)
		}
	}
	// A deleted review has no Edit link.
	if strings.Contains(body, `/admin/reviews/old/edit`) {
		t.Error("Edit link for a deleted file")
	}
}

func TestDashboardWithoutPublisherOrToken(t *testing.T) {
	ta, c, _ := newFormAdmin(t)
	if strings.Contains(ta.do(http.MethodGet, "/admin/", nil, c).Body.String(), "Unpublished changes") {
		t.Error("publish box shown without a publisher")
	}
	ta.publisher = &fakePublisher{}
	body := ta.do(http.MethodGet, "/admin/", nil, c).Body.String()
	if !strings.Contains(body, "make publish-token") || strings.Contains(body, `action="/admin/publish"`) {
		t.Error("without a token: want the hint and no Publish button")
	}
}

func TestPublishRedirectsWithResult(t *testing.T) {
	ta, c, fp, csrf := newPublishAdmin(t)
	rec := ta.do(http.MethodPost, "/admin/publish", url.Values{"csrf": {csrf}}, c)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/?published=1" {
		t.Fatalf("status = %d, Location = %q", rec.Code, rec.Header().Get("Location"))
	}
	if fp.published != 1 {
		t.Errorf("Publish called %d times", fp.published)
	}
	body := ta.do(http.MethodGet, "/admin/?published=1", nil, c).Body.String()
	if !strings.Contains(body, `href="https://github.com/o/r/pull/42"`) || !strings.Contains(body, "GitHub merges it when the checks pass") {
		t.Error("no result notice after publishing")
	}
}

func TestPublishNeedsCSRF(t *testing.T) {
	ta, c, fp, _ := newPublishAdmin(t)
	if rec := ta.do(http.MethodPost, "/admin/publish", url.Values{"csrf": {"wrong"}}, c); rec.Code != http.StatusForbidden {
		t.Errorf("status = %d, want 403", rec.Code)
	}
	if fp.published != 0 {
		t.Error("published without a valid CSRF token")
	}
}

func TestPublishConflictPage(t *testing.T) {
	ta, c, fp, csrf := newPublishAdmin(t)
	fp.err = &publish.ConflictError{Files: []string{"content/reviews/full-game.md"}}
	rec := ta.do(http.MethodPost, "/admin/publish", url.Values{"csrf": {csrf}}, c)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"changed on GitHub too",
		`href="/admin/reviews/full-game/edit"`,
		`name="path" value="content/reviews/full-game.md"`,
		`action="/admin/publish/discard"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("conflict page does not contain %q", want)
		}
	}
}

func TestPublishErrors(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		want   string
	}{
		{publish.ErrNoChange, http.StatusSeeOther, ""},
		{publish.ErrDisabled, http.StatusServiceUnavailable, "no GitHub token"},
		{errors.New("git push: authentication required"), http.StatusBadGateway, "authentication required"},
	} {
		ta, c, fp, csrf := newPublishAdmin(t)
		fp.err = tc.err
		rec := ta.do(http.MethodPost, "/admin/publish", url.Values{"csrf": {csrf}}, c)
		if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.want) {
			t.Errorf("%v: status = %d, want %d with %q", tc.err, rec.Code, tc.status, tc.want)
		}
	}
}

func TestDiscardConfirmThenPost(t *testing.T) {
	ta, c, fp, csrf := newPublishAdmin(t)
	rec := ta.do(http.MethodGet, "/admin/publish/discard?path=content/reviews/full-game.md", nil, c)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Discard this change?") {
		t.Fatalf("confirm: status = %d", rec.Code)
	}
	if len(fp.discarded) != 0 {
		t.Fatal("GET discarded")
	}
	// Only listed changes can be confirmed.
	if rec := ta.do(http.MethodGet, "/admin/publish/discard?path=go.mod", nil, c); rec.Code != http.StatusNotFound {
		t.Errorf("unlisted path: status = %d, want 404", rec.Code)
	}

	rec = ta.do(http.MethodPost, "/admin/publish/discard",
		url.Values{"csrf": {csrf}, "path": {"content/reviews/full-game.md"}}, c)
	if rec.Code != http.StatusSeeOther || !slices.Equal(fp.discarded, []string{"content/reviews/full-game.md"}) {
		t.Errorf("status = %d, discarded = %v", rec.Code, fp.discarded)
	}
}
