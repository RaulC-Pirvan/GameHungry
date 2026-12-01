package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestHealthz checks /healthz returns 200 and "ok".
func TestHealthz(t *testing.T) {
	// Fake request + recorder: no real server or network needed.
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()

	newMux().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got, want := rec.Body.String(), "ok\n"; got != want {
		t.Errorf("body = %q, want %q", got, want)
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
		{"unknown path", http.MethodGet, "/nu-exista", http.StatusNotFound},
		{"wrong method", http.MethodPost, "/healthz", http.StatusMethodNotAllowed},
	}

	mux := newMux()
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
