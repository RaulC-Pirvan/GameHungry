package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/RaulC-Pirvan/GameHungry/internal/generator"
	"github.com/RaulC-Pirvan/GameHungry/internal/metrics"
	"github.com/RaulC-Pirvan/GameHungry/internal/site"
)

// testMux builds the real router with the real templates and the real content folder.
func testMux(t *testing.T) *http.ServeMux {
	t.Helper()
	s, err := site.New()
	if err != nil {
		t.Fatal(err)
	}
	return newMux(s, "../../content")
}

// TestHealthz checks /healthz returns 200 and "ok".
func TestHealthz(t *testing.T) {
	// Fake request + recorder: no real server or network needed.
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()

	testMux(t).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got, want := rec.Body.String(), "ok\n"; got != want {
		t.Errorf("body = %q, want %q", got, want)
	}
}

// TestHomePage checks the layout renders with the logo and the review list.
func TestHomePage(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	testMux(t).ServeHTTP(rec, req)

	body := rec.Body.String()
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Errorf("content-type = %q, want text/html", ct)
	}
	if !strings.Contains(body, `class="logo-hungry">Hungry`) {
		t.Errorf("home page does not contain the logo")
	}
	if !strings.Contains(body, `href="/reviews/battlefield-3-campaign/"`) {
		t.Errorf("home page does not link to the placeholder review")
	}
}

// TestRoutes is table-driven: one case per row, same check for all.
func TestRoutes(t *testing.T) {
	cases := []struct {
		name       string
		method     string
		path       string
		wantStatus int
	}{
		{"home", http.MethodGet, "/", http.StatusOK},
		{"healthz", http.MethodGet, "/healthz", http.StatusOK},
		{"stylesheet", http.MethodGet, "/static/style.css", http.StatusOK},
		{"font", http.MethodGet, "/static/fonts/JetBrainsMono-Regular.woff2", http.StatusOK},
		{"review page", http.MethodGet, "/reviews/battlefield-3-campaign/", http.StatusOK},
		{"unknown review", http.MethodGet, "/reviews/nu-exista/", http.StatusNotFound},
		{"unknown path", http.MethodGet, "/nu-exista", http.StatusNotFound},
		{"wrong method", http.MethodPost, "/healthz", http.StatusMethodNotAllowed},
	}

	mux := testMux(t)
	for _, tc := range cases {
		// Each case runs as a named subtest.
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, nil)
			rec := httptest.NewRecorder()

			mux.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Errorf("%s %s: status = %d, want %d", tc.method, tc.path, rec.Code, tc.wantStatus)
			}
		})
	}
}

// TestReviewPage checks the placeholder renders with its verdict box and the about box.
func TestReviewPage(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/reviews/battlefield-3-campaign/", nil)
	rec := httptest.NewRecorder()

	testMux(t).ServeHTTP(rec, req)

	body := rec.Body.String()
	for _, want := range []string{
		`class="verdict"`,
		`<span class="verdict-number">6.5</span>`,
		`<span class="verdict-label">Okay</span>`,
		`<ul class="pros">`,
		`class="about-box"`,
		`rel="me noopener">GitHub</a>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("review page does not contain %q", want)
		}
	}
}

// TestNotFoundPage checks unknown URLs get the styled page and a real 404 status.
func TestNotFoundPage(t *testing.T) {
	for _, path := range []string{"/nu-exista", "/reviews/nu-exista/"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()

		testMux(t).ServeHTTP(rec, req)

		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: status = %d, want 404", path, rec.Code)
		}
		body := rec.Body.String()
		if !strings.Contains(body, "Level not found") || !strings.Contains(body, `href="/"`) {
			t.Errorf("%s: not the styled 404 page", path)
		}
	}
}

// TestPreviewMatchesGenerated: the preview and the generated site must produce identical HTML.
func TestPreviewMatchesGenerated(t *testing.T) {
	// A content folder with one published review (no drafts, so both sides see the same list).
	contentDir := t.TempDir()
	review := "---\ntitle: Same Game\ngame: G\nplatforms: [PC]\nscore: 8\nverdict: ok\nstatus: published\ndate: 2026-01-01\n---\nbody\n"
	if err := os.MkdirAll(filepath.Join(contentDir, "reviews"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(contentDir, "reviews", "same-game.md"), []byte(review), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(contentDir, "about.md"), []byte("---\nlinks: []\n---\nHi.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	s, err := site.New()
	if err != nil {
		t.Fatal(err)
	}

	// Generated side.
	outDir := filepath.Join(t.TempDir(), "dist")
	if _, err := generator.Generate(s, contentDir, outDir); err != nil {
		t.Fatal(err)
	}

	// Preview side, compared page by page: URL -> generated file.
	mux := newMux(s, contentDir)
	pages := map[string]string{
		"/":                   "index.html",
		"/reviews/same-game/": "reviews/same-game/index.html",
	}
	for url, file := range pages {
		req := httptest.NewRequest(http.MethodGet, url, nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		generated, err := os.ReadFile(filepath.Join(outDir, file))
		if err != nil {
			t.Fatal(err)
		}
		if rec.Body.String() != string(generated) {
			t.Errorf("%s: preview HTML differs from %s", url, file)
		}
	}
}

// TestHealthcheckCommand runs the subcommand against a real (test) server, then a dead one.
func TestHealthcheckCommand(t *testing.T) {
	srv := httptest.NewServer(testMux(t)) // real HTTP server on a random port
	if err := healthcheck([]string{"--url", srv.URL + "/healthz"}); err != nil {
		t.Errorf("healthy server reported as unhealthy: %v", err)
	}

	srv.Close() // now nothing is listening on that port
	if err := healthcheck([]string{"--url", srv.URL + "/healthz"}); err == nil {
		t.Error("dead server reported as healthy")
	}
}

// TestRootRouting checks "blog serve" splits /admin/ from the preview, and the preview
// gets none of the admin's headers.
func TestRootRouting(t *testing.T) {
	s, err := site.New()
	if err != nil {
		t.Fatal(err)
	}
	h, err := newHandler(s, "../../content", "", nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		target   string
		status   int
		admin    bool   // response must carry the admin headers
		location string // expected redirect target, if any
	}{
		{"/admin/", http.StatusSeeOther, true, "/admin/login"}, // admin, but not logged in
		{"/admin/login", http.StatusOK, true, ""},
		{"/admin", http.StatusTemporaryRedirect, false, "/admin/"},
		{"/", http.StatusOK, false, ""},
		{"/healthz", http.StatusOK, false, ""},
		{"/administrator", http.StatusNotFound, false, ""}, // only the /admin/ subtree is admin
	}
	for _, c := range cases {
		t.Run(c.target, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, c.target, nil))

			if rec.Code != c.status {
				t.Fatalf("status = %d, want %d", rec.Code, c.status)
			}
			if got := rec.Header().Get("X-Robots-Tag") != ""; got != c.admin {
				t.Errorf("admin headers present = %v, want %v", got, c.admin)
			}
			if c.location != "" && rec.Header().Get("Location") != c.location {
				t.Errorf("Location = %q, want %q", rec.Header().Get("Location"), c.location)
			}
		})
	}
}

// TestGeneratedSiteHasNoAdmin: the admin lives only in "blog serve", never in dist/.
func TestGeneratedSiteHasNoAdmin(t *testing.T) {
	s, err := site.New()
	if err != nil {
		t.Fatal(err)
	}
	outDir := filepath.Join(t.TempDir(), "dist")
	if _, err := generator.Generate(s, "../../content", outDir); err != nil {
		t.Fatal(err)
	}
	err = filepath.WalkDir(outDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(outDir, path)
		if strings.Contains(rel, "admin") {
			t.Errorf("generated site contains %s", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestHashPasswordCommand: the subcommand prints a bcrypt hash of stdin, without the newline.
func TestHashPasswordCommand(t *testing.T) {
	var out strings.Builder
	if err := hashPassword(strings.NewReader("correct horse battery\n"), &out); err != nil {
		t.Fatal(err)
	}
	hash := strings.TrimSpace(out.String())
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte("correct horse battery")) != nil {
		t.Errorf("hash %q does not match the password without its newline", hash)
	}
	if err := hashPassword(strings.NewReader("short\n"), &out); err == nil {
		t.Error("short password accepted")
	}
}

// TestMetricsRouteLabels: through the real router, admin included, every request is labelled
// with the pattern that matched, so /metrics has one series per route, not per URL.
func TestMetricsRouteLabels(t *testing.T) {
	s, err := site.New()
	if err != nil {
		t.Fatal(err)
	}
	h, err := newHandler(s, "../../content", "", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	reg := metrics.NewRegistry()
	served := metrics.NewHTTP(reg).Middleware(h)
	for _, path := range []string{
		"/reviews/battlefield-3-campaign/", "/admin/login", "/admin/reviews/any-slug/edit", "/no/such/page", "/healthz",
	} {
		served.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
	}

	rec := httptest.NewRecorder()
	metrics.Handler(reg).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	body := rec.Body.String()
	for _, want := range []string{
		`gamehungry_http_requests_total{code="200",method="GET",route="/reviews/{slug}/{$}"} 1`,
		`gamehungry_http_requests_total{code="200",method="GET",route="/admin/login"} 1`,
		// not logged in: redirected by requireAuth, still labelled with the admin route
		`gamehungry_http_requests_total{code="303",method="GET",route="/admin/reviews/{slug}/edit"} 1`,
		`gamehungry_http_requests_total{code="404",method="GET",route="/"} 1`, // the preview's catch-all
		`gamehungry_http_requests_total{code="200",method="GET",route="/healthz"} 1`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("/metrics has no %s", want)
		}
	}
	if strings.Contains(body, "battlefield-3-campaign") || strings.Contains(body, "any-slug") {
		t.Error("a raw path leaked into a label")
	}
}

// TestGeneratePushesMetrics: with -pushgateway the run's gauges are pushed; a dead Pushgateway
// only logs a warning, the site is still generated.
func TestGeneratePushesMetrics(t *testing.T) {
	var paths []string
	pg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.Path)
	}))
	out := t.TempDir()
	if err := generate([]string{"-content", "../../content", "-out", out, "-pushgateway", pg.URL}); err != nil {
		t.Fatal(err)
	}
	if len(paths) != 1 || paths[0] != "POST /metrics/job/gamehungry_generate" {
		t.Errorf("pushes = %v", paths)
	}

	pg.Close()
	if err := generate([]string{"-content", "../../content", "-out", out, "-pushgateway", pg.URL}); err != nil {
		t.Errorf("generate failed because the Pushgateway is down: %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, "index.html")); err != nil {
		t.Errorf("no site: %v", err)
	}
}
