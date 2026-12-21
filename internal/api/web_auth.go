package api

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	webSessionCookieName  = "orbix_session"
	webCSRFHeaderName     = "X-Orbix-CSRF"
	defaultWebSessionTTL  = 12 * time.Hour
	maxActiveWebSessions  = 64
	loginMaxFailures      = 5
	loginWindowDuration   = 15 * time.Minute
	maxTrackedLoginIPs    = 2048
)

type webSessionContextKey struct{}

type webSession struct {
	ID         string
	Username   string
	CSRFToken  string
	CreatedAt  time.Time
	ExpiresAt  time.Time
	LastSeenAt time.Time
}

type webSessionStore struct {
	mu       sync.Mutex
	ttl      time.Duration
	now      func() time.Time
	sessions map[string]*webSession
}

func newWebSessionStore(ttl time.Duration, now func() time.Time) *webSessionStore {
	if ttl <= 0 {
		ttl = defaultWebSessionTTL
	}
	if now == nil {
		now = time.Now
	}
	return &webSessionStore{
		ttl:      ttl,
		now:      now,
		sessions: make(map[string]*webSession),
	}
}

func (s *webSessionStore) Create(username string) (*webSession, error) {
	id, err := randomHexToken(32)
	if err != nil {
		return nil, err
	}
	csrf, err := randomHexToken(32)
	if err != nil {
		return nil, err
	}

	now := s.now().UTC()
	sess := &webSession{
		ID:         id,
		Username:   username,
		CSRFToken:  csrf,
		CreatedAt:  now,
		ExpiresAt:  now.Add(s.ttl),
		LastSeenAt: now,
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(now)
	if len(s.sessions) >= maxActiveWebSessions {
		s.evictOldestLocked()
	}
	s.sessions[id] = sess
	cp := *sess
	return &cp, nil
}

func (s *webSessionStore) Get(id string) (*webSession, bool) {
	if id == "" {
		return nil, false
	}
	now := s.now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[id]
	if !ok {
		return nil, false
	}
	if !now.Before(sess.ExpiresAt) {
		delete(s.sessions, id)
		return nil, false
	}
	sess.LastSeenAt = now
	sess.ExpiresAt = now.Add(s.ttl)
	cp := *sess
	return &cp, true
}

func (s *webSessionStore) Delete(id string) {
	if id == "" {
		return
	}
	s.mu.Lock()
	delete(s.sessions, id)
	s.mu.Unlock()
}

func (s *webSessionStore) pruneLocked(now time.Time) {
	for id, sess := range s.sessions {
		if !now.Before(sess.ExpiresAt) {
			delete(s.sessions, id)
		}
	}
}

func (s *webSessionStore) evictOldestLocked() {
	var oldestID string
	var oldestTime time.Time
	for id, sess := range s.sessions {
		if oldestID == "" || sess.LastSeenAt.Before(oldestTime) {
			oldestID = id
			oldestTime = sess.LastSeenAt
		}
	}
	if oldestID != "" {
		delete(s.sessions, oldestID)
	}
}

type loginRateLimiter struct {
	mu       sync.Mutex
	now      func() time.Time
	maxFails int
	window   time.Duration
	attempts map[string][]time.Time
}

func newLoginRateLimiter(maxFails int, window time.Duration, now func() time.Time) *loginRateLimiter {
	if maxFails <= 0 {
		maxFails = loginMaxFailures
	}
	if window <= 0 {
		window = loginWindowDuration
	}
	if now == nil {
		now = time.Now
	}
	return &loginRateLimiter{
		now:      now,
		maxFails: maxFails,
		window:   window,
		attempts: make(map[string][]time.Time),
	}
}

func (l *loginRateLimiter) Allow(key string) (bool, time.Duration) {
	now := l.now().UTC()
	cutoff := now.Add(-l.window)

	l.mu.Lock()
	defer l.mu.Unlock()

	filtered := filterAfter(l.attempts[key], cutoff)
	if len(filtered) == 0 {
		delete(l.attempts, key)
		return true, 0
	}
	l.attempts[key] = filtered
	if len(filtered) >= l.maxFails {
		retryAfter := filtered[0].Add(l.window).Sub(now)
		if retryAfter < time.Second {
			retryAfter = time.Second
		}
		return false, retryAfter
	}
	return true, 0
}

func (l *loginRateLimiter) RecordFailure(key string) {
	now := l.now().UTC()
	cutoff := now.Add(-l.window)

	l.mu.Lock()
	defer l.mu.Unlock()

	if len(l.attempts) >= maxTrackedLoginIPs {
		for k, times := range l.attempts {
			kept := filterAfter(times, cutoff)
			if len(kept) == 0 {
				delete(l.attempts, k)
			} else {
				l.attempts[k] = kept
			}
		}
	}
	filtered := filterAfter(l.attempts[key], cutoff)
	l.attempts[key] = append(filtered, now)
}

func (l *loginRateLimiter) Reset(key string) {
	l.mu.Lock()
	delete(l.attempts, key)
	l.mu.Unlock()
}

func filterAfter(times []time.Time, cutoff time.Time) []time.Time {
	if len(times) == 0 {
		return nil
	}
	out := times[:0]
	for _, ts := range times {
		if ts.After(cutoff) {
			out = append(out, ts)
		}
	}
	return out
}

func randomHexToken(numBytes int) (string, error) {
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func withWebSession(ctx context.Context, sess *webSession) context.Context {
	return context.WithValue(ctx, webSessionContextKey{}, sess)
}

func webSessionFromContext(ctx context.Context) (*webSession, bool) {
	sess, ok := ctx.Value(webSessionContextKey{}).(*webSession)
	return sess, ok && sess != nil
}

func constantTimeStringEqual(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func webSecurityHeaders(trustProxy bool) func(http.Handler) http.Handler {
	const csp = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'"
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("X-Frame-Options", "DENY")
			h.Set("Referrer-Policy", "no-referrer")
			h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
			h.Set("Content-Security-Policy", csp)
			if isHTTPSRequest(r, trustProxy) {
				h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
			}
			next.ServeHTTP(w, r)
		})
	}
}

func webHostGuard(allowedHosts []string) func(http.Handler) http.Handler {
	if len(allowedHosts) == 0 {
		return func(next http.Handler) http.Handler { return next }
	}
	allowed := make(map[string]struct{}, len(allowedHosts))
	for _, h := range allowedHosts {
		norm := normalizeHost(h)
		if norm != "" {
			allowed[norm] = struct{}{}
		}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			host := normalizeHost(r.Host)
			if _, ok := allowed[host]; !ok {
				writeError(w, http.StatusForbidden, "forbidden_host", "request Host header is not in web.allowed_hosts", "")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func normalizeHost(raw string) string {
	host := strings.TrimSpace(raw)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.ToLower(strings.Trim(host, "[]"))
}

func isHTTPSRequest(r *http.Request, trustProxy bool) bool {
	if r.TLS != nil {
		return true
	}
	if !trustProxy {
		return false
	}
	proto := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto"))
	if idx := strings.IndexByte(proto, ','); idx >= 0 {
		proto = strings.TrimSpace(proto[:idx])
	}
	return strings.EqualFold(proto, "https")
}

func clientIP(r *http.Request, trustProxy bool) string {
	peer := r.RemoteAddr
	if host, _, err := net.SplitHostPort(peer); err == nil {
		peer = host
	}
	peer = strings.Trim(peer, "[]")

	if trustProxy && isTrustedProxyPeer(peer) {
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			parts := strings.Split(xff, ",")
			for i := len(parts) - 1; i >= 0; i-- {
				candidate := strings.TrimSpace(parts[i])
				if ip := net.ParseIP(candidate); ip != nil {
					if !isTrustedProxyPeer(candidate) || i == 0 {
						return ip.String()
					}
				}
			}
		}
		if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
			if ip := net.ParseIP(xri); ip != nil {
				return ip.String()
			}
		}
	}
	return peer
}

func isTrustedProxyPeer(host string) bool {
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate()
}

func validateSameOrigin(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}
