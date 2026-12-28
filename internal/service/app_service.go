package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"

	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

// AppRepository defines the persistence contract required by ApplicationService.
type AppRepository interface {
	CreateApplication(ctx context.Context, app core.Application) (core.Application, error)
	GetApplicationByID(ctx context.Context, id string) (core.Application, error)
	GetApplicationByName(ctx context.Context, name string) (core.Application, error)
	ListApplications(ctx context.Context) ([]core.Application, error)
	UpdateApplication(ctx context.Context, app core.Application) (core.Application, error)
	DeleteApplication(ctx context.Context, id string) error
}

// AuditRecorder records security-relevant administrative actions.
type AuditRecorder interface {
	InsertAuditEvent(ctx context.Context, ev core.AuditEvent) error
}

type ApplicationService struct {
	repo     AppRepository
	audit    AuditRecorder
	logger   *slog.Logger
	notifier AgentAccessNotifier
}

func NewApplicationService(repo AppRepository, audit AuditRecorder, logger *slog.Logger) *ApplicationService {
	if logger == nil {
		logger = slog.Default()
	}
	return &ApplicationService{
		repo:   repo,
		audit:  audit,
		logger: logger,
	}
}

// ValidateForDeploy evaluates all domain and host-level prerequisites required before deploying an application.
func (s *ApplicationService) ValidateForDeploy(app core.Application) []core.ValidationIssue {
	issues := app.ValidationIssues()
	if app.IsLocalSource() && app.LocalPath != "" && filepath.IsAbs(app.LocalPath) {
		if err := validateHostLocalDir(app.LocalPath); err != nil {
			if ve, ok := err.(core.ValidationError); ok {
				issues = append(issues, core.ValidationIssue{Field: ve.Field, Message: ve.Message})
			} else {
				issues = append(issues, core.ValidationIssue{Field: "local_path", Message: err.Error()})
			}
		}
	}
	return issues
}

func (s *ApplicationService) Create(ctx context.Context, actor string, app core.Application) (core.Application, error) {
	now := time.Now().UTC()
	app.AgentLogAccess = false
	app.ID = uuid.NewString()
	app.CreatedAt = now
	app.UpdatedAt = now
	app.ApplyDefaults()

	if app.IsDraft {
		app.DesiredState = core.DesiredStateStopped
		if err := app.ValidateDraft(); err != nil {
			return core.Application{}, err
		}
	} else {
		if err := app.Validate(); err != nil {
			return core.Application{}, err
		}
		if app.IsLocalSource() {
			if err := validateHostLocalDir(app.LocalPath); err != nil {
				return core.Application{}, err
			}
		}
	}

	created, err := s.repo.CreateApplication(ctx, app)
	if err != nil {
		s.recordAudit(ctx, actor, "application.create", "application", app.Name, core.AuditFailure, map[string]any{"error": err.Error()})
		return core.Application{}, err
	}

	auditMeta := map[string]any{
		"name":        created.Name,
		"source_type": created.SourceType,
		"runtime":     created.RuntimeType,
		"is_draft":    created.IsDraft,
	}
	if created.IsLocalSource() {
		auditMeta["local_path"] = created.LocalPath
	} else {
		auditMeta["branch"] = created.Branch
	}
	s.recordAudit(ctx, actor, "application.create", "application", created.ID, core.AuditSuccess, auditMeta)
	return created, nil
}

// Get resolves an application by UUID or unique name.
func (s *ApplicationService) Get(ctx context.Context, idOrName string) (core.Application, error) {
	app, err := s.repo.GetApplicationByID(ctx, idOrName)
	if err == nil {
		return app, nil
	}
	if !errors.Is(err, core.ErrNotFound) {
		return core.Application{}, err
	}
	return s.repo.GetApplicationByName(ctx, idOrName)
}

func (s *ApplicationService) List(ctx context.Context) ([]core.Application, error) {
	return s.repo.ListApplications(ctx)
}

type ApplicationPatch struct {
	Description    *string
	SourceType     *core.SourceType
	LocalPath      *string
	RepoURL        *string
	Branch         *string
	RuntimeType    *core.RuntimeType
	RuntimeVersion *string
	WorkingDir     *string
	InstallCmd     *string
	BuildCmd       *string
	StartCmd       *string
	DeployStrategy *core.DeployStrategy
	DesiredPort    *int
	HealthCheck    *core.HealthCheckConfig
	RestartPolicy  *core.RestartPolicy
	AutoDeploy     *bool
	KeepReleases   *int
	IsDraft        *bool
}

func (s *ApplicationService) Update(ctx context.Context, actor, idOrName string, patch ApplicationPatch) (core.Application, error) {
	existing, err := s.Get(ctx, idOrName)
	if err != nil {
		return core.Application{}, err
	}

	if patch.Description != nil {
		existing.Description = *patch.Description
	}
	if patch.SourceType != nil {
		existing.SourceType = *patch.SourceType
		if *patch.SourceType == core.SourceLocal {
			existing.RepoURL = ""
			existing.Branch = ""
			existing.AutoDeploy = false
		} else if *patch.SourceType == core.SourceGit {
			existing.LocalPath = ""
		}
	}
	if patch.LocalPath != nil {
		existing.LocalPath = *patch.LocalPath
	}
	if patch.RepoURL != nil {
		existing.RepoURL = *patch.RepoURL
	}
	if patch.Branch != nil {
		existing.Branch = *patch.Branch
	}
	if patch.RuntimeType != nil {
		existing.RuntimeType = *patch.RuntimeType
	}
	if patch.RuntimeVersion != nil {
		existing.RuntimeVersion = *patch.RuntimeVersion
	}
	if patch.WorkingDir != nil {
		existing.WorkingDir = *patch.WorkingDir
	}
	if patch.InstallCmd != nil {
		existing.InstallCmd = *patch.InstallCmd
	}
	if patch.BuildCmd != nil {
		existing.BuildCmd = *patch.BuildCmd
	}
	if patch.StartCmd != nil {
		existing.StartCmd = *patch.StartCmd
	}
	if patch.DeployStrategy != nil {
		existing.DeployStrategy = *patch.DeployStrategy
	}
	if patch.DesiredPort != nil {
		existing.DesiredPort = *patch.DesiredPort
	}
	if patch.HealthCheck != nil {
		existing.HealthCheck = *patch.HealthCheck
	}
	if patch.RestartPolicy != nil {
		existing.RestartPolicy = *patch.RestartPolicy
	}
	if patch.AutoDeploy != nil {
		existing.AutoDeploy = *patch.AutoDeploy
	}
	if patch.KeepReleases != nil {
		existing.KeepReleases = *patch.KeepReleases
	}
	if patch.IsDraft != nil {
		if *patch.IsDraft && existing.ActiveDeploymentID != "" {
			return core.Application{}, core.NewValidationError("is_draft", "cannot mark an already deployed application as draft")
		}
		existing.IsDraft = *patch.IsDraft
	}

	existing.ApplyDefaults()
	if existing.IsDraft {
		existing.DesiredState = core.DesiredStateStopped
		if err := existing.ValidateDraft(); err != nil {
			return core.Application{}, err
		}
	} else {
		if err := existing.Validate(); err != nil {
			return core.Application{}, err
		}
		if existing.IsLocalSource() {
			if err := validateHostLocalDir(existing.LocalPath); err != nil {
				return core.Application{}, err
			}
		}
	}
	existing.UpdatedAt = time.Now().UTC()

	updated, err := s.repo.UpdateApplication(ctx, existing)
	if err != nil {
		s.recordAudit(ctx, actor, "application.update", "application", existing.ID, core.AuditFailure, map[string]any{"error": err.Error()})
		return core.Application{}, err
	}

	s.recordAudit(ctx, actor, "application.update", "application", updated.ID, core.AuditSuccess, map[string]any{"name": updated.Name, "is_draft": updated.IsDraft})
	return updated, nil
}

func (s *ApplicationService) Delete(ctx context.Context, actor, idOrName string) error {
	existing, err := s.Get(ctx, idOrName)
	if err != nil {
		return err
	}
	if err := s.repo.DeleteApplication(ctx, existing.ID); err != nil {
		s.recordAudit(ctx, actor, "application.delete", "application", existing.ID, core.AuditFailure, map[string]any{"error": err.Error()})
		return err
	}
	if s.notifier != nil {
		s.notifier.AgentLogAccessDisabled(existing.ID)
	}
	s.recordAudit(ctx, actor, "application.delete", "application", existing.ID, core.AuditSuccess, map[string]any{"name": existing.Name})
	return nil
}

func validateHostLocalDir(localPath string) error {
	info, err := os.Stat(localPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return core.NewValidationError("local_path", fmt.Sprintf("directory does not exist on host: %s", localPath))
		}
		return core.NewValidationError("local_path", fmt.Sprintf("cannot access directory %s: %v", localPath, err))
	}
	if !info.IsDir() {
		return core.NewValidationError("local_path", fmt.Sprintf("path is not a directory: %s", localPath))
	}
	return nil
}

func (s *ApplicationService) recordAudit(ctx context.Context, actor, action, resourceType, resourceID string, outcome core.AuditOutcome, meta map[string]any) {
	if s.audit == nil {
		return
	}
	if actor == "" {
		actor = "api"
	}
	raw, _ := json.Marshal(meta)
	if err := s.audit.InsertAuditEvent(ctx, core.AuditEvent{
		ID:           uuid.NewString(),
		Actor:        actor,
		Action:       action,
		ResourceType: resourceType,
		ResourceID:   resourceID,
		Outcome:      outcome,
		MetadataJSON: string(raw),
		CreatedAt:    time.Now().UTC(),
	}); err != nil {
		s.logger.Warn("failed to record audit event", slog.String("action", action), slog.String("error", fmt.Sprint(err)))
	}
}

// SetAgentAccessNotifier wires immediate cancellation of withdrawn agent access.
func (s *ApplicationService) SetAgentAccessNotifier(n AgentAccessNotifier) { s.notifier = n }

func (s *ApplicationService) SetAgentLogAccess(ctx context.Context, actor, idOrName string, enabled bool) (core.Application, error) {
	app, err := s.Get(ctx, idOrName)
	if err != nil {
		return core.Application{}, err
	}
	repo, ok := s.repo.(interface {
		SetAgentLogAccess(context.Context, string, bool) (core.Application, error)
	})
	if !ok {
		return core.Application{}, fmt.Errorf("agent log access storage unavailable")
	}
	updated, err := repo.SetAgentLogAccess(ctx, app.ID, enabled)
	if err != nil {
		return core.Application{}, err
	}
	// Before the audit, which may wait for the database: open reads must end at once.
	if !enabled && s.notifier != nil {
		s.notifier.AgentLogAccessDisabled(app.ID)
	}
	action := core.AuditActionAgentLogAccessEnable
	if !enabled {
		action = core.AuditActionAgentLogAccessDisable
	}
	s.recordAudit(ctx, actor, action, "application", app.ID, core.AuditSuccess, map[string]any{"enabled": enabled})
	return updated, nil
}

// RecordAgentDisconnect records an administrative disconnect without credential data.
func (s *ApplicationService) RecordAgentDisconnect(ctx context.Context, actor, id string) {
	s.recordAudit(ctx, actor, core.AuditActionAgentDisconnect, "agent_session", id, core.AuditSuccess, nil)
}
