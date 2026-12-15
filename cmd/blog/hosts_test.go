package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestAllowHosts: loopback names and listed names pass on any port, anything else gets 421.
func TestAllowHosts(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	h := allowHosts(parseAllowedHosts(" Laptop.Tail1234.ts.net , ,"), ok)
	for host, want := range map[string]int{
		"localhost:8080":              http.StatusOK,
		"LOCALHOST:8080":              http.StatusOK,
		"localhost.:8080":             http.StatusOK,
		"127.0.0.1:8080":              http.StatusOK,
		"127.0.0.1":                   http.StatusOK,
		"[::1]:8080":                  http.StatusOK,
		"laptop.tail1234.ts.net":      http.StatusOK,
		"laptop.tail1234.ts.net:443":  http.StatusOK,
		"evil.example:8080":           http.StatusMisdirectedRequest, // DNS rebinding
		"127.0.0.1.nip.io:8080":       http.StatusMisdirectedRequest,
		"192.168.1.20:8080":           http.StatusMisdirectedRequest, // LAN address
		"app:8080":                    http.StatusMisdirectedRequest, // another container
		"":                            http.StatusMisdirectedRequest,
		"localhost.evil.example:8080": http.StatusMisdirectedRequest,
	} {
		req := httptest.NewRequest(http.MethodGet, "/admin/login", nil)
		req.Host = host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("Host %q: status = %d, want %d", host, rec.Code, want)
		}
	}
}
