package main

import (
	"log/slog"
	"net"
	"net/http"
	"strings"
)

// loopbackHosts are always allowed: this machine, by name or address.
var loopbackHosts = []string{"localhost", "127.0.0.1", "::1"}

// parseAllowedHosts reads ALLOWED_HOSTS: extra host names, comma-separated, without ports
// (e.g. a Tailscale name like "laptop.tail1234.ts.net"). The loopback names are always in.
func parseAllowedHosts(env string) map[string]bool {
	allowed := make(map[string]bool)
	for _, h := range loopbackHosts {
		allowed[h] = true
	}
	for h := range strings.SplitSeq(env, ",") {
		if h = strings.ToLower(strings.TrimSpace(h)); h != "" {
			allowed[h] = true
		}
	}
	return allowed
}

// allowHosts rejects requests whose Host header is not an allowed name (any port). Binding to
// 127.0.0.1 stops other machines, but not a web page in your own browser that makes its domain
// resolve to 127.0.0.1 (DNS rebinding): its requests carry its own name as Host.
func allowHosts(allowed map[string]bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h // "localhost:8080" -> "localhost", "[::1]:8080" -> "::1"
		}
		host = strings.ToLower(strings.TrimSuffix(host, ".")) // "localhost." is the same name
		if !allowed[host] {
			slog.Warn("rejected request for unknown host", "host", r.Host, "remote", r.RemoteAddr)
			// 421 Misdirected Request: this server doesn't answer for that name.
			http.Error(w, "unknown host; add it to ALLOWED_HOSTS", http.StatusMisdirectedRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
}
