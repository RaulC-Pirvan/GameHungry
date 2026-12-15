package admin

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/RaulC-Pirvan/GameHungry/internal/content"
	"github.com/RaulC-Pirvan/GameHungry/internal/site"
)

const (
	contentDir = "../../content"
	password   = "correct horse battery"
)

// testSite is the real public site (templates and assets), as "blog serve" passes it.
func testSite(t *testing.T) *site.Site {
	t.Helper()
	s, err := site.New()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// testAdmin is an Admin with a known password and a clock the test moves by hand.
type testAdmin struct {
	*Admin
	clock time.Time
}

// newTestAdmin builds the admin on the real content folder. MinCost keeps the tests fast;
// checking a password uses the cost stored in the hash.
func newTestAdmin(t *testing.T) *testAdmin {
	t.Helper()
	return newTestAdminIn(t, contentDir)
}

// newTestAdminIn is newTestAdmin on another content folder.
func newTestAdminIn(t *testing.T, dir string) *testAdmin {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	a, err := New(Config{ContentDir: dir, PasswordHash: string(hash), Site: testSite(t)})
	if err != nil {
		t.Fatal(err)
	}
	ta := &testAdmin{Admin: a, clock: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	a.now = func() time.Time { return ta.clock }
	return ta
}

// do sends one request; form (if not nil) is sent as a POST body, cookie (if not nil) attached.
func (ta *testAdmin) do(method, target string, form url.Values, cookie *http.Cookie) *httptest.ResponseRecorder {
	var req *http.Request
	if form != nil {
		req = httptest.NewRequest(method, target, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	} else {
		req = httptest.NewRequest(method, target, nil)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	ta.ServeHTTP(rec, req)
	return rec
}

// login posts the password and returns the session cookie it got (nil if none).
func (ta *testAdmin) login(t *testing.T, pw string) (*httptest.ResponseRecorder, *http.Cookie) {
	t.Helper()
	rec := ta.do(http.MethodPost, "/admin/login", url.Values{"password": {pw}}, nil)
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookie && c.Value != "" {
			return rec, c
		}
	}
	return rec, nil
}

// mustLogin logs in with the right password and fails the test if that does not work.
func (ta *testAdmin) mustLogin(t *testing.T) *http.Cookie {
	t.Helper()
	rec, c := ta.login(t, password)
	if rec.Code != http.StatusSeeOther || c == nil {
		t.Fatalf("login: status = %d, cookie = %v", rec.Code, c)
	}
	return c
}

var csrfField = regexp.MustCompile(`name="csrf" value="([^"]+)"`)

// csrfToken reads the CSRF token from the logout form of a logged-in page.
func csrfToken(t *testing.T, body string) string {
	t.Helper()
	m := csrfField.FindStringSubmatch(body)
	if m == nil {
		t.Fatal("no CSRF field in page")
	}
	return m[1]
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

// TestNeedsLogin: without a session, pages redirect to the login form and actions get 401.
func TestNeedsLogin(t *testing.T) {
	ta := newTestAdmin(t)
	for _, target := range []string{"/admin/", "/admin/nope", "/admin/assets/base.html"} {
		rec := ta.do(http.MethodGet, target, nil, nil)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/login" {
			t.Errorf("GET %s: status = %d, Location = %q, want 303 to /admin/login",
				target, rec.Code, rec.Header().Get("Location"))
		}
		checkSecurityHeaders(t, rec)
	}
	if rec := ta.do(http.MethodPost, "/admin/logout", url.Values{}, nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("POST /admin/logout: status = %d, want 401", rec.Code)
	}
}

// TestPublicRoutes: the login form and the stylesheet work without a session.
func TestPublicRoutes(t *testing.T) {
	ta := newTestAdmin(t)

	rec := ta.do(http.MethodGet, "/admin/login", nil, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `name="password"`) {
		t.Errorf("login page: status = %d, password field missing or wrong status", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "log out") {
		t.Error("login page shows the logged-in nav")
	}
	checkSecurityHeaders(t, rec)

	rec = ta.do(http.MethodGet, "/admin/assets/admin.css", nil, nil)
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/css") {
		t.Errorf("admin.css: status = %d, content-type = %q", rec.Code, rec.Header().Get("Content-Type"))
	}
}

// TestLoginAndDashboard: the right password gives a hardened cookie that opens the dashboard.
func TestLoginAndDashboard(t *testing.T) {
	ta := newTestAdmin(t)
	rec, c := ta.login(t, password)

	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/" {
		t.Fatalf("status = %d, Location = %q, want 303 to /admin/", rec.Code, rec.Header().Get("Location"))
	}
	if c == nil {
		t.Fatal("no session cookie")
	}
	if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/admin/" {
		t.Errorf("cookie HttpOnly=%v SameSite=%v Path=%q, want true, Strict, /admin/", c.HttpOnly, c.SameSite, c.Path)
	}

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

	rec = ta.do(http.MethodGet, "/admin/", nil, c)
	if rec.Code != http.StatusOK {
		t.Fatalf("dashboard status = %d, want 200", rec.Code)
	}
	checkSecurityHeaders(t, rec)
	body := rec.Body.String()
	for _, want := range []string{
		fmt.Sprintf("<strong>%d</strong> published", published),
		fmt.Sprintf("<strong>%d</strong> drafts", drafts),
		`action="/admin/logout"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("dashboard does not contain %q", want)
		}
	}

	// Logged in, the login page sends you back to the dashboard.
	if rec := ta.do(http.MethodGet, "/admin/login", nil, c); rec.Code != http.StatusSeeOther {
		t.Errorf("login page while logged in: status = %d, want 303", rec.Code)
	}
}

// TestWrongPassword: 401, the form again with an error, no cookie.
func TestWrongPassword(t *testing.T) {
	ta := newTestAdmin(t)
	rec, c := ta.login(t, "wrong password")

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", rec.Code)
	}
	if c != nil {
		t.Error("wrong password got a session cookie")
	}
	if !strings.Contains(rec.Body.String(), "Wrong password.") {
		t.Error("no error message")
	}
}

// TestNotFoundLoggedIn: unknown paths and the templates next to the CSS give the admin 404.
func TestNotFoundLoggedIn(t *testing.T) {
	ta := newTestAdmin(t)
	c := ta.mustLogin(t)
	for _, target := range []string{"/admin/nope", "/admin/assets/base.html", "/admin/assets/login.html"} {
		rec := ta.do(http.MethodGet, target, nil, c)
		if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "There is no admin page") {
			t.Errorf("GET %s: status = %d, want the admin 404", target, rec.Code)
		}
		checkSecurityHeaders(t, rec)
	}
}

// TestCSRF: logout needs the session's CSRF token; the right one ends the session.
func TestCSRF(t *testing.T) {
	ta := newTestAdmin(t)
	c := ta.mustLogin(t)
	token := csrfToken(t, ta.do(http.MethodGet, "/admin/", nil, c).Body.String())

	for name, form := range map[string]url.Values{
		"missing": {},
		"wrong":   {"csrf": {"not-the-token"}},
	} {
		if rec := ta.do(http.MethodPost, "/admin/logout", form, c); rec.Code != http.StatusForbidden {
			t.Errorf("%s token: status = %d, want 403", name, rec.Code)
		}
	}

	rec := ta.do(http.MethodPost, "/admin/logout", url.Values{"csrf": {token}}, c)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/login" {
		t.Fatalf("logout: status = %d, Location = %q", rec.Code, rec.Header().Get("Location"))
	}
	// The old cookie is now worthless.
	if rec := ta.do(http.MethodGet, "/admin/", nil, c); rec.Code != http.StatusSeeOther {
		t.Errorf("dashboard after logout: status = %d, want 303 to login", rec.Code)
	}
}

// TestCrossOriginRejected: a form posted from another site is refused before the password check.
func TestCrossOriginRejected(t *testing.T) {
	ta := newTestAdmin(t)
	req := httptest.NewRequest(http.MethodPost, "/admin/login",
		strings.NewReader(url.Values{"password": {password}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	rec := httptest.NewRecorder()
	ta.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Errorf("status = %d, want 403", rec.Code)
	}
}

// TestRateLimit: after maxFailures wrong passwords the IP is blocked, even for the right
// password, until the window ends. Other IPs are not affected.
func TestRateLimit(t *testing.T) {
	ta := newTestAdmin(t)
	for i := 0; i < maxFailures; i++ {
		if rec, _ := ta.login(t, "wrong"); rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: status = %d, want 401", i+1, rec.Code)
		}
	}

	rec, c := ta.login(t, password)
	if rec.Code != http.StatusTooManyRequests || c != nil {
		t.Fatalf("blocked IP: status = %d, cookie = %v, want 429 and no cookie", rec.Code, c)
	}
	if got := rec.Header().Get("Retry-After"); got != fmt.Sprint(int(failureWindow.Seconds())) {
		t.Errorf("Retry-After = %q, want %d", got, int(failureWindow.Seconds()))
	}

	// Another IP can still log in.
	req := httptest.NewRequest(http.MethodPost, "/admin/login",
		strings.NewReader(url.Values{"password": {password}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.RemoteAddr = "192.0.2.99:1234"
	other := httptest.NewRecorder()
	ta.ServeHTTP(other, req)
	if other.Code != http.StatusSeeOther {
		t.Errorf("other IP: status = %d, want 303", other.Code)
	}

	// When the window is over, the blocked IP may try again.
	ta.clock = ta.clock.Add(failureWindow)
	ta.mustLogin(t)
}

// TestSessionExpires: a session stops working sessionTTL after login.
func TestSessionExpires(t *testing.T) {
	ta := newTestAdmin(t)
	c := ta.mustLogin(t)

	ta.clock = ta.clock.Add(sessionTTL - time.Second)
	if rec := ta.do(http.MethodGet, "/admin/", nil, c); rec.Code != http.StatusOK {
		t.Errorf("just before expiry: status = %d, want 200", rec.Code)
	}
	ta.clock = ta.clock.Add(2 * time.Second)
	if rec := ta.do(http.MethodGet, "/admin/", nil, c); rec.Code != http.StatusSeeOther {
		t.Errorf("after expiry: status = %d, want 303 to login", rec.Code)
	}
}

// TestDisabled: with no hash configured the admin explains itself and nobody can log in.
func TestDisabled(t *testing.T) {
	a, err := New(Config{ContentDir: contentDir, Site: testSite(t)})
	if err != nil {
		t.Fatal(err)
	}
	ta := &testAdmin{Admin: a}

	rec := ta.do(http.MethodGet, "/admin/login", nil, nil)
	if !strings.Contains(rec.Body.String(), "make admin-password") {
		t.Error("login page does not say how to enable the admin")
	}
	if rec, c := ta.login(t, ""); rec.Code != http.StatusServiceUnavailable || c != nil {
		t.Errorf("login while disabled: status = %d, cookie = %v, want 503 and no cookie", rec.Code, c)
	}
}

// TestBadHashRejected: a mangled hash stops startup instead of failing every login.
func TestBadHashRejected(t *testing.T) {
	if _, err := New(Config{ContentDir: contentDir, PasswordHash: "2a12abc", Site: testSite(t)}); err == nil {
		t.Error("New accepted an invalid hash")
	}
}

// TestHashPassword: too short and too long are refused; a good one verifies.
func TestHashPassword(t *testing.T) {
	if _, err := HashPassword([]byte("short")); err == nil {
		t.Error("accepted a short password")
	}
	if _, err := HashPassword([]byte(strings.Repeat("x", 73))); err == nil {
		t.Error("accepted a password over 72 bytes")
	}
	hash, err := HashPassword([]byte(password))
	if err != nil {
		t.Fatal(err)
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		t.Error("hash does not verify")
	}
	if cost, _ := bcrypt.Cost([]byte(hash)); cost != bcryptCost {
		t.Errorf("cost = %d, want %d", cost, bcryptCost)
	}
}

// writeReview puts one review file into dir/reviews.
func writeReview(t *testing.T, dir, slug, title, status, date string, score float64) {
	t.Helper()
	md := fmt.Sprintf("---\ntitle: %q\ngame: G\nplatforms: [PC]\nscore: %v\nverdict: ok\nstatus: %s\ndate: %s\n---\nbody\n",
		title, score, status, date)
	if err := os.MkdirAll(filepath.Join(dir, "reviews"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "reviews", slug+".md"), []byte(md), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestReviewList: drafts and published reviews both listed, newest first, with status,
// score, date and the edit/delete buttons; titles are HTML-escaped.
func TestReviewList(t *testing.T) {
	dir := t.TempDir()
	writeReview(t, dir, "old-game", "Old Game", "published", "2025-03-01", 7.5)
	writeReview(t, dir, "new-game", "New <b>Game</b>", "draft", "2026-02-01", 9)
	ta := newTestAdminIn(t, dir)
	c := ta.mustLogin(t)

	rec := ta.do(http.MethodGet, "/admin/", nil, c)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"<strong>1</strong> published",
		"<strong>1</strong> drafts",
		`New &lt;b&gt;Game&lt;/b&gt;`,
		`admin-badge-draft">draft<`,
		`admin-badge-published">published<`,
		`title="Amazing">9<`,
		`title="Good">7.5<`,
		`<time datetime="2026-02-01">1 Feb 2026</time>`,
		`href="/reviews/old-game/"`,
		`href="/admin/reviews/new-game/edit"`,
		`href="/admin/reviews/old-game/delete"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("list does not contain %q", want)
		}
	}
	if strings.Contains(body, "<b>Game</b>") {
		t.Error("title is not escaped")
	}
	if strings.Index(body, "new-game/edit") > strings.Index(body, "old-game/edit") {
		t.Error("newest review is not first")
	}
}

// TestReviewListEmpty: no reviews folder content gives a message, not an empty table.
func TestReviewListEmpty(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "reviews"), 0o755); err != nil {
		t.Fatal(err)
	}
	ta := newTestAdminIn(t, dir)
	rec := ta.do(http.MethodGet, "/admin/", nil, ta.mustLogin(t))

	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "No reviews yet") {
		t.Errorf("status = %d, want 200 with the empty message", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "<table") {
		t.Error("empty list renders a table")
	}
}
