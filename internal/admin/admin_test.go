package admin

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/RaulC-Pirvan/GameHungry/internal/content"
)

const contentDir = "../../content"

// serve sends one request through a fresh Admin built on the real content folder.
func serve(t *testing.T, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	a, err := New(contentDir)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec
}

// checkSecurityHeaders asserts the headers every admin response must carry.
func checkSecurityHeaders(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	want := map[string]string{
		"Cache-Control":          "no-store",
		"X-Robots-Tag":           "noindex, nofollow",
		"X-Content-Type-Options": "nosniff",
		"Referrer-Policy":        "same-origin",
	}
	for k, v := range want {
		if got := rec.Header().Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Errorf("Content-Security-Policy = %q, want frame-ancestors 'none'", csp)
	}
}

// TestDashboard checks the counts match what the content folder really holds.
func TestDashboard(t *testing.T) {
	reviews, err := content.LoadReviews(contentDir + "/reviews")
	if err != nil {
		t.Fatal(err)
	}
	var published, drafts int
	for _, r := range reviews {
		if r.Status == "draft" {
			drafts++
		} else {
			published++
		}
	}

	rec := serve(t, http.MethodGet, "/admin/")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	checkSecurityHeaders(t, rec)
	body := rec.Body.String()
	for _, want := range []string{
		fmt.Sprintf("<strong>%d</strong> published", published),
		fmt.Sprintf("<strong>%d</strong> drafts", drafts),
		`href="/admin/assets/admin.css"`,
		`<meta name="robots" content="noindex, nofollow">`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("dashboard does not contain %q", want)
		}
	}
}

// TestStylesheet checks the admin CSS is served with the right type.
func TestStylesheet(t *testing.T) {
	rec := serve(t, http.MethodGet, "/admin/assets/admin.css")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/css") {
		t.Errorf("content-type = %q, want text/css", ct)
	}
	checkSecurityHeaders(t, rec)
}

// TestNotFound covers unknown paths, the templates next to the CSS and wrong methods:
// all get the admin's own 404, with the security headers.
func TestNotFound(t *testing.T) {
	cases := []struct{ method, target string }{
		{http.MethodGet, "/admin/nope"},
		{http.MethodGet, "/admin/assets/base.html"},
		{http.MethodGet, "/admin/assets/index.html"},
		{http.MethodPost, "/admin/"},
	}
	for _, c := range cases {
		t.Run(c.method+" "+c.target, func(t *testing.T) {
			rec := serve(t, c.method, c.target)

			if rec.Code != http.StatusNotFound {
				t.Fatalf("status = %d, want 404", rec.Code)
			}
			checkSecurityHeaders(t, rec)
			if !strings.Contains(rec.Body.String(), "GameHungry admin") {
				t.Errorf("not the admin 404 page")
			}
		})
	}
}
