package api

import (
	"crypto/subtle"
	"net"
	"net/http"
	"strings"
)

// loopbackHostGuard blocks DNS rebinding attacks by rejecting requests whose
// Host header is not a loopback address (127.0.0.1, localhost, ::1).
func loopbackHostGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		host = strings.ToLower(strings.Trim(host, "[]"))
		switch host {
		case "127.0.0.1", "localhost", "::1":
			next.ServeHTTP(w, r)
		default:
			writeError(w, http.StatusForbidden, "forbidden_host", "admin API accepts loopback Host headers only", "")
		}
	})
}

// bearerAuthGuard enforces constant-time Bearer token authentication.
func bearerAuthGuard(expectedToken string) func(http.Handler) http.Handler {
	expected := []byte(expectedToken)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			auth := r.Header.Get("Authorization")
			const prefix = "Bearer "
			if !strings.HasPrefix(auth, prefix) {
				writeError(w, http.StatusUnauthorized, "unauthorized", "missing or invalid Authorization Bearer token", "")
				return
			}
			provided := []byte(strings.TrimPrefix(auth, prefix))
			if len(provided) != len(expected) || subtle.ConstantTimeCompare(provided, expected) != 1 {
				writeError(w, http.StatusUnauthorized, "unauthorized", "invalid admin token", "")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
