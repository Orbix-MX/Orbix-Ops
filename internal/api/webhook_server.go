package api

import (
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/orbix-deploy/orbix-deploy/internal/core"
	"github.com/orbix-deploy/orbix-deploy/internal/service"
)

const maxWebhookBodyBytes = 2 << 20 // 2 MiB

// WebhookServer is an isolated HTTP listener (separate port from Admin API)
// that accepts ONLY signed public webhook deliveries (see ADR-0003).
type WebhookServer struct {
	router   *chi.Mux
	webhooks *service.WebhookService
	logger   *slog.Logger
}

func NewWebhookServer(webhooks *service.WebhookService, logger *slog.Logger) *WebhookServer {
	if logger == nil {
		logger = slog.Default()
	}
	s := &WebhookServer{
		router:   chi.NewRouter(),
		webhooks: webhooks,
		logger:   logger,
	}

	r := s.router
	r.Use(middleware.RequestID)
	r.Use(middleware.Recoverer)

	r.Get("/webhooks/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
	r.Post("/webhooks/github/{appID}", s.handleGitHub)
	r.Post("/webhooks/azure/{appID}", s.handleAzureDevOps)

	return s
}

func (s *WebhookServer) Handler() http.Handler {
	return s.router
}

func (s *WebhookServer) handleGitHub(w http.ResponseWriter, r *http.Request) {
	if s.webhooks == nil {
		writeError(w, http.StatusNotImplemented, "not_configured", "webhook service unavailable", "")
		return
	}

	appID := chi.URLParam(r, "appID")
	deliveryID := r.Header.Get("X-GitHub-Delivery")
	eventType := r.Header.Get("X-GitHub-Event")
	signature := r.Header.Get("X-Hub-Signature-256")

	body, err := io.ReadAll(io.LimitReader(r.Body, maxWebhookBodyBytes))
	if err != nil {
		writeError(w, http.StatusBadRequest, "read_error", "failed to read webhook body", "")
		return
	}

	res, err := s.webhooks.HandleGitHubDelivery(r.Context(), appID, deliveryID, eventType, signature, body)
	if err != nil {
		if errors.Is(err, service.ErrUnauthorizedWebhook) {
			writeError(w, http.StatusUnauthorized, "invalid_signature", "invalid or missing webhook signature", "")
			return
		}
		if errors.Is(err, core.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "application not found", "")
			return
		}
		if errors.Is(err, core.ErrValidation) {
			writeError(w, http.StatusBadRequest, "validation_error", err.Error(), "")
			return
		}
		s.logger.Error("webhook handler error", slog.String("app_id", appID), slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "internal_error", "internal error processing webhook", "")
		return
	}

	code := http.StatusAccepted
	if res.Status == core.WebhookDuplicate || eventType == "ping" {
		code = http.StatusOK
	}
	writeJSON(w, code, map[string]any{
		"status":     res.Status,
		"message":    res.Message,
		"job_id":     res.JobID,
		"branch":     res.Branch,
		"commit_sha": res.CommitSHA,
	})
}

func (s *WebhookServer) handleAzureDevOps(w http.ResponseWriter, r *http.Request) {
	if s.webhooks == nil {
		writeError(w, http.StatusNotImplemented, "not_configured", "webhook service unavailable", "")
		return
	}

	appID := chi.URLParam(r, "appID")
	authHeader := r.Header.Get("Authorization")
	customToken := r.Header.Get("X-Orbix-Webhook-Token")

	body, err := io.ReadAll(io.LimitReader(r.Body, maxWebhookBodyBytes))
	if err != nil {
		writeError(w, http.StatusBadRequest, "read_error", "failed to read webhook body", "")
		return
	}

	res, err := s.webhooks.HandleAzureDevOpsDelivery(r.Context(), appID, authHeader, customToken, body)
	if err != nil {
		if errors.Is(err, service.ErrUnauthorizedWebhook) {
			writeError(w, http.StatusUnauthorized, "invalid_signature", "invalid or missing webhook credentials", "")
			return
		}
		if errors.Is(err, core.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "application not found", "")
			return
		}
		if errors.Is(err, core.ErrValidation) {
			writeError(w, http.StatusBadRequest, "validation_error", err.Error(), "")
			return
		}
		s.logger.Error("azure webhook handler error", slog.String("app_id", appID), slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "internal_error", "internal error processing webhook", "")
		return
	}

	code := http.StatusAccepted
	if res.Status == core.WebhookDuplicate {
		code = http.StatusOK
	}
	writeJSON(w, code, map[string]any{
		"status":     res.Status,
		"message":    res.Message,
		"job_id":     res.JobID,
		"branch":     res.Branch,
		"commit_sha": res.CommitSHA,
	})
}
