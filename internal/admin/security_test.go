package admin

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// postRoute finds every "POST /admin/..." route registered in admin.go, so a new action
// can't be added without TestEveryActionNeedsCSRF knowing about it.
var postRoute = regexp.MustCompile(`mux\.HandleFunc\("POST (/admin/[^"]+)"`)

// TestEveryActionNeedsCSRF: with a valid session, every POST except login is refused (403)
// without the session's CSRF token, and does nothing.
func TestEveryActionNeedsCSRF(t *testing.T) {
	src, err := os.ReadFile("admin.go")
	if err != nil {
		t.Fatal(err)
	}
	// Fields that would make each action succeed if the token check were missing.
	forms := map[string]url.Values{
		"/admin/logout":                {},
		"/admin/reviews/new":           validForm(),
		"/admin/reviews/{slug}/edit":   validForm(),
		"/admin/reviews/preview":       validForm(),
		"/admin/media":                 {"slug": {"full-game"}},
		"/admin/reviews/{slug}/delete": {},
		"/admin/publish":               {},
		"/admin/publish/discard":       {"path": {"content/reviews/full-game.md"}},
	}
	routes := postRoute.FindAllStringSubmatch(string(src), -1)
	if len(routes) < len(forms) {
		t.Fatalf("found %d POST routes in admin.go, want at least %d", len(routes), len(forms))
	}

	ta, c, fp, _ := newPublishAdmin(t)
	store := &memStore{objects: map[string]memObject{}}
	ta.media = store
	dir := filepath.Dir(ta.reviewsDir)
	for _, m := range routes {
		route := m[1]
		if route == "/admin/login" {
			continue // no session yet: covered by cross-origin protection (TestCrossOriginRejected)
		}
		form, ok := forms[route]
		if !ok {
			t.Errorf("POST %s is not in this test: add it with a form that would succeed", route)
			continue
		}
		target := strings.ReplaceAll(route, "{slug}", "full-game")
		for name, token := range map[string][]string{"missing": nil, "wrong": {"not-the-token"}} {
			f := url.Values{}
			for k, v := range form {
				f[k] = v
			}
			if token != nil {
				f["csrf"] = token
			}
			if rec := ta.do(http.MethodPost, target, f, c); rec.Code != http.StatusForbidden {
				t.Errorf("POST %s, %s token: status = %d, want 403", target, name, rec.Code)
			}
		}
	}

	// Nothing happened: same files, no image, no publish or discard, still logged in.
	if _, err := os.Stat(filepath.Join(dir, "reviews", "full-game.md")); err != nil {
		t.Errorf("full-game.md: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "reviews", "new-game.md")); !os.IsNotExist(err) {
		t.Error("a review was created")
	}
	if len(store.objects) != 0 || fp.published != 0 || len(fp.discarded) != 0 {
		t.Errorf("side effects: %d objects, %d publishes, discarded %v", len(store.objects), fp.published, fp.discarded)
	}
	if rec := ta.do(http.MethodGet, "/admin/", nil, c); rec.Code != http.StatusOK {
		t.Errorf("session ended: dashboard status = %d", rec.Code)
	}
}

// TestCSRFTokenIsPerSession: the token of another session (another browser) is refused.
func TestCSRFTokenIsPerSession(t *testing.T) {
	ta := newTestAdmin(t)
	a, b := ta.mustLogin(t), ta.mustLogin(t)
	tokenB := csrfToken(t, ta.do(http.MethodGet, "/admin/", nil, b).Body.String())
	if rec := ta.do(http.MethodPost, "/admin/logout", url.Values{"csrf": {tokenB}}, a); rec.Code != http.StatusForbidden {
		t.Errorf("session A with B's token: status = %d, want 403", rec.Code)
	}
}

// TestMalformedForm: a body that isn't a valid form is a 400, before any token check.
func TestMalformedForm(t *testing.T) {
	ta := newTestAdmin(t)
	c := ta.mustLogin(t)
	r := newRawPost("/admin/logout", "csrf=%zz") // invalid percent-escape
	r.AddCookie(c)
	if rec := ta.serve(r); rec.Code != http.StatusBadRequest {
		t.Errorf("malformed body: status = %d, want 400", rec.Code)
	}
}

// TestSessionFixation: a cookie value chosen before login (e.g. planted by an attacker) is
// never adopted: login issues a new random token, and the planted one opens nothing.
func TestSessionFixation(t *testing.T) {
	ta := newTestAdmin(t)
	planted := &http.Cookie{Name: sessionCookie, Value: "attacker-chosen-value"}
	r := newRawPost("/admin/login", url.Values{"password": {password}}.Encode())
	r.AddCookie(planted)
	rec := ta.serve(r)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("login: status = %d", rec.Code)
	}
	var issued string
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookie {
			issued = c.Value
		}
	}
	if issued == "" || issued == planted.Value {
		t.Errorf("issued cookie = %q, want a new token", issued)
	}
	if rec := ta.do(http.MethodGet, "/admin/", nil, planted); rec.Code != http.StatusSeeOther {
		t.Errorf("planted cookie: status = %d, want 303 to login", rec.Code)
	}
}

// TestExpiredSessionsDropped: expired sessions are removed from memory at the next login,
// so a long-running server doesn't keep every old token.
func TestExpiredSessionsDropped(t *testing.T) {
	ta := newTestAdmin(t)
	ta.mustLogin(t)
	ta.mustLogin(t)
	ta.clock = ta.clock.Add(sessionTTL + 1)
	ta.mustLogin(t)
	ta.sessions.mu.Lock()
	n := len(ta.sessions.m)
	ta.sessions.mu.Unlock()
	if n != 1 {
		t.Errorf("%d sessions in memory, want 1 (the new one)", n)
	}
}

// newRawPost is a form POST with the body exactly as given (ta.do encodes a url.Values).
func newRawPost(target, body string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, target, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return r
}

// serve sends a prepared request through the whole admin, headers and protections included.
func (ta *testAdmin) serve(r *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	ta.ServeHTTP(rec, r)
	return rec
}
