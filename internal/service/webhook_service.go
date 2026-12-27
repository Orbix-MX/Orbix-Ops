package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

var ErrUnauthorizedWebhook = errors.New("invalid or missing webhook signature")

type WebhookRepository interface {
	InsertWebhookEvent(ctx context.Context, ev core.WebhookEvent) (core.WebhookEvent, error)
	GetWebhookEventByDeliveryID(ctx context.Context, deliveryID string) (core.WebhookEvent, error)
	ListWebhookEventsByApp(ctx context.Context, appID string, limit int64) ([]core.WebhookEvent, error)
}

type WebhookConfigResult struct {
	AppID             string
	AppName           string
	Configured        bool
	AutoDeploy        bool
	EndpointPath      string
	AzureEndpointPath string
	WebhookSecret     string // Returned ONLY on configure; never returned on Status.
	WebhookHostname   string
	WatchPaths        []string
}

type WebhookStatusView struct {
	AppID             string
	AppName           string
	Configured        bool
	AutoDeploy        bool
	EndpointPath      string
	AzureEndpointPath string
	WatchPaths        []string
	RecentEvents      []core.WebhookEvent
}

// githubPushCommitLimit is a conservative cap on commits embedded in a GitHub push payload
// (historically 20). Pushes at or above it may carry an incomplete file list, so path
// filtering fails open and deploys.
const githubPushCommitLimit = 20

type githubPushCommit struct {
	Added    []string `json:"added"`
	Modified []string `json:"modified"`
	Removed  []string `json:"removed"`
}

// githubChangedFiles returns every file touched by the push and whether that list is
// known to be complete. Empty commit lists (new branch, force-push) are treated as incomplete.
func githubChangedFiles(commits []githubPushCommit) ([]string, bool) {
	if len(commits) == 0 || len(commits) >= githubPushCommitLimit {
		return nil, false
	}
	var files []string
	for _, c := range commits {
		files = append(files, c.Added...)
		files = append(files, c.Modified...)
		files = append(files, c.Removed...)
	}
	return files, true
}

type WebhookDeliveryResult struct {
	Status       core.WebhookEventStatus
	Message      string
	JobID        string
	Branch       string
	CommitSHA    string
}

type WebhookService struct {
	apps        *ApplicationService
	appRepo     AppRepository
	envSvc      *EnvService
	repo        WebhookRepository
	worker      *JobWorker
	network     *NetworkService
	webhookAddr string
	audit       AuditRecorder
	logger      *slog.Logger
}

type WebhookServiceConfig struct {
	Apps        *ApplicationService
	AppRepo     AppRepository
	EnvService  *EnvService
	Repo        WebhookRepository
	Worker      *JobWorker
	Network     *NetworkService
	WebhookAddr string
	Audit       AuditRecorder
	Logger      *slog.Logger
}

func NewWebhookService(cfg WebhookServiceConfig) *WebhookService {
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &WebhookService{
		apps:        cfg.Apps,
		appRepo:     cfg.AppRepo,
		envSvc:      cfg.EnvService,
		repo:        cfg.Repo,
		worker:      cfg.Worker,
		network:     cfg.Network,
		webhookAddr: cfg.WebhookAddr,
		audit:       cfg.Audit,
		logger:      logger,
	}
}

func webhookSecretKey(appID string) string {
	return "webhook_secret:" + appID
}

// Configure sets or rotates an app's encrypted GitHub webhook HMAC secret, updates auto_deploy,
// and optionally exposes /webhooks/* on Caddy under webhookHostname.
// watchPaths nil keeps the current path filter; a non-nil empty slice clears it.
func (s *WebhookService) Configure(ctx context.Context, actor, appIDOrName, providedSecret string, autoDeploy bool, webhookHostname string, watchPaths *[]string) (WebhookConfigResult, error) {
	app, err := s.apps.Get(ctx, appIDOrName)
	if err != nil {
		return WebhookConfigResult{}, err
	}
	if app.IsLocalSource() {
		return WebhookConfigResult{}, core.NewValidationError("source_type", "CI/CD webhooks are not supported for local folder applications")
	}
	if watchPaths != nil {
		normalized, err := core.NormalizeWatchPaths(*watchPaths)
		if err != nil {
			return WebhookConfigResult{}, err
		}
		app.WatchPaths = normalized
	}

	secret := strings.TrimSpace(providedSecret)
	if secret == "" {
		buf := make([]byte, 32)
		if _, err := rand.Read(buf); err != nil {
			return WebhookConfigResult{}, fmt.Errorf("generate webhook secret: %w", err)
		}
		secret = hex.EncodeToString(buf)
	}

	if err := s.envSvc.SetSystemSecret(ctx, actor, webhookSecretKey(app.ID), "webhook", secret); err != nil {
		return WebhookConfigResult{}, err
	}

	app.AutoDeploy = autoDeploy
	app.UpdatedAt = time.Now().UTC()
	if _, err := s.appRepo.UpdateApplication(ctx, app); err != nil {
		return WebhookConfigResult{}, err
	}

	normalizedHost := ""
	if strings.TrimSpace(webhookHostname) != "" && s.network != nil && s.webhookAddr != "" {
		h, err := core.NormalizeAndValidateHostname(webhookHostname)
		if err != nil {
			return WebhookConfigResult{}, err
		}
		if err := s.network.SetWebhookIngressRoute(ctx, h, s.webhookAddr); err != nil {
			return WebhookConfigResult{}, err
		}
		normalizedHost = h
	}

	s.recordAudit(ctx, actor, "webhook.configure", app.ID, core.AuditSuccess, map[string]any{
		"app":         app.Name,
		"auto_deploy": autoDeploy,
		"hostname":    normalizedHost,
		"watch_paths": app.WatchPaths,
	})

	return WebhookConfigResult{
		AppID:             app.ID,
		AppName:           app.Name,
		Configured:        true,
		AutoDeploy:        app.AutoDeploy,
		EndpointPath:      "/webhooks/github/" + app.ID,
		AzureEndpointPath: "/webhooks/azure/" + app.ID,
		WebhookSecret:     secret,
		WebhookHostname:   normalizedHost,
		WatchPaths:        app.WatchPaths,
	}, nil
}

// SetWatchPaths replaces the GitHub push path filter without touching the webhook secret.
func (s *WebhookService) SetWatchPaths(ctx context.Context, actor, appIDOrName string, patterns []string) (core.Application, error) {
	app, err := s.apps.Get(ctx, appIDOrName)
	if err != nil {
		return core.Application{}, err
	}
	if app.IsLocalSource() {
		return core.Application{}, core.NewValidationError("source_type", "CI/CD webhooks are not supported for local folder applications")
	}
	normalized, err := core.NormalizeWatchPaths(patterns)
	if err != nil {
		return core.Application{}, err
	}
	app.WatchPaths = normalized
	app.UpdatedAt = time.Now().UTC()
	updated, err := s.appRepo.UpdateApplication(ctx, app)
	if err != nil {
		return core.Application{}, err
	}
	s.recordAudit(ctx, actor, "webhook.watch_paths", app.ID, core.AuditSuccess, map[string]any{
		"app":         app.Name,
		"watch_paths": normalized,
	})
	return updated, nil
}

func (s *WebhookService) Status(ctx context.Context, appIDOrName string) (WebhookStatusView, error) {
	app, err := s.apps.Get(ctx, appIDOrName)
	if err != nil {
		return WebhookStatusView{}, err
	}
	if app.IsLocalSource() {
		return WebhookStatusView{
			AppID:        app.ID,
			AppName:      app.Name,
			Configured:   false,
			AutoDeploy:   false,
			RecentEvents: []core.WebhookEvent{},
		}, nil
	}

	configured := false
	if sec, err := s.envSvc.GetSystemSecret(ctx, webhookSecretKey(app.ID)); err == nil && sec != "" {
		configured = true
	}

	events, err := s.repo.ListWebhookEventsByApp(ctx, app.ID, 20)
	if err != nil {
		return WebhookStatusView{}, err
	}

	return WebhookStatusView{
		AppID:             app.ID,
		AppName:           app.Name,
		Configured:        configured,
		AutoDeploy:        app.AutoDeploy,
		EndpointPath:      "/webhooks/github/" + app.ID,
		AzureEndpointPath: "/webhooks/azure/" + app.ID,
		WatchPaths:        app.WatchPaths,
		RecentEvents:      events,
	}, nil
}

// VerifyGitHubSignature validates X-Hub-Signature-256 using constant-time HMAC-SHA256 comparison.
func VerifyGitHubSignature(secret string, payload []byte, signatureHeader string) bool {
	const prefix = "sha256="
	if secret == "" || !strings.HasPrefix(signatureHeader, prefix) {
		return false
	}
	providedHex := strings.TrimPrefix(signatureHeader, prefix)
	providedMAC, err := hex.DecodeString(providedHex)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(payload)
	expectedMAC := mac.Sum(nil)
	return hmac.Equal(providedMAC, expectedMAC)
}

// HandleGitHubDelivery validates HMAC signature, enforces delivery-ID anti-replay deduplication,
// filters by configured branch, and enqueues a durable deployment job.
func (s *WebhookService) HandleGitHubDelivery(ctx context.Context, appID, deliveryID, eventType, sig256 string, body []byte) (WebhookDeliveryResult, error) {
	app, err := s.apps.Get(ctx, appID)
	if err != nil {
		return WebhookDeliveryResult{}, err
	}
	if app.IsLocalSource() {
		return WebhookDeliveryResult{}, ErrUnauthorizedWebhook
	}

	if deliveryID == "" {
		return WebhookDeliveryResult{}, core.NewValidationError("X-GitHub-Delivery", "missing delivery ID header")
	}
	if eventType == "" {
		eventType = "unknown"
	}

	secret, err := s.envSvc.GetSystemSecret(ctx, webhookSecretKey(app.ID))
	if err != nil || secret == "" {
		return WebhookDeliveryResult{}, ErrUnauthorizedWebhook
	}

	if !VerifyGitHubSignature(secret, body, sig256) {
		_, _ = s.repo.InsertWebhookEvent(ctx, core.WebhookEvent{
			ID:             uuid.NewString(),
			AppID:          app.ID,
			DeliveryID:     deliveryID + ":rejected:" + uuid.NewString()[:8],
			Provider:       "github",
			EventType:      eventType,
			SignatureValid: false,
			Status:         core.WebhookRejected,
			Reason:         "invalid HMAC-SHA256 signature",
			ReceivedAt:     time.Now().UTC(),
		})
		return WebhookDeliveryResult{Status: core.WebhookRejected, Message: "invalid signature"}, ErrUnauthorizedWebhook
	}

	// Anti-replay deduplication on X-GitHub-Delivery.
	if _, err := s.repo.GetWebhookEventByDeliveryID(ctx, deliveryID); err == nil {
		return WebhookDeliveryResult{
			Status:  core.WebhookDuplicate,
			Message: "duplicate delivery ignored",
		}, nil
	}

	if eventType == "ping" {
		_, err := s.repo.InsertWebhookEvent(ctx, core.WebhookEvent{
			ID:             uuid.NewString(),
			AppID:          app.ID,
			DeliveryID:     deliveryID,
			Provider:       "github",
			EventType:      eventType,
			SignatureValid: true,
			Status:         core.WebhookAccepted,
			Reason:         "ping acknowledged",
			ReceivedAt:     time.Now().UTC(),
		})
		if errors.Is(err, core.ErrAlreadyExists) {
			return WebhookDeliveryResult{Status: core.WebhookDuplicate, Message: "duplicate delivery ignored"}, nil
		}
		return WebhookDeliveryResult{Status: core.WebhookAccepted, Message: "pong"}, nil
	}

	if eventType != "push" {
		_, _ = s.repo.InsertWebhookEvent(ctx, core.WebhookEvent{
			ID:             uuid.NewString(),
			AppID:          app.ID,
			DeliveryID:     deliveryID,
			Provider:       "github",
			EventType:      eventType,
			SignatureValid: true,
			Status:         core.WebhookIgnored,
			Reason:         "unsupported event type " + eventType,
			ReceivedAt:     time.Now().UTC(),
		})
		return WebhookDeliveryResult{Status: core.WebhookIgnored, Message: "event type ignored"}, nil
	}

	var pushPayload struct {
		Ref     string             `json:"ref"`
		After   string             `json:"after"`
		Deleted bool               `json:"deleted"`
		Commits []githubPushCommit `json:"commits"`
	}
	if err := json.Unmarshal(body, &pushPayload); err != nil {
		return WebhookDeliveryResult{}, core.NewValidationError("body", "invalid GitHub push JSON payload")
	}

	branch := strings.TrimPrefix(pushPayload.Ref, "refs/heads/")
	if pushPayload.Deleted || !strings.HasPrefix(pushPayload.Ref, "refs/heads/") || branch != app.Branch {
		reason := fmt.Sprintf("branch %q does not match configured branch %q", branch, app.Branch)
		if pushPayload.Deleted {
			reason = "branch deletion ignored"
		}
		_, _ = s.repo.InsertWebhookEvent(ctx, core.WebhookEvent{
			ID:             uuid.NewString(),
			AppID:          app.ID,
			DeliveryID:     deliveryID,
			Provider:       "github",
			EventType:      eventType,
			Branch:         branch,
			CommitSHA:      pushPayload.After,
			SignatureValid: true,
			Status:         core.WebhookIgnored,
			Reason:         reason,
			ReceivedAt:     time.Now().UTC(),
		})
		return WebhookDeliveryResult{Status: core.WebhookIgnored, Message: reason, Branch: branch, CommitSHA: pushPayload.After}, nil
	}

	if !app.AutoDeploy {
		_, _ = s.repo.InsertWebhookEvent(ctx, core.WebhookEvent{
			ID:             uuid.NewString(),
			AppID:          app.ID,
			DeliveryID:     deliveryID,
			Provider:       "github",
			EventType:      eventType,
			Branch:         branch,
			CommitSHA:      pushPayload.After,
			SignatureValid: true,
			Status:         core.WebhookIgnored,
			Reason:         "auto_deploy is disabled",
			ReceivedAt:     time.Now().UTC(),
		})
		return WebhookDeliveryResult{Status: core.WebhookIgnored, Message: "auto_deploy is disabled", Branch: branch, CommitSHA: pushPayload.After}, nil
	}

	acceptReason := "deployment job enqueued"
	if len(app.WatchPaths) > 0 {
		files, complete := githubChangedFiles(pushPayload.Commits)
		if !complete {
			// Fail open: an incomplete file list must never silently skip a deploy.
			acceptReason = "deployment job enqueued (changed file list incomplete; path filter bypassed)"
		} else if !core.MatchesWatchPaths(app.WatchPaths, files) {
			reason := fmt.Sprintf("no changed files match watch_paths %v", app.WatchPaths)
			_, _ = s.repo.InsertWebhookEvent(ctx, core.WebhookEvent{
				ID:             uuid.NewString(),
				AppID:          app.ID,
				DeliveryID:     deliveryID,
				Provider:       "github",
				EventType:      eventType,
				Branch:         branch,
				CommitSHA:      pushPayload.After,
				SignatureValid: true,
				Status:         core.WebhookIgnored,
				Reason:         reason,
				ReceivedAt:     time.Now().UTC(),
			})
			return WebhookDeliveryResult{Status: core.WebhookIgnored, Message: reason, Branch: branch, CommitSHA: pushPayload.After}, nil
		}
	}

	if app.IsDraft || len(s.apps.ValidateForDeploy(app)) > 0 {
		reason := "application is a draft or has invalid configuration"
		_, _ = s.repo.InsertWebhookEvent(ctx, core.WebhookEvent{
			ID:             uuid.NewString(),
			AppID:          app.ID,
			DeliveryID:     deliveryID,
			Provider:       "github",
			EventType:      eventType,
			Branch:         branch,
			CommitSHA:      pushPayload.After,
			SignatureValid: true,
			Status:         core.WebhookIgnored,
			Reason:         reason,
			ReceivedAt:     time.Now().UTC(),
		})
		return WebhookDeliveryResult{Status: core.WebhookIgnored, Message: reason, Branch: branch, CommitSHA: pushPayload.After}, nil
	}

	// Atomically claim delivery_id before enqueueing job to prevent race-condition duplicates.
	_, err = s.repo.InsertWebhookEvent(ctx, core.WebhookEvent{
		ID:             uuid.NewString(),
		AppID:          app.ID,
		DeliveryID:     deliveryID,
		Provider:       "github",
		EventType:      eventType,
		Branch:         branch,
		CommitSHA:      pushPayload.After,
		SignatureValid: true,
		Status:         core.WebhookAccepted,
		Reason:         acceptReason,
		ReceivedAt:     time.Now().UTC(),
	})
	if err != nil {
		if errors.Is(err, core.ErrAlreadyExists) {
			return WebhookDeliveryResult{Status: core.WebhookDuplicate, Message: "duplicate delivery ignored"}, nil
		}
		return WebhookDeliveryResult{}, err
	}

	job, err := s.worker.Enqueue(ctx, app.ID, core.TriggerWebhook)
	if err != nil {
		return WebhookDeliveryResult{}, err
	}

	return WebhookDeliveryResult{
		Status:    core.WebhookAccepted,
		Message:   "deployment job queued",
		JobID:     job.ID,
		Branch:    branch,
		CommitSHA: pushPayload.After,
	}, nil
}

// VerifyAzureWebhookToken validates an Azure DevOps Service Hook secret passed via
// X-Orbix-Webhook-Token, Authorization: Bearer <secret>, or Authorization: Basic <user:secret>.
func VerifyAzureWebhookToken(expectedSecret, authHeader, customTokenHeader string) bool {
	if expectedSecret == "" {
		return false
	}
	expected := []byte(expectedSecret)
	ctEqual := func(candidate string) bool {
		b := []byte(candidate)
		return len(b) == len(expected) && subtle.ConstantTimeCompare(b, expected) == 1
	}

	if customTokenHeader != "" && ctEqual(strings.TrimSpace(customTokenHeader)) {
		return true
	}
	if strings.HasPrefix(authHeader, "Bearer ") && ctEqual(strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))) {
		return true
	}
	if strings.HasPrefix(authHeader, "Basic ") {
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(strings.TrimPrefix(authHeader, "Basic ")))
		if err == nil {
			user, pass, hasColon := strings.Cut(string(decoded), ":")
			if hasColon && (ctEqual(pass) || (pass == "" && ctEqual(user))) {
				return true
			}
		}
	}
	return false
}

// HandleAzureDevOpsDelivery processes Azure Repos Service Hooks (git.pushed events)
// with constant-time token verification, delivery ID anti-replay deduplication, and branch filtering.
func (s *WebhookService) HandleAzureDevOpsDelivery(ctx context.Context, appID, authHeader, customTokenHeader string, body []byte) (WebhookDeliveryResult, error) {
	app, err := s.apps.Get(ctx, appID)
	if err != nil {
		return WebhookDeliveryResult{}, err
	}
	if app.IsLocalSource() {
		return WebhookDeliveryResult{}, ErrUnauthorizedWebhook
	}

	secret, err := s.envSvc.GetSystemSecret(ctx, webhookSecretKey(app.ID))
	if err != nil || secret == "" {
		return WebhookDeliveryResult{}, ErrUnauthorizedWebhook
	}

	var payload struct {
		ID        string `json:"id"`
		EventType string `json:"eventType"`
		Resource  struct {
			RefUpdates []struct {
				Name        string `json:"name"`
				OldObjectID string `json:"oldObjectId"`
				NewObjectID string `json:"newObjectId"`
			} `json:"refUpdates"`
		} `json:"resource"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return WebhookDeliveryResult{}, core.NewValidationError("body", "invalid Azure DevOps webhook JSON payload")
	}

	eventType := payload.EventType
	if eventType == "" {
		eventType = "unknown"
	}
	deliveryID := strings.TrimSpace(payload.ID)
	if deliveryID == "" {
		sum := sha256.Sum256(body)
		deliveryID = "azure-hash:" + hex.EncodeToString(sum[:16])
	} else {
		deliveryID = "azure:" + deliveryID
	}

	if !VerifyAzureWebhookToken(secret, authHeader, customTokenHeader) {
		_, _ = s.repo.InsertWebhookEvent(ctx, core.WebhookEvent{
			ID:             uuid.NewString(),
			AppID:          app.ID,
			DeliveryID:     deliveryID + ":rejected:" + uuid.NewString()[:8],
			Provider:       "azure",
			EventType:      eventType,
			SignatureValid: false,
			Status:         core.WebhookRejected,
			Reason:         "invalid Azure webhook token / Basic auth",
			ReceivedAt:     time.Now().UTC(),
		})
		return WebhookDeliveryResult{Status: core.WebhookRejected, Message: "invalid webhook credentials"}, ErrUnauthorizedWebhook
	}

	if _, err := s.repo.GetWebhookEventByDeliveryID(ctx, deliveryID); err == nil {
		return WebhookDeliveryResult{
			Status:  core.WebhookDuplicate,
			Message: "duplicate delivery ignored",
		}, nil
	}

	if eventType != "git.pushed" {
		_, _ = s.repo.InsertWebhookEvent(ctx, core.WebhookEvent{
			ID:             uuid.NewString(),
			AppID:          app.ID,
			DeliveryID:     deliveryID,
			Provider:       "azure",
			EventType:      eventType,
			SignatureValid: true,
			Status:         core.WebhookIgnored,
			Reason:         "unsupported Azure event type " + eventType,
			ReceivedAt:     time.Now().UTC(),
		})
		return WebhookDeliveryResult{Status: core.WebhookIgnored, Message: "event type ignored"}, nil
	}

	const zeroSHA = "0000000000000000000000000000000000000000"
	targetRef := "refs/heads/" + app.Branch
	matchedSHA := ""
	firstBranch := ""
	deletedTarget := false

	for _, ref := range payload.Resource.RefUpdates {
		b := strings.TrimPrefix(ref.Name, "refs/heads/")
		if firstBranch == "" {
			firstBranch = b
		}
		if ref.Name == targetRef {
			if ref.NewObjectID == zeroSHA {
				deletedTarget = true
			} else {
				matchedSHA = ref.NewObjectID
			}
			break
		}
	}

	if matchedSHA == "" {
		reason := fmt.Sprintf("branch %q does not match configured branch %q", firstBranch, app.Branch)
		if deletedTarget {
			reason = "branch deletion ignored"
		}
		_, _ = s.repo.InsertWebhookEvent(ctx, core.WebhookEvent{
			ID:             uuid.NewString(),
			AppID:          app.ID,
			DeliveryID:     deliveryID,
			Provider:       "azure",
			EventType:      eventType,
			Branch:         firstBranch,
			SignatureValid: true,
			Status:         core.WebhookIgnored,
			Reason:         reason,
			ReceivedAt:     time.Now().UTC(),
		})
		return WebhookDeliveryResult{Status: core.WebhookIgnored, Message: reason, Branch: firstBranch}, nil
	}

	if !app.AutoDeploy {
		_, _ = s.repo.InsertWebhookEvent(ctx, core.WebhookEvent{
			ID:             uuid.NewString(),
			AppID:          app.ID,
			DeliveryID:     deliveryID,
			Provider:       "azure",
			EventType:      eventType,
			Branch:         app.Branch,
			CommitSHA:      matchedSHA,
			SignatureValid: true,
			Status:         core.WebhookIgnored,
			Reason:         "auto_deploy is disabled",
			ReceivedAt:     time.Now().UTC(),
		})
		return WebhookDeliveryResult{Status: core.WebhookIgnored, Message: "auto_deploy is disabled", Branch: app.Branch, CommitSHA: matchedSHA}, nil
	}

	if app.IsDraft || len(s.apps.ValidateForDeploy(app)) > 0 {
		reason := "application is a draft or has invalid configuration"
		_, _ = s.repo.InsertWebhookEvent(ctx, core.WebhookEvent{
			ID:             uuid.NewString(),
			AppID:          app.ID,
			DeliveryID:     deliveryID,
			Provider:       "azure",
			EventType:      eventType,
			Branch:         app.Branch,
			CommitSHA:      matchedSHA,
			SignatureValid: true,
			Status:         core.WebhookIgnored,
			Reason:         reason,
			ReceivedAt:     time.Now().UTC(),
		})
		return WebhookDeliveryResult{Status: core.WebhookIgnored, Message: reason, Branch: app.Branch, CommitSHA: matchedSHA}, nil
	}

	_, err = s.repo.InsertWebhookEvent(ctx, core.WebhookEvent{
		ID:             uuid.NewString(),
		AppID:          app.ID,
		DeliveryID:     deliveryID,
		Provider:       "azure",
		EventType:      eventType,
		Branch:         app.Branch,
		CommitSHA:      matchedSHA,
		SignatureValid: true,
		Status:         core.WebhookAccepted,
		Reason:         "deployment job enqueued",
		ReceivedAt:     time.Now().UTC(),
	})
	if err != nil {
		if errors.Is(err, core.ErrAlreadyExists) {
			return WebhookDeliveryResult{Status: core.WebhookDuplicate, Message: "duplicate delivery ignored"}, nil
		}
		return WebhookDeliveryResult{}, err
	}

	job, err := s.worker.Enqueue(ctx, app.ID, core.TriggerWebhook)
	if err != nil {
		return WebhookDeliveryResult{}, err
	}

	return WebhookDeliveryResult{
		Status:    core.WebhookAccepted,
		Message:   "deployment job queued",
		JobID:     job.ID,
		Branch:    app.Branch,
		CommitSHA: matchedSHA,
	}, nil
}

func (s *WebhookService) recordAudit(ctx context.Context, actor, action, resourceID string, outcome core.AuditOutcome, meta map[string]any) {
	if s.audit == nil {
		return
	}
	if actor == "" {
		actor = "api"
	}
	raw, _ := json.Marshal(meta)
	_ = s.audit.InsertAuditEvent(ctx, core.AuditEvent{
		ID:           uuid.NewString(),
		Actor:        actor,
		Action:       action,
		ResourceType: "webhook",
		ResourceID:   resourceID,
		Outcome:      outcome,
		MetadataJSON: string(raw),
		CreatedAt:    time.Now().UTC(),
	})
}
