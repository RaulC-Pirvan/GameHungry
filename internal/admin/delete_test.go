package admin

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestDeleteConfirmation: GET shows what will be deleted and deletes nothing.
func TestDeleteConfirmation(t *testing.T) {
	ta, c, dir := newFormAdmin(t)
	rec := ta.do(http.MethodGet, "/admin/reviews/full-game/delete", nil, c)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"Full Game Review",
		"content/reviews/full-game.md",
		`method="post" action="/admin/reviews/full-game/delete"`,
		`name="csrf"`,
		"takes the review off the public site", // it is published
	} {
		if !strings.Contains(body, want) {
			t.Errorf("confirmation page does not contain %q", want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "reviews", "full-game.md")); err != nil {
		t.Errorf("GET deleted the file: %v", err)
	}
}

// TestDeleteReview: the confirmed POST removes the file and redirects to the list with a notice.
func TestDeleteReview(t *testing.T) {
	ta, c, dir := newFormAdmin(t)
	path := filepath.Join(dir, "reviews", "full-game.md")
	form := url.Values{"csrf": {csrfToken(t, ta.do(http.MethodGet, "/admin/", nil, c).Body.String())}}

	rec := ta.do(http.MethodPost, "/admin/reviews/full-game/delete", form, c)

	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/?deleted=full-game" {
		t.Fatalf("status = %d, Location = %q, want 303 to /admin/?deleted=full-game",
			rec.Code, rec.Header().Get("Location"))
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("file still there: %v", err)
	}

	list := ta.do(http.MethodGet, "/admin/?deleted=full-game", nil, c).Body.String()
	if !strings.Contains(list, "Deleted <code>full-game</code>") {
		t.Error("list does not show the deleted notice")
	}
	if strings.Contains(list, "/admin/reviews/full-game/edit") {
		t.Error("deleted review still listed")
	}

	// Deleting it again: there is nothing left to delete.
	if rec := ta.do(http.MethodPost, "/admin/reviews/full-game/delete", form, c); rec.Code != http.StatusNotFound {
		t.Errorf("second delete: status = %d, want 404", rec.Code)
	}
}

// TestDeleteProtected: no session, no CSRF token or a bad slug never delete anything.
func TestDeleteProtected(t *testing.T) {
	ta, c, dir := newFormAdmin(t)
	path := filepath.Join(dir, "reviews", "full-game.md")

	if rec := ta.do(http.MethodPost, "/admin/reviews/full-game/delete", url.Values{}, nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("no session: status = %d, want 401", rec.Code)
	}
	if rec := ta.do(http.MethodPost, "/admin/reviews/full-game/delete", url.Values{}, c); rec.Code != http.StatusForbidden {
		t.Errorf("no CSRF token: status = %d, want 403", rec.Code)
	}
	form := url.Values{"csrf": {csrfToken(t, ta.do(http.MethodGet, "/admin/", nil, c).Body.String())}}
	for _, target := range []string{"/admin/reviews/..%2Fabout/delete", "/admin/reviews/Full-Game/delete"} {
		if rec := ta.do(http.MethodPost, target, form, c); rec.Code != http.StatusNotFound {
			t.Errorf("POST %s: status = %d, want 404", target, rec.Code)
		}
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("file was deleted: %v", err)
	}
}

// TestDeleteRefusesSymlink: a link in content/reviews is not followed or removed.
func TestDeleteRefusesSymlink(t *testing.T) {
	ta, c, dir := newFormAdmin(t)
	outside := filepath.Join(t.TempDir(), "outside.md")
	if err := os.WriteFile(outside, []byte(fullReview), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "reviews", "linked.md")
	if err := os.Symlink(outside, link); err != nil {
		t.Skip("symlinks not supported:", err)
	}
	form := url.Values{"csrf": {csrfToken(t, ta.do(http.MethodGet, "/admin/", nil, c).Body.String())}}

	if rec := ta.do(http.MethodPost, "/admin/reviews/linked/delete", form, c); rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", rec.Code)
	}
	if _, err := os.Lstat(link); err != nil {
		t.Errorf("symlink removed: %v", err)
	}
}

// TestDeletedNoticeIgnoresJunk: the notice only shows valid slugs from the query string.
func TestDeletedNoticeIgnoresJunk(t *testing.T) {
	ta, c, _ := newFormAdmin(t)
	body := ta.do(http.MethodGet, "/admin/?deleted=%3Cb%3Ehi", nil, c).Body.String()
	if strings.Contains(body, "git restore") {
		t.Error("notice shown for an invalid slug")
	}
}

// TestDeleteConfirmationUnknown: the confirmation page of a missing review or a malformed
// slug is the admin's 404, not an empty form.
func TestDeleteConfirmationUnknown(t *testing.T) {
	ta, c, _ := newFormAdmin(t)
	for _, target := range []string{"/admin/reviews/gone/delete", "/admin/reviews/Bad_Slug/delete", "/admin/reviews/..%2Fabout/delete"} {
		if rec := ta.do(http.MethodGet, target, nil, c); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s: status = %d, want 404", target, rec.Code)
		}
	}
}
