package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/updater"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

const (
	updatePolicySettingKey = "self_update_policy"
	updateStateSettingKey  = "self_update_state"
	updateTokenSecretName  = "self_update_github_token"
	EnvUpdateToken         = "ORBIX_UPDATE_TOKEN"
)

type UpdateSettingsStore interface {
	GetSystemSetting(ctx context.Context, key string) (string, error)
	UpsertSystemSetting(ctx context.Context, key, value string, now string) error
}

type UpdateSecretStore interface {
	SetSystemSecret(ctx context.Context, actor, name, scope, plaintext string) error
	GetSystemSecret(ctx context.Context, name string) (string, error)
	DeleteSystemSecret(ctx context.Context, actor, name string) error
	HasSystemSecret(ctx context.Context, name string) bool
}

type ReleaseFetcher interface {
	FetchRelease(ctx context.Context, repo string, channel core.UpdateChannel, targetVersion, token string) (core.ReleaseInfo, error)
	DownloadVerified(ctx context.Context, rel core.ReleaseInfo, destDir, token string) (archivePath string, sha256Hex string, err error)
}

type UpdateApplier interface {
	InspectTarget() updater.InstallTarget
	BuildManualCommand(stagedDir string) string
	CleanupOldBackups()
	ApplyStaged(ctx context.Context, stagedDir string, opts updater.ApplyOptions) (updater.ApplyResult, error)
}

type UpdateConfigPatch struct {
	Repo             *string
	Mode             *core.UpdateMode
	Channel          *core.UpdateChannel
	CheckIntervalSec *int
	GitHubToken      *string
	ClearToken       bool
}

type ApplyUpdateInput struct {
	TargetVersion string
	StageOnly     bool
	Restart       bool
}

type ApplyUpdateOutcome struct {
	Status          core.UpdateStatus
	ApplyMode       core.UpdateApplyMode
	InstalledDir    string
	ReplacedFiles   []string
	ManualCommand   string
	RestartRequired bool
	RestartIssued   bool
}

type UpdateServiceConfig struct {
	Store          UpdateSettingsStore
	Secrets        UpdateSecretStore
	Audit          AuditRecorder
	Fetcher        ReleaseFetcher
	Applier        UpdateApplier
	DataDir        string
	CurrentVersion string
	Logger         *slog.Logger
	InitialDelay   time.Duration
}

type persistedUpdateState struct {
	State           core.UpdateState  `json:"state"`
	Latest          *core.ReleaseInfo `json:"latest,omitempty"`
	StagedVersion   string            `json:"staged_version,omitempty"`
	StagedDir       string            `json:"staged_dir,omitempty"`
	StagedSHA256    string            `json:"staged_sha256,omitempty"`
	StagedBinaries  []string          `json:"staged_binaries,omitempty"`
	RestartRequired bool              `json:"restart_required"`
	LastCheckedAt   *time.Time        `json:"last_checked_at,omitempty"`
	LastAppliedAt   *time.Time        `json:"last_applied_at,omitempty"`
	LastError       string            `json:"last_error,omitempty"`
}

type UpdateService struct {
	store          UpdateSettingsStore
	secrets        UpdateSecretStore
	audit          AuditRecorder
	fetcher        ReleaseFetcher
	applier        UpdateApplier
	dataDir        string
	currentVersion string
	logger         *slog.Logger
	initialDelay   time.Duration

	mu         sync.Mutex
	inFlight   bool
	state      persistedUpdateState
	loopCancel context.CancelFunc
	loopDone   chan struct{}
}

func NewUpdateService(cfg UpdateServiceConfig) *UpdateService {
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	fetcher := cfg.Fetcher
	if fetcher == nil {
		fetcher = updater.NewGitHubClient()
	}
	applier := cfg.Applier
	if applier == nil {
		applier = updater.NewApplier()
	}
	ver := strings.TrimSpace(cfg.CurrentVersion)
	if ver == "" {
		ver = core.Version
	}
	delay := cfg.InitialDelay
	if delay == 0 {
		delay = 15 * time.Second
	}

	s := &UpdateService{
		store:          cfg.Store,
		secrets:        cfg.Secrets,
		audit:          cfg.Audit,
		fetcher:        fetcher,
		applier:        applier,
		dataDir:        cfg.DataDir,
		currentVersion: ver,
		logger:         logger,
		initialDelay:   delay,
		state: persistedUpdateState{
			State: core.UpdateStateIdle,
		},
	}
	s.loadPersistedState(context.Background())
	return s
}

// Start launches the background periodic update checker and cleans up obsolete Windows backups.
func (s *UpdateService) Start(parentCtx context.Context) {
	s.applier.CleanupOldBackups()

	s.mu.Lock()
	if s.loopCancel != nil {
		s.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(parentCtx)
	done := make(chan struct{})
	s.loopCancel = cancel
	s.loopDone = done
	s.mu.Unlock()

	go s.runBackgroundLoop(ctx, done)
}

// Stop gracefully terminates the background periodic update checker.
func (s *UpdateService) Stop() {
	s.mu.Lock()
	cancel := s.loopCancel
	done := s.loopDone
	s.loopCancel = nil
	s.loopDone = nil
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}

func (s *UpdateService) runBackgroundLoop(ctx context.Context, done chan struct{}) {
	defer close(done)

	timer := time.NewTimer(s.initialDelay)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			policy := s.loadPolicy(ctx)
			if policy.Mode != core.UpdateModeDisabled {
				s.runScheduledTick(ctx, policy)
			}
			interval := time.Duration(policy.CheckIntervalSec) * time.Second
			if interval < time.Duration(core.MinUpdateCheckIntervalSec)*time.Second {
				interval = time.Duration(core.DefaultUpdateCheckIntervalSec) * time.Second
			}
			timer.Reset(interval)
		}
	}
}

func (s *UpdateService) runScheduledTick(ctx context.Context, policy core.UpdatePolicy) {
	checkCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	status, err := s.Check(checkCtx, "scheduler")
	cancel()
	if err != nil {
		s.logger.Warn("scheduled update check failed", slog.String("repo", policy.Repo), slog.String("error", err.Error()))
		return
	}
	if !status.UpdateAvailable || policy.Mode != core.UpdateModeAuto || status.Latest == nil {
		return
	}
	// If already staged for this exact version in protected mode, avoid re-downloading on every tick.
	if !status.CanSelfApply && status.StagedVersion == status.Latest.Version && status.StagedDir != "" {
		return
	}

	applyCtx, applyCancel := context.WithTimeout(ctx, 10*time.Minute)
	defer applyCancel()
	if _, err := s.Apply(applyCtx, "scheduler", ApplyUpdateInput{
		TargetVersion: status.Latest.Version,
		StageOnly:     !status.CanSelfApply,
		Restart:       status.CanSelfApply,
	}); err != nil {
		s.logger.Warn("scheduled auto-update failed", slog.String("target_version", status.Latest.Version), slog.String("error", err.Error()))
	}
}

// Status returns the current cached update status without performing network requests.
func (s *UpdateService) Status(ctx context.Context) core.UpdateStatus {
	policy := s.loadPolicy(ctx)
	tokenConfigured := s.isTokenConfigured(ctx)

	s.mu.Lock()
	st := s.state
	s.mu.Unlock()

	return s.composeStatus(policy, tokenConfigured, st)
}

// UpdateConfig validates and persists the self-update policy and optional encrypted GitHub token.
func (s *UpdateService) UpdateConfig(ctx context.Context, actor string, patch UpdateConfigPatch) (core.UpdateStatus, error) {
	policy := s.loadPolicy(ctx)
	if patch.Repo != nil {
		policy.Repo = strings.TrimSpace(*patch.Repo)
	}
	if patch.Mode != nil {
		policy.Mode = *patch.Mode
	}
	if patch.Channel != nil {
		policy.Channel = *patch.Channel
	}
	if patch.CheckIntervalSec != nil {
		policy.CheckIntervalSec = *patch.CheckIntervalSec
	}
	policy.ApplyDefaults()
	if err := policy.Validate(); err != nil {
		return core.UpdateStatus{}, err
	}

	if err := s.savePolicy(ctx, policy); err != nil {
		return core.UpdateStatus{}, fmt.Errorf("persist update policy: %w", err)
	}

	if patch.ClearToken {
		if s.secrets != nil {
			if err := s.secrets.DeleteSystemSecret(ctx, actor, updateTokenSecretName); err != nil && !errors.Is(err, core.ErrNotFound) {
				return core.UpdateStatus{}, fmt.Errorf("clear update github token: %w", err)
			}
		}
	} else if patch.GitHubToken != nil && strings.TrimSpace(*patch.GitHubToken) != "" {
		if s.secrets == nil {
			return core.UpdateStatus{}, errors.New("secret storage unavailable for update github token")
		}
		if err := s.secrets.SetSystemSecret(ctx, actor, updateTokenSecretName, "self_update", strings.TrimSpace(*patch.GitHubToken)); err != nil {
			return core.UpdateStatus{}, fmt.Errorf("store update github token: %w", err)
		}
	}

	s.recordAudit(ctx, actor, "system.update.policy_updated", policy.Repo, core.AuditSuccess, map[string]any{
		"repo":               policy.Repo,
		"mode":               policy.Mode,
		"channel":            policy.Channel,
		"check_interval_sec": policy.CheckIntervalSec,
		"token_updated":      patch.GitHubToken != nil && strings.TrimSpace(*patch.GitHubToken) != "",
		"token_cleared":      patch.ClearToken,
	})
	return s.Status(ctx), nil
}

// Check queries GitHub Releases for the configured repository/channel and updates cached status.
func (s *UpdateService) Check(ctx context.Context, actor string) (core.UpdateStatus, error) {
	if err := s.acquireOp(); err != nil {
		return core.UpdateStatus{}, err
	}
	defer s.releaseOp()

	policy := s.loadPolicy(ctx)
	token := s.resolveToken(ctx)

	s.mu.Lock()
	s.state.State = core.UpdateStateChecking
	s.state.LastError = ""
	s.mu.Unlock()

	rel, err := s.fetcher.FetchRelease(ctx, policy.Repo, policy.Channel, "", token)
	now := time.Now().UTC()
	if err != nil {
		if errors.Is(err, core.ErrNoReleasesPublished) {
			s.mu.Lock()
			s.state.Latest = nil
			s.state.State = core.UpdateStateUpToDate
			s.state.LastCheckedAt = &now
			s.state.LastError = ""
			st := s.state
			s.mu.Unlock()
			s.persistState(ctx, st)
			s.recordAudit(ctx, actor, "system.update.check", policy.Repo, core.AuditSuccess, map[string]any{
				"current_version":  s.currentVersion,
				"update_available": false,
				"no_releases":      true,
			})
			return s.composeStatus(policy, s.isTokenConfigured(ctx), st), nil
		}
		s.mu.Lock()
		s.state.State = core.UpdateStateError
		s.state.LastCheckedAt = &now
		s.state.LastError = err.Error()
		st := s.state
		s.mu.Unlock()
		s.persistState(ctx, st)
		s.recordAudit(ctx, actor, "system.update.check", policy.Repo, core.AuditFailure, map[string]any{"error": err.Error()})
		return s.composeStatus(policy, s.isTokenConfigured(ctx), st), err
	}

	newer, cmpErr := core.IsNewerVersion(s.currentVersion, rel.Version)
	if cmpErr != nil {
		newer = rel.Version != strings.TrimPrefix(s.currentVersion, "v")
	}

	s.mu.Lock()
	s.state.Latest = &rel
	s.state.LastCheckedAt = &now
	s.state.LastError = ""
	if newer {
		if s.state.StagedVersion == rel.Version && s.state.StagedDir != "" {
			if _, serr := os.Stat(filepath.Join(s.state.StagedDir, "manifest.json")); serr == nil {
				s.state.State = core.UpdateStateStaged
			} else {
				s.state.State = core.UpdateStateAvailable
			}
		} else {
			s.state.State = core.UpdateStateAvailable
		}
	} else {
		s.state.State = core.UpdateStateUpToDate
	}
	st := s.state
	s.mu.Unlock()

	s.persistState(ctx, st)
	s.recordAudit(ctx, actor, "system.update.check", policy.Repo, core.AuditSuccess, map[string]any{
		"current_version":  s.currentVersion,
		"latest_version":   rel.Version,
		"update_available": newer,
	})

	return s.composeStatus(policy, s.isTokenConfigured(ctx), st), nil
}

// Apply downloads, SHA-256 verifies, stages, and applies (or prepares manual command for) an update.
func (s *UpdateService) Apply(ctx context.Context, actor string, in ApplyUpdateInput) (ApplyUpdateOutcome, error) {
	if err := s.acquireOp(); err != nil {
		return ApplyUpdateOutcome{}, err
	}
	defer s.releaseOp()

	policy := s.loadPolicy(ctx)
	token := s.resolveToken(ctx)

	s.mu.Lock()
	s.state.State = core.UpdateStateDownloading
	s.state.LastError = ""
	s.mu.Unlock()

	rel, err := s.fetcher.FetchRelease(ctx, policy.Repo, policy.Channel, in.TargetVersion, token)
	if err != nil {
		return s.failApply(ctx, actor, policy, err)
	}

	if strings.TrimSpace(in.TargetVersion) == "" {
		newer, cmpErr := core.IsNewerVersion(s.currentVersion, rel.Version)
		if cmpErr == nil && !newer {
			now := time.Now().UTC()
			s.mu.Lock()
			s.state.Latest = &rel
			s.state.LastCheckedAt = &now
			s.state.State = core.UpdateStateUpToDate
			s.state.LastError = ""
			st := s.state
			s.mu.Unlock()
			s.persistState(ctx, st)
			return ApplyUpdateOutcome{
				Status: s.composeStatus(policy, s.isTokenConfigured(ctx), st),
			}, nil
		}
	}

	updatesDir := filepath.Join(s.dataDir, "updates")
	downloadsDir := filepath.Join(updatesDir, "downloads")

	s.mu.Lock()
	s.state.Latest = &rel
	s.state.State = core.UpdateStateVerifying
	s.mu.Unlock()

	archivePath, actualSHA, err := s.fetcher.DownloadVerified(ctx, rel, downloadsDir, token)
	if err != nil {
		return s.failApply(ctx, actor, policy, err)
	}
	defer os.Remove(archivePath)

	stagedDir, manifest, err := updater.StageVerifiedArchive(archivePath, updatesDir, rel.Version, actualSHA)
	if err != nil {
		return s.failApply(ctx, actor, policy, err)
	}

	now := time.Now().UTC()
	s.mu.Lock()
	s.state.StagedVersion = manifest.Version
	s.state.StagedDir = stagedDir
	s.state.StagedSHA256 = manifest.SHA256
	s.state.StagedBinaries = manifest.Binaries
	s.state.LastCheckedAt = &now
	s.state.State = core.UpdateStateStaged
	st := s.state
	s.mu.Unlock()
	s.persistState(ctx, st)

	if in.StageOnly {
		manualCmd := s.applier.BuildManualCommand(stagedDir)
		s.recordAudit(ctx, actor, "system.update.staged", manifest.Version, core.AuditSuccess, map[string]any{
			"staged_dir": stagedDir,
			"sha256":     manifest.SHA256,
		})
		return ApplyUpdateOutcome{
			Status:        s.composeStatus(policy, s.isTokenConfigured(ctx), st),
			ApplyMode:     core.UpdateApplyStagedManual,
			ManualCommand: manualCmd,
		}, nil
	}

	s.mu.Lock()
	s.state.State = core.UpdateStateApplying
	s.mu.Unlock()

	applyRes, err := s.applier.ApplyStaged(ctx, stagedDir, updater.ApplyOptions{
		Restart: in.Restart,
	})
	if err != nil {
		return s.failApply(ctx, actor, policy, err)
	}

	appliedAt := time.Now().UTC()
	s.mu.Lock()
	s.state.LastError = ""
	if applyRes.ApplyMode == core.UpdateApplyStagedManual {
		s.state.State = core.UpdateStateStaged
		s.state.RestartRequired = true
	} else {
		s.state.State = core.UpdateStateRestartRequired
		s.state.RestartRequired = true
		s.state.LastAppliedAt = &appliedAt
	}
	st = s.state
	s.mu.Unlock()
	s.persistState(ctx, st)

	s.recordAudit(ctx, actor, "system.update.apply", manifest.Version, core.AuditSuccess, map[string]any{
		"apply_mode":     applyRes.ApplyMode,
		"installed_dir":  applyRes.InstalledDir,
		"replaced_files": applyRes.ReplacedFiles,
		"restart_issued": applyRes.RestartIssued,
		"sha256":         manifest.SHA256,
	})

	return ApplyUpdateOutcome{
		Status:          s.composeStatus(policy, s.isTokenConfigured(ctx), st),
		ApplyMode:       applyRes.ApplyMode,
		InstalledDir:    applyRes.InstalledDir,
		ReplacedFiles:   applyRes.ReplacedFiles,
		ManualCommand:   applyRes.ManualCommand,
		RestartRequired: applyRes.RestartRequired,
		RestartIssued:   applyRes.RestartIssued,
	}, nil
}

func (s *UpdateService) failApply(ctx context.Context, actor string, policy core.UpdatePolicy, err error) (ApplyUpdateOutcome, error) {
	now := time.Now().UTC()
	s.mu.Lock()
	s.state.State = core.UpdateStateError
	s.state.LastCheckedAt = &now
	s.state.LastError = err.Error()
	st := s.state
	s.mu.Unlock()
	s.persistState(ctx, st)
	s.recordAudit(ctx, actor, "system.update.apply", policy.Repo, core.AuditFailure, map[string]any{"error": err.Error()})
	return ApplyUpdateOutcome{
		Status: s.composeStatus(policy, s.isTokenConfigured(ctx), st),
	}, err
}

func (s *UpdateService) acquireOp() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.inFlight {
		return fmt.Errorf("%w: another update operation is already in progress", core.ErrConflict)
	}
	s.inFlight = true
	return nil
}

func (s *UpdateService) releaseOp() {
	s.mu.Lock()
	s.inFlight = false
	s.mu.Unlock()
}

func (s *UpdateService) composeStatus(policy core.UpdatePolicy, tokenConfigured bool, st persistedUpdateState) core.UpdateStatus {
	build := core.CurrentBuildInfo()
	build.Version = s.currentVersion
	target := s.applier.InspectTarget()

	updateAvailable := false
	if st.Latest != nil {
		if newer, err := core.IsNewerVersion(s.currentVersion, st.Latest.Version); err == nil {
			updateAvailable = newer
		}
	}

	// If the running daemon is already on or above the staged version, clear stale restart_required.
	restartRequired := st.RestartRequired
	state := st.State
	if st.StagedVersion != "" {
		if cmp, err := core.CompareSemVer(s.currentVersion, st.StagedVersion); err == nil && cmp >= 0 {
			restartRequired = false
			if state == core.UpdateStateRestartRequired || state == core.UpdateStateStaged {
				state = core.UpdateStateUpToDate
			}
		}
	}

	manualCmd := ""
	if !target.CanSelfApply && st.StagedDir != "" {
		manualCmd = s.applier.BuildManualCommand(st.StagedDir)
	}

	return core.UpdateStatus{
		CurrentVersion:  s.currentVersion,
		Commit:          build.Commit,
		OS:              build.OS,
		Arch:            build.Arch,
		InstallDir:      target.InstallDir,
		Policy:          policy,
		TokenConfigured: tokenConfigured,
		State:           state,
		UpdateAvailable: updateAvailable,
		Latest:          st.Latest,
		StagedVersion:   st.StagedVersion,
		StagedDir:       st.StagedDir,
		StagedSHA256:    st.StagedSHA256,
		StagedBinaries:  st.StagedBinaries,
		ApplyMode:       target.ApplyMode,
		CanSelfApply:    target.CanSelfApply,
		ManualCommand:   manualCmd,
		RestartRequired: restartRequired,
		LastCheckedAt:   st.LastCheckedAt,
		LastAppliedAt:   st.LastAppliedAt,
		LastError:       st.LastError,
	}
}

func (s *UpdateService) loadPolicy(ctx context.Context) core.UpdatePolicy {
	policy := core.DefaultUpdatePolicy()
	if s.store == nil {
		return policy
	}
	raw, err := s.store.GetSystemSetting(ctx, updatePolicySettingKey)
	if err != nil || strings.TrimSpace(raw) == "" {
		return policy
	}
	if err := json.Unmarshal([]byte(raw), &policy); err != nil {
		return core.DefaultUpdatePolicy()
	}
	policy.ApplyDefaults()
	if err := policy.Validate(); err != nil {
		return core.DefaultUpdatePolicy()
	}
	return policy
}

func (s *UpdateService) savePolicy(ctx context.Context, policy core.UpdatePolicy) error {
	if s.store == nil {
		return nil
	}
	raw, err := json.Marshal(policy)
	if err != nil {
		return err
	}
	return s.store.UpsertSystemSetting(ctx, updatePolicySettingKey, string(raw), time.Now().UTC().Format(time.RFC3339Nano))
}

func (s *UpdateService) loadPersistedState(ctx context.Context) {
	if s.store == nil {
		return
	}
	raw, err := s.store.GetSystemSetting(ctx, updateStateSettingKey)
	if err != nil || strings.TrimSpace(raw) == "" {
		return
	}
	var st persistedUpdateState
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		return
	}
	if st.State == core.UpdateStateChecking || st.State == core.UpdateStateDownloading || st.State == core.UpdateStateVerifying || st.State == core.UpdateStateApplying {
		st.State = core.UpdateStateIdle
	}
	s.mu.Lock()
	s.state = st
	s.mu.Unlock()
}

func (s *UpdateService) persistState(ctx context.Context, st persistedUpdateState) {
	if s.store == nil {
		return
	}
	raw, err := json.Marshal(st)
	if err != nil {
		return
	}
	_ = s.store.UpsertSystemSetting(ctx, updateStateSettingKey, string(raw), time.Now().UTC().Format(time.RFC3339Nano))
}

func (s *UpdateService) resolveToken(ctx context.Context) string {
	if envTok := strings.TrimSpace(os.Getenv(EnvUpdateToken)); envTok != "" {
		return envTok
	}
	if s.secrets != nil {
		if tok, err := s.secrets.GetSystemSecret(ctx, updateTokenSecretName); err == nil && strings.TrimSpace(tok) != "" {
			return strings.TrimSpace(tok)
		}
	}
	return ""
}

func (s *UpdateService) isTokenConfigured(ctx context.Context) bool {
	if strings.TrimSpace(os.Getenv(EnvUpdateToken)) != "" {
		return true
	}
	if s.secrets != nil {
		return s.secrets.HasSystemSecret(ctx, updateTokenSecretName)
	}
	return false
}

func (s *UpdateService) recordAudit(ctx context.Context, actor, action, resourceID string, outcome core.AuditOutcome, meta map[string]any) {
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
		ResourceType: "system_update",
		ResourceID:   resourceID,
		Outcome:      outcome,
		MetadataJSON: string(raw),
		CreatedAt:    time.Now().UTC(),
	})
}
