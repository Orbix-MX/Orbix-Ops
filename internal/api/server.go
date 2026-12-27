package api

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/logs"
	rt "github.com/orbix-deploy/orbix-deploy/internal/adapter/runtime"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
	"github.com/orbix-deploy/orbix-deploy/internal/service"
	"github.com/orbix-deploy/orbix-deploy/pkg/contracts"
)

const maxRequestBodyBytes = 1 << 20 // 1 MiB

type AdminServerDeps struct {
	AgentTokens   *service.AgentTokenService
	AgentSessions service.AgentSessionManager
	AdminToken    string
	Apps          *service.ApplicationService
	System        *service.SystemService
	Env           *service.EnvService
	Deploy        *service.DeploymentService
	Network       *service.NetworkService
	Webhooks      *service.WebhookService
	Updates       *service.UpdateService
	Runtimes      *rt.Registry
	Logs          *logs.Manager
	Logger        *slog.Logger
}

type AdminServer struct {
	agentTokens   *service.AgentTokenService
	agentSessions service.AgentSessionManager
	router        *chi.Mux
	apps          *service.ApplicationService
	system        *service.SystemService
	env           *service.EnvService
	deploy        *service.DeploymentService
	network       *service.NetworkService
	webhooks      *service.WebhookService
	updates       *service.UpdateService
	runtimes      *rt.Registry
	logs          *logs.Manager
	logger        *slog.Logger
}

func NewAdminServer(deps AdminServerDeps) *AdminServer {
	logger := deps.Logger
	if logger == nil {
		logger = slog.Default()
	}
	s := &AdminServer{
		agentTokens:   deps.AgentTokens,
		agentSessions: deps.AgentSessions,
		router:        chi.NewRouter(),
		apps:          deps.Apps,
		system:        deps.System,
		env:           deps.Env,
		deploy:        deps.Deploy,
		network:       deps.Network,
		webhooks:      deps.Webhooks,
		updates:       deps.Updates,
		runtimes:      deps.Runtimes,
		logs:          deps.Logs,
		logger:        logger,
	}

	r := s.router
	r.Use(middleware.RequestID)
	r.Use(middleware.Recoverer)
	r.Use(s.requestLogger)
	r.Use(loopbackHostGuard)

	r.Route("/api/v1", func(r chi.Router) {
		r.Use(bearerAuthGuard(deps.AdminToken))
		s.registerV1Routes(r)
	})

	return s
}

func (s *AdminServer) registerV1Routes(r chi.Router) {
	r.Get("/agent-tokens", s.handleListAgentTokens)
	r.Post("/agent-tokens", s.handleCreateAgentToken)
	r.Delete("/agent-tokens/{id}", s.handleRevokeAgentToken)
	r.Get("/agent-sessions", s.handleListAgentSessions)
	r.Delete("/agent-sessions/{id}", s.handleDisconnectAgentSession)
	r.Get("/system/health", s.handleSystemHealth)
	r.Get("/system/info", s.handleSystemInfo)
	r.Post("/system/backup", s.handleSystemBackup)
	r.Route("/system/update", func(r chi.Router) {
		r.Get("/", s.handleUpdateStatus)
		r.Post("/check", s.handleUpdateCheck)
		r.Put("/config", s.handleUpdateConfig)
		r.Post("/apply", s.handleUpdateApply)
	})

	r.Route("/apps", func(r chi.Router) {
		r.Get("/", s.handleListApps)
		r.Post("/", s.handleCreateApp)
		r.Put("/{idOrName}/agent-log-access", s.handleSetAgentLogAccess)
		r.Get("/{idOrName}", s.handleGetApp)
		r.Patch("/{idOrName}", s.handleUpdateApp)
		r.Delete("/{idOrName}", s.handleDeleteApp)

		// Phase 2: Env/Secrets, Deploy, Process Lifecycle, Logs (JSON + SSE), Metrics
		r.Get("/{idOrName}/env", s.handleListEnv)
		r.Put("/{idOrName}/env", s.handleSetEnv)
		r.Delete("/{idOrName}/env/{key}", s.handleDeleteEnv)
		r.Get("/{idOrName}/git-token", s.handleGetAppGitToken)
		r.Put("/{idOrName}/git-token", s.handleSetAppGitToken)
		r.Delete("/{idOrName}/git-token", s.handleDeleteAppGitToken)

		r.Post("/{idOrName}/deploy", s.handleDeployApp)
		r.Post("/{idOrName}/rollback", s.handleRollbackApp)
		r.Get("/{idOrName}/deployments", s.handleListDeployments)
		r.Post("/{idOrName}/start", s.handleStartApp)
		r.Post("/{idOrName}/stop", s.handleStopApp)
		r.Post("/{idOrName}/restart", s.handleRestartApp)
		r.Get("/{idOrName}/metrics", s.handleAppMetrics)
		r.Get("/{idOrName}/logs", s.handleAppLogs)
		r.Post("/{idOrName}/webhook", s.handleConfigureWebhook)
		r.Get("/{idOrName}/webhook", s.handleWebhookStatus)
		r.Put("/{idOrName}/webhook/paths", s.handleSetWebhookWatchPaths)
	})

	r.Get("/deployments/{deploymentID}", s.handleGetDeployment)
	r.Post("/deployments/{deploymentID}/cancel", s.handleCancelDeployment)

	// Phase 3: Domains, Cloudflare Tunnel & GoDaddy / Direct HTTPS
	r.Route("/domains", func(r chi.Router) {
		r.Get("/", s.handleListDomains)
		r.Post("/", s.handleAddDomain)
		r.Delete("/{hostname}", s.handleRemoveDomain)
	})
	r.Route("/tunnel", func(r chi.Router) {
		r.Post("/setup", s.handleTunnelSetup)
		r.Get("/status", s.handleTunnelStatus)
	})
	r.Get("/proxy/status", s.handleProxyStatus)
	r.Post("/proxy/nginx/setup", s.handleNginxSetup)
	r.Route("/dns/godaddy", func(r chi.Router) {
		r.Post("/setup", s.handleGoDaddySetup)
		r.Get("/status", s.handleGoDaddyStatus)
	})

	// Phase 5: Runtimes inspection
	r.Get("/runtimes", s.handleListRuntimes)
	r.Get("/runtimes/{runtimeType}", s.handleInspectRuntime)
}

func (s *AdminServer) Handler() http.Handler {
	return s.router
}

func (s *AdminServer) requestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		s.logger.Info("admin api request",
			slog.String("method", r.Method),
			slog.String("path", r.URL.Path),
			slog.Int("status", ww.Status()),
			slog.Duration("duration", time.Since(start)),
			slog.String("request_id", middleware.GetReqID(r.Context())),
		)
	})
}

func (s *AdminServer) handleSystemHealth(w http.ResponseWriter, r *http.Request) {
	h := s.system.Health(r.Context())
	status := http.StatusOK
	if !h.DBOK {
		status = http.StatusServiceUnavailable
	}
	writeJSON(w, status, contracts.HealthResponse{
		Status:    h.Status,
		Version:   h.Version,
		DBOK:      h.DBOK,
		UptimeSec: h.UptimeSec,
		Timestamp: h.Timestamp,
	})
}

func (s *AdminServer) handleSystemInfo(w http.ResponseWriter, r *http.Request) {
	info, err := s.system.Info(r.Context())
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	gpus := make([]contracts.GPUInfoDTO, 0, len(info.GPUs))
	for _, g := range info.GPUs {
		gpus = append(gpus, contracts.GPUInfoDTO{
			Index:          g.Index,
			Name:           g.Name,
			UtilizationPct: g.UtilizationPct,
			MemoryUsedMB:   g.MemoryUsedMB,
			MemoryTotalMB:  g.MemoryTotalMB,
			TemperatureC:   g.TemperatureC,
		})
	}
	writeJSON(w, http.StatusOK, contracts.SystemInfoResponse{
		Version:           info.Build.Version,
		Commit:            info.Build.Commit,
		BuildDate:         info.Build.BuildDate,
		GoVersion:         info.Build.GoVersion,
		OS:                info.Build.OS,
		Arch:              info.Build.Arch,
		Hostname:          info.Hostname,
		DataDir:           info.DataDir,
		AdminAddr:         info.AdminAddr,
		UptimeSec:         info.UptimeSec,
		ApplicationCount:  info.ApplicationCount,
		CPUCores:          info.CPUCores,
		MemoryTotalBytes:  info.MemoryTotalBytes,
		MemoryUsedPercent: info.MemoryUsedPercent,
		DiskTotalBytes:    info.DiskTotalBytes,
		DiskUsedPercent:   info.DiskUsedPercent,
		GPUs:              gpus,
	})
}

func (s *AdminServer) handleSystemBackup(w http.ResponseWriter, r *http.Request) {
	var req contracts.BackupRequest
	if r.Body != nil && r.ContentLength > 0 {
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_json", err.Error(), "")
			return
		}
	}
	res, err := s.system.Backup(r.Context(), req.OutputPath)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, contracts.BackupResponse{
		Path:      res.Path,
		SizeBytes: res.SizeBytes,
		CreatedAt: res.CreatedAt,
	})
}

func (s *AdminServer) handleListApps(w http.ResponseWriter, r *http.Request) {
	apps, err := s.apps.List(r.Context())
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	items := make([]contracts.ApplicationDTO, 0, len(apps))
	for _, app := range apps {
		items = append(items, s.toApplicationDTO(app))
	}
	writeJSON(w, http.StatusOK, contracts.ApplicationListResponse{
		Items: items,
		Total: len(items),
	})
}

func (s *AdminServer) handleCreateApp(w http.ResponseWriter, r *http.Request) {
	var req contracts.CreateApplicationRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error(), "")
		return
	}

	app := core.Application{
		Name:           req.Name,
		Description:    req.Description,
		SourceType:     core.SourceType(req.SourceType),
		LocalPath:      req.LocalPath,
		RepoURL:        req.RepoURL,
		Branch:         req.Branch,
		RuntimeType:    core.RuntimeType(req.RuntimeType),
		RuntimeVersion: req.RuntimeVersion,
		WorkingDir:     req.WorkingDir,
		InstallCmd:     req.InstallCmd,
		BuildCmd:       req.BuildCmd,
		StartCmd:       req.StartCmd,
		DeployStrategy: core.DeployStrategy(req.DeployStrategy),
		DesiredPort:    req.DesiredPort,
		RestartPolicy:  core.RestartPolicy(req.RestartPolicy),
		AutoDeploy:     req.AutoDeploy,
		KeepReleases:   req.KeepReleases,
		IsDraft:        req.IsDraft,
	}
	if req.HealthCheck != nil {
		app.HealthCheck = core.HealthCheckConfig{
			Path:        req.HealthCheck.Path,
			IntervalSec: req.HealthCheck.IntervalSec,
			TimeoutSec:  req.HealthCheck.TimeoutSec,
			Retries:     req.HealthCheck.Retries,
		}
	}

	created, err := s.apps.Create(r.Context(), actorFromRequest(r), app)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, s.toApplicationDTO(created))
}

func (s *AdminServer) handleGetApp(w http.ResponseWriter, r *http.Request) {
	idOrName := chi.URLParam(r, "idOrName")
	app, err := s.apps.Get(r.Context(), idOrName)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.toApplicationDTO(app))
}

func (s *AdminServer) handleUpdateApp(w http.ResponseWriter, r *http.Request) {
	idOrName := chi.URLParam(r, "idOrName")
	var req contracts.UpdateApplicationRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error(), "")
		return
	}

	patch := service.ApplicationPatch{
		Description:    req.Description,
		LocalPath:      req.LocalPath,
		RepoURL:        req.RepoURL,
		Branch:         req.Branch,
		RuntimeVersion: req.RuntimeVersion,
		WorkingDir:     req.WorkingDir,
		InstallCmd:     req.InstallCmd,
		BuildCmd:       req.BuildCmd,
		StartCmd:       req.StartCmd,
		DesiredPort:    req.DesiredPort,
		AutoDeploy:     req.AutoDeploy,
		KeepReleases:   req.KeepReleases,
		IsDraft:        req.IsDraft,
	}
	if req.SourceType != nil {
		st := core.SourceType(*req.SourceType)
		patch.SourceType = &st
	}
	if req.RuntimeType != nil {
		rt := core.RuntimeType(*req.RuntimeType)
		patch.RuntimeType = &rt
	}
	if req.DeployStrategy != nil {
		ds := core.DeployStrategy(*req.DeployStrategy)
		patch.DeployStrategy = &ds
	}
	if req.RestartPolicy != nil {
		rp := core.RestartPolicy(*req.RestartPolicy)
		patch.RestartPolicy = &rp
	}
	if req.HealthCheck != nil {
		hc := core.HealthCheckConfig{
			Path:        req.HealthCheck.Path,
			IntervalSec: req.HealthCheck.IntervalSec,
			TimeoutSec:  req.HealthCheck.TimeoutSec,
			Retries:     req.HealthCheck.Retries,
		}
		patch.HealthCheck = &hc
	}

	updated, err := s.apps.Update(r.Context(), actorFromRequest(r), idOrName, patch)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.toApplicationDTO(updated))
}

func (s *AdminServer) handleDeleteApp(w http.ResponseWriter, r *http.Request) {
	idOrName := chi.URLParam(r, "idOrName")
	if s.deploy != nil {
		_ = s.deploy.StopApp(r.Context(), actorFromRequest(r), idOrName)
	}
	if err := s.apps.Delete(r.Context(), actorFromRequest(r), idOrName); err != nil {
		s.writeDomainError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *AdminServer) writeDomainError(w http.ResponseWriter, err error) {
	var valErr core.ValidationError
	if errors.As(err, &valErr) {
		writeError(w, http.StatusBadRequest, "validation_error", valErr.Message, valErr.Field)
		return
	}
	if errors.Is(err, core.ErrValidation) {
		writeError(w, http.StatusBadRequest, "validation_error", err.Error(), "")
		return
	}
	if errors.Is(err, core.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "resource not found", "")
		return
	}
	if errors.Is(err, core.ErrAlreadyExists) {
		writeError(w, http.StatusConflict, "already_exists", "resource already exists", "")
		return
	}
	if errors.Is(err, core.ErrInvalidTransition) || errors.Is(err, core.ErrConflict) {
		writeError(w, http.StatusConflict, "conflict", err.Error(), "")
		return
	}

	s.logger.Error("internal api error", slog.String("error", err.Error()))
	writeError(w, http.StatusInternalServerError, "internal_error", "internal server error", "")
}

func actorFromRequest(r *http.Request) string {
	if client := r.Header.Get("X-Orbix-Client"); client != "" {
		return client
	}
	return "api"
}

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, maxRequestBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return errors.New("request body must contain a single JSON object")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, code, message, field string) {
	writeJSON(w, status, contracts.ErrorResponse{
		Code:    code,
		Message: message,
		Field:   field,
	})
}

func (s *AdminServer) toApplicationDTO(app core.Application) contracts.ApplicationDTO {
	sourceType := string(app.SourceType)
	if sourceType == "" {
		sourceType = string(core.SourceGit)
	}
	observedStatus := core.ProcessStopped
	var pid, port int
	if s.deploy != nil {
		observedStatus, pid, port = s.deploy.ObservedState(app.ID)
	}
	var issues []core.ValidationIssue
	if s.apps != nil {
		issues = s.apps.ValidateForDeploy(app)
	} else {
		issues = app.ValidationIssues()
	}
	var valErrDTOs []contracts.ValidationIssueDTO
	if len(issues) > 0 {
		valErrDTOs = make([]contracts.ValidationIssueDTO, 0, len(issues))
		for _, iss := range issues {
			valErrDTOs = append(valErrDTOs, contracts.ValidationIssueDTO{
				Field:   iss.Field,
				Message: iss.Message,
			})
		}
	}
	return contracts.ApplicationDTO{
		ID:             app.ID,
		Name:           app.Name,
		Description:    app.Description,
		SourceType:     sourceType,
		LocalPath:      app.LocalPath,
		RepoURL:        app.RepoURL,
		Branch:         app.Branch,
		RuntimeType:    string(app.RuntimeType),
		RuntimeVersion: app.RuntimeVersion,
		WorkingDir:     app.WorkingDir,
		InstallCmd:     app.InstallCmd,
		BuildCmd:       app.BuildCmd,
		StartCmd:       app.StartCmd,
		DeployStrategy: string(app.DeployStrategy),
		DesiredPort:    app.DesiredPort,
		HealthCheck: contracts.HealthCheckDTO{
			Path:        app.HealthCheck.Path,
			IntervalSec: app.HealthCheck.IntervalSec,
			TimeoutSec:  app.HealthCheck.TimeoutSec,
			Retries:     app.HealthCheck.Retries,
		},
		RestartPolicy:      string(app.RestartPolicy),
		DesiredState:       string(app.DesiredState),
		Status:             string(observedStatus),
		PID:                pid,
		Port:               port,
		ActiveDeploymentID: app.ActiveDeploymentID,
		AutoDeploy:         app.AutoDeploy,
		AgentLogAccess:     app.AgentLogAccess,
		KeepReleases:       app.KeepReleases,
		IsDraft:            app.IsDraft,
		DeployReady:        len(valErrDTOs) == 0,
		ValidationErrors:   valErrDTOs,
		CreatedAt:          app.CreatedAt,
		UpdatedAt:          app.UpdatedAt,
	}
}
