package admin

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	sessionCookie = "gamehungry_admin" // name of the session cookie
	sessionTTL    = 8 * time.Hour      // a session ends this long after login
	maxFailures   = 5                  // failed logins allowed per IP...
	failureWindow = 15 * time.Minute   // ...within this window, then 429 until it ends
	bcryptCost    = 12                 // ~250 ms per hash: slow for brute force, fine for one user
	minPassword   = 12                 // shortest password HashPassword accepts
	maxLoginBody  = 4 << 10            // the login form is tiny; refuse bigger bodies
	maxFormBody   = 1 << 20            // logged-in forms: a long review is ~50 KB, 1 MiB is plenty
)

// HashPassword returns the bcrypt hash to put in ADMIN_PASSWORD_HASH.
func HashPassword(password []byte) (string, error) {
	if len(password) < minPassword {
		return "", fmt.Errorf("password too short: use at least %d characters", minPassword)
	}
	h, err := bcrypt.GenerateFromPassword(password, bcryptCost)
	if errors.Is(err, bcrypt.ErrPasswordTooLong) {
		return "", errors.New("password too long: bcrypt uses at most 72 bytes")
	}
	return string(h), err
}

// session is one logged-in browser. The CSRF token goes into every admin form.
type session struct {
	csrf    string
	expires time.Time
}

// sessionStore keeps sessions in memory: a restart logs everyone out, which is fine for one admin.
type sessionStore struct {
	mu sync.Mutex
	m  map[string]session // session token -> session
}

// create starts a new session and returns its token (a fresh one on every login: no fixation).
func (s *sessionStore) create(now time.Time) string {
	token := rand.Text() // 128 random bits, base32
	s.mu.Lock()
	defer s.mu.Unlock()
	for t, ss := range s.m { // drop expired sessions while we are here
		if now.After(ss.expires) {
			delete(s.m, t)
		}
	}
	s.m[token] = session{csrf: rand.Text(), expires: now.Add(sessionTTL)}
	return token
}

// get returns the live session for token; expired sessions are removed.
func (s *sessionStore) get(token string, now time.Time) (session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ss, ok := s.m[token]
	if ok && now.After(ss.expires) {
		delete(s.m, token)
		return session{}, false
	}
	return ss, ok
}

// end removes a session (logout).
func (s *sessionStore) end(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, token)
}

// failures counts failed logins of one IP inside the current window.
type failures struct {
	count int
	start time.Time
}

// loginLimiter blocks an IP for the rest of the window after maxFailures failed logins.
type loginLimiter struct {
	mu sync.Mutex
	m  map[string]failures
}

// wait returns how long ip must wait before trying again; 0 means it may try now.
func (l *loginLimiter) wait(ip string, now time.Time) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	f, ok := l.m[ip]
	if !ok {
		return 0
	}
	end := f.start.Add(failureWindow)
	if !now.Before(end) { // window over: forget the old failures
		delete(l.m, ip)
		return 0
	}
	if f.count >= maxFailures {
		return end.Sub(now)
	}
	return 0
}

// fail records one failed login for ip.
func (l *loginLimiter) fail(ip string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	f, ok := l.m[ip]
	if !ok || !now.Before(f.start.Add(failureWindow)) {
		f = failures{start: now}
	}
	f.count++
	l.m[ip] = f
}

// reset forgets ip's failures after a successful login.
func (l *loginLimiter) reset(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.m, ip)
}

// clientIP is the peer address. No X-Forwarded-For: the admin is never behind a trusted proxy.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// sessionKey stores the current session in the request context.
type sessionKey struct{}

// currentSession returns the session of a request that passed requireAuth.
func currentSession(r *http.Request) session {
	ss, _ := r.Context().Value(sessionKey{}).(session)
	return ss
}

// sessionFromCookie returns the request's live session, if any.
func (a *Admin) sessionFromCookie(r *http.Request) (session, bool) {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return session{}, false
	}
	return a.sessions.get(c.Value, a.now())
}

// requireAuth lets only logged-in requests through; unsafe methods must also carry the
// session's CSRF token in the "csrf" form field. Form bodies are capped at maxFormBody.
func (a *Admin) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return a.requireAuthLimit(maxFormBody, next)
}

// requireAuthLimit is requireAuth with its own body limit (uploads need more). Multipart forms
// are kept in memory up to that limit: the container's root filesystem is read-only, so
// there is nowhere to spill temporary files.
func (a *Admin) requireAuthLimit(limit int64, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ss, ok := a.sessionFromCookie(r)
		if !ok {
			if r.Method == http.MethodGet || r.Method == http.MethodHead {
				http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
				return
			}
			http.Error(w, "not logged in", http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			r.Body = http.MaxBytesReader(w, r.Body, limit) // before anything parses the form
			var err error
			if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
				err = r.ParseMultipartForm(limit)
			} else {
				err = r.ParseForm()
			}
			if err != nil {
				var tooBig *http.MaxBytesError
				if errors.As(err, &tooBig) {
					http.Error(w, "form too large", http.StatusRequestEntityTooLarge)
					return
				}
				http.Error(w, "bad form", http.StatusBadRequest)
				return
			}
			got := r.PostForm.Get("csrf")
			if subtle.ConstantTimeCompare([]byte(got), []byte(ss.csrf)) != 1 {
				http.Error(w, "invalid CSRF token", http.StatusForbidden)
				return
			}
		}
		next(w, r.WithContext(context.WithValue(r.Context(), sessionKey{}, ss)))
	}
}

// loginData is what login.html receives.
type loginData struct {
	Error    string
	Disabled bool // no ADMIN_PASSWORD_HASH configured
}

// loginPage shows the login form, or sends a logged-in user to the dashboard.
func (a *Admin) loginPage(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.sessionFromCookie(r); ok {
		http.Redirect(w, r, "/admin/", http.StatusSeeOther)
		return
	}
	a.render(w, http.StatusOK, "login", Page{Title: "Log in", Data: loginData{Disabled: a.passwordHash == nil}})
}

// login checks the password, with a per-IP limit on failures, then starts a session.
func (a *Admin) login(w http.ResponseWriter, r *http.Request) {
	if a.passwordHash == nil {
		a.render(w, http.StatusServiceUnavailable, "login", Page{Title: "Log in", Data: loginData{Disabled: true}})
		return
	}
	ip, now := clientIP(r), a.now()
	// Blocked IPs are refused before bcrypt runs: no guessing and no CPU burned.
	if wait := a.limiter.wait(ip, now); wait > 0 {
		minutes := int(math.Ceil(wait.Minutes()))
		w.Header().Set("Retry-After", fmt.Sprint(int(math.Ceil(wait.Seconds()))))
		a.render(w, http.StatusTooManyRequests, "login", Page{Title: "Log in", Data: loginData{
			Error: fmt.Sprintf("Too many failed attempts. Try again in %d min.", minutes),
		}})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxLoginBody)
	password := r.PostFormValue("password")
	if bcrypt.CompareHashAndPassword(a.passwordHash, []byte(password)) != nil {
		a.limiter.fail(ip, now)
		slog.Warn("admin: failed login", "ip", ip)
		a.render(w, http.StatusUnauthorized, "login", Page{Title: "Log in", Data: loginData{Error: "Wrong password."}})
		return
	}

	a.limiter.reset(ip)
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    a.sessions.create(now),
		Path:     "/admin/",
		MaxAge:   int(sessionTTL.Seconds()),
		HttpOnly: true,                    // JavaScript can't read it
		SameSite: http.SameSiteStrictMode, // never sent on requests started by other sites
		Secure:   r.TLS != nil,            // HTTPS only, once the admin is served over HTTPS
	})
	slog.Info("admin: login", "ip", ip)
	http.Redirect(w, r, "/admin/", http.StatusSeeOther)
}

// logout ends the session and clears the cookie. Wrapped by requireAuth, so it needs the CSRF token.
func (a *Admin) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		a.sessions.end(c.Value)
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: "", Path: "/admin/", MaxAge: -1,
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil,
	})
	http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
}
