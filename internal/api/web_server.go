package api

import (
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/orbix-deploy/orbix-deploy/internal/config"
	"github.com/orbix-deploy/orbix-deploy/internal/webui"
)

type WebServerConfig struct {
	Admin         *AdminServer
	Username      string
	PasswordHash  string
	AllowedHosts  []string
	TrustProxy    bool
	SessionTTL    time.Duration
	StaticHandler http.Handler
	Logger        *slog.Logger
	Now           func() time.Time
}

type WebServer struct {
	router       *chi.Mux
	admin        *AdminServer
	username     string
	passwordHash string
	trustProxy   bool
	sessions     *webSessionStore
	limiter      *loginRateLimiter
	logger       *slog.Logger
}

type webLoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type webSessionResponse struct {
	Authenticated bool   `json:"authenticated"`
	Username      string `json:"username,omitempty"`
	CSRFToken     string `json:"csrf_token,omitempty"`
	ExpiresAt     string `json:"expires_at,omitempty"`
	WebMode       bool   `json:"web_mode"`
}

func NewWebServer(cfg WebServerConfig) *WebServer {
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	username := strings.TrimSpace(cfg.Username)
	if username == "" {
		username = config.DefaultWebUsername
	}
	staticHandler := cfg.StaticHandler
	if staticHandler == nil {
		staticHandler = webui.Handler()
	}

	s := &WebServer{
		router:       chi.NewRouter(),
		admin:        cfg.Admin,
		username:     username,
		passwordHash: strings.TrimSpace(cfg.PasswordHash),
		trustProxy:   cfg.TrustProxy,
		sessions:     newWebSessionStore(cfg.SessionTTL, cfg.Now),
		limiter:      newLoginRateLimiter(loginMaxFailures, loginWindowDuration, cfg.Now),
		logger:       logger,
	}

	r := s.router
	r.Use(middleware.RequestID)
	r.Use(middleware.Recoverer)
	r.Use(s.requestLogger)
	r.Use(webSecurityHeaders(cfg.TrustProxy))
	r.Use(webHostGuard(cfg.AllowedHosts))

	r.Route("/api/web/auth", func(r chi.Router) {
		r.Get("/session", s.handleSessionStatus)
		r.Post("/login", s.handleLogin)
		r.Post("/logout", s.handleLogout)
	})

	if s.admin != nil {
		r.Route("/api/v1", func(r chi.Router) {
			r.Use(s.sessionAuthGuard)
			r.Use(s.csrfGuard)
			s.admin.registerV1Routes(r)
		})
	}

	r.Handle("/*", staticHandler)
	return s
}

func (s *WebServer) Handler() http.Handler {
	return s.router
}

func (s *WebServer) requestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		if strings.HasPrefix(r.URL.Path, "/api/") {
			s.logger.Info("web api request",
				slog.String("method", r.Method),
				slog.String("path", r.URL.Path),
				slog.Int("status", ww.Status()),
				slog.Duration("duration", time.Since(start)),
				slog.String("request_id", middleware.GetReqID(r.Context())),
			)
		}
	})
}

func (s *WebServer) currentSession(r *http.Request) (*webSession, bool) {
	cookie, err := r.Cookie(webSessionCookieName)
	if err != nil || cookie == nil || strings.TrimSpace(cookie.Value) == "" {
		return nil, false
	}
	return s.sessions.Get(cookie.Value)
}

func (s *WebServer) handleSessionStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	sess, ok := s.currentSession(r)
	if !ok {
		writeJSON(w, http.StatusOK, webSessionResponse{
			Authenticated: false,
			WebMode:       true,
		})
		return
	}
	writeJSON(w, http.StatusOK, webSessionResponse{
		Authenticated: true,
		Username:      sess.Username,
		CSRFToken:     sess.CSRFToken,
		ExpiresAt:     sess.ExpiresAt.Format(time.RFC3339),
		WebMode:       true,
	})
}

func (s *WebServer) handleLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !validateSameOrigin(r) {
		writeError(w, http.StatusForbidden, "invalid_origin", "cross-origin login request rejected", "")
		return
	}

	ip := clientIP(r, s.trustProxy)
	if allowed, retryAfter := s.limiter.Allow(ip); !allowed {
		secs := int(retryAfter.Seconds())
		if secs < 1 {
			secs = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		writeError(w, http.StatusTooManyRequests, "rate_limited", "too many failed login attempts; try again later", "")
		return
	}

	var req webLoginRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error(), "")
		return
	}

	userOK := constantTimeStringEqual(strings.TrimSpace(req.Username), s.username)
	passOK := config.VerifyPassword(s.passwordHash, req.Password)
	if !userOK || !passOK {
		s.limiter.RecordFailure(ip)
		s.logger.Warn("web login failed",
			slog.String("remote_ip", ip),
			slog.String("request_id", middleware.GetReqID(r.Context())),
		)
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "invalid username or password", "")
		return
	}

	s.limiter.Reset(ip)
	sess, err := s.sessions.Create(s.username)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "session_error", "failed to create session", "")
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     webSessionCookieName,
		Value:    sess.ID,
		Path:     "/",
		HttpOnly: true,
		Secure:   isHTTPSRequest(r, s.trustProxy),
		SameSite: http.SameSiteStrictMode,
		MaxAge:   int(s.sessions.ttl.Seconds()),
	})

	s.logger.Info("web login succeeded",
		slog.String("username", sess.Username),
		slog.String("remote_ip", ip),
		slog.String("request_id", middleware.GetReqID(r.Context())),
	)

	writeJSON(w, http.StatusOK, webSessionResponse{
		Authenticated: true,
		Username:      sess.Username,
		CSRFToken:     sess.CSRFToken,
		ExpiresAt:     sess.ExpiresAt.Format(time.RFC3339),
		WebMode:       true,
	})
}

func (s *WebServer) handleLogout(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !validateSameOrigin(r) {
		writeError(w, http.StatusForbidden, "invalid_origin", "cross-origin logout request rejected", "")
		return
	}
	sess, ok := s.currentSession(r)
	if !ok {
		s.clearSessionCookie(w, r)
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	providedCSRF := strings.TrimSpace(r.Header.Get(webCSRFHeaderName))
	if !constantTimeStringEqual(providedCSRF, sess.CSRFToken) {
		writeError(w, http.StatusForbidden, "csrf_invalid", "missing or invalid CSRF token", "")
		return
	}
	s.sessions.Delete(sess.ID)
	s.clearSessionCookie(w, r)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *WebServer) clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     webSessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   isHTTPSRequest(r, s.trustProxy),
		SameSite: http.SameSiteStrictMode,
		MaxAge:   -1,
	})
}

func (s *WebServer) sessionAuthGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		sess, ok := s.currentSession(r)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized", "web session required; please sign in", "")
			return
		}
		if r.Header.Get("X-Orbix-Client") == "" {
			r.Header.Set("X-Orbix-Client", "web")
		}
		next.ServeHTTP(w, r.WithContext(withWebSession(r.Context(), sess)))
	})
}

func (s *WebServer) csrfGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}
		if !validateSameOrigin(r) {
			writeError(w, http.StatusForbidden, "invalid_origin", "cross-origin mutating request rejected", "")
			return
		}
		sess, ok := webSessionFromContext(r.Context())
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized", "web session required", "")
			return
		}
		provided := strings.TrimSpace(r.Header.Get(webCSRFHeaderName))
		if provided == "" || !constantTimeStringEqual(provided, sess.CSRFToken) {
			writeError(w, http.StatusForbidden, "csrf_invalid", "missing or invalid CSRF token", "")
			return
		}
		next.ServeHTTP(w, r)
	})
}
