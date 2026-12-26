package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/orbix-deploy/orbix-deploy/internal/core"
	"github.com/orbix-deploy/orbix-deploy/pkg/contracts"
)

func (s *AdminServer) handleListEnv(w http.ResponseWriter, r *http.Request) {
	if s.env == nil {
		writeError(w, http.StatusNotImplemented, "not_configured", "env service unavailable", "")
		return
	}
	items, err := s.env.List(r.Context(), chi.URLParam(r, "idOrName"))
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	out := make([]contracts.EnvVarDTO, 0, len(items))
	for _, it := range items {
		out = append(out, contracts.EnvVarDTO{
			Key:       it.Key,
			Value:     it.Value,
			IsSecret:  it.IsSecret,
			UpdatedAt: it.UpdatedAt,
		})
	}
	writeJSON(w, http.StatusOK, contracts.EnvVarListResponse{Items: out, Total: len(out)})
}

func (s *AdminServer) handleSetEnv(w http.ResponseWriter, r *http.Request) {
	if s.env == nil {
		writeError(w, http.StatusNotImplemented, "not_configured", "env service unavailable", "")
		return
	}
	var req contracts.SetEnvVarRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error(), "")
		return
	}
	saved, err := s.env.Set(r.Context(), actorFromRequest(r), chi.URLParam(r, "idOrName"), req.Key, req.Value, req.IsSecret)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, contracts.EnvVarDTO{
		Key:       saved.Key,
		Value:     saved.Value,
		IsSecret:  saved.IsSecret,
		UpdatedAt: saved.UpdatedAt,
	})
}

func (s *AdminServer) handleDeleteEnv(w http.ResponseWriter, r *http.Request) {
	if s.env == nil {
		writeError(w, http.StatusNotImplemented, "not_configured", "env service unavailable", "")
		return
	}
	if err := s.env.Delete(r.Context(), actorFromRequest(r), chi.URLParam(r, "idOrName"), chi.URLParam(r, "key")); err != nil {
		s.writeDomainError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *AdminServer) handleDeployApp(w http.ResponseWriter, r *http.Request) {
	if s.deploy == nil {
		writeError(w, http.StatusNotImplemented, "not_configured", "deployment service unavailable", "")
		return
	}
	dep, err := s.deploy.Deploy(r.Context(), actorFromRequest(r), chi.URLParam(r, "idOrName"), core.TriggerManual)
	if err != nil {
		// If a deployment record was created and failed, return 422 with the deployment payload
		// so callers can inspect exact failure stage & message.
		if dep.ID != "" {
			writeJSON(w, http.StatusUnprocessableEntity, toDeploymentDTO(dep))
			return
		}
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toDeploymentDTO(dep))
}

func (s *AdminServer) handleListDeployments(w http.ResponseWriter, r *http.Request) {
	if s.deploy == nil {
		writeError(w, http.StatusNotImplemented, "not_configured", "deployment service unavailable", "")
		return
	}
	limit := int64(20)
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n > 0 && n <= 200 {
			limit = n
		}
	}
	deps, err := s.deploy.ListDeployments(r.Context(), chi.URLParam(r, "idOrName"), limit)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	items := make([]contracts.DeploymentDTO, 0, len(deps))
	for _, d := range deps {
		items = append(items, toDeploymentDTO(d))
	}
	writeJSON(w, http.StatusOK, contracts.DeploymentListResponse{Items: items, Total: len(items)})
}

func (s *AdminServer) handleGetDeployment(w http.ResponseWriter, r *http.Request) {
	if s.deploy == nil {
		writeError(w, http.StatusNotImplemented, "not_configured", "deployment service unavailable", "")
		return
	}
	dep, err := s.deploy.GetDeployment(r.Context(), chi.URLParam(r, "deploymentID"))
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toDeploymentDTO(dep))
}

func (s *AdminServer) handleStartApp(w http.ResponseWriter, r *http.Request) {
	if s.deploy == nil {
		writeError(w, http.StatusNotImplemented, "not_configured", "deployment service unavailable", "")
		return
	}
	inst, err := s.deploy.StartApp(r.Context(), actorFromRequest(r), chi.URLParam(r, "idOrName"))
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toProcessInstanceDTO(inst))
}

func (s *AdminServer) handleStopApp(w http.ResponseWriter, r *http.Request) {
	if s.deploy == nil {
		writeError(w, http.StatusNotImplemented, "not_configured", "deployment service unavailable", "")
		return
	}
	if err := s.deploy.StopApp(r.Context(), actorFromRequest(r), chi.URLParam(r, "idOrName")); err != nil {
		s.writeDomainError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *AdminServer) handleRestartApp(w http.ResponseWriter, r *http.Request) {
	if s.deploy == nil {
		writeError(w, http.StatusNotImplemented, "not_configured", "deployment service unavailable", "")
		return
	}
	inst, err := s.deploy.RestartApp(r.Context(), actorFromRequest(r), chi.URLParam(r, "idOrName"))
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toProcessInstanceDTO(inst))
}

func (s *AdminServer) handleAppMetrics(w http.ResponseWriter, r *http.Request) {
	if s.deploy == nil {
		writeError(w, http.StatusNotImplemented, "not_configured", "deployment service unavailable", "")
		return
	}
	m, err := s.deploy.AppMetrics(r.Context(), chi.URLParam(r, "idOrName"))
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, contracts.ProcessMetricsDTO{
		AppID:        m.AppID,
		DeploymentID: m.DeploymentID,
		PID:          m.PID,
		Port:         m.Port,
		Status:       string(m.Status),
		RestartCount: m.RestartCount,
		UptimeSec:    m.UptimeSec,
		CPUPercent:   m.CPUPercent,
		MemoryBytes:  m.MemoryBytes,
	})
}

func (s *AdminServer) handleAppLogs(w http.ResponseWriter, r *http.Request) {
	if s.logs == nil {
		writeError(w, http.StatusNotImplemented, "not_configured", "log manager unavailable", "")
		return
	}
	app, err := s.apps.Get(r.Context(), chi.URLParam(r, "idOrName"))
	if err != nil {
		s.writeDomainError(w, err)
		return
	}

	tail := 100
	if raw := r.URL.Query().Get("tail"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 && n <= 2000 {
			tail = n
		}
	}

	follow := r.URL.Query().Get("follow") == "true" || r.URL.Query().Get("follow") == "1"
	if !follow {
		entries, err := s.logs.Tail(app.ID, tail)
		if err != nil {
			s.writeDomainError(w, err)
			return
		}
		items := make([]contracts.LogEntryDTO, 0, len(entries))
		for _, e := range entries {
			items = append(items, contracts.LogEntryDTO{
				Timestamp: e.Timestamp,
				Stream:    e.Stream,
				Message:   e.Message,
			})
		}
		writeJSON(w, http.StatusOK, contracts.LogTailResponse{
			AppID: app.ID,
			Items: items,
		})
		return
	}

	// Live Server-Sent Events (SSE) log stream.
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming_unsupported", "streaming unsupported", "")
		return
	}

	// Subscribe BEFORE tailing so no lines are missed between history and live stream.
	subCh, cancel := s.logs.Subscribe(app.ID)
	defer cancel()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	// Disable response buffering in reverse proxies (nginx honours this header).
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	if tail > 0 {
		if hist, err := s.logs.Tail(app.ID, tail); err == nil {
			for _, e := range hist {
				writeSSEEntry(w, contracts.LogEntryDTO{
					Timestamp: e.Timestamp,
					Stream:    e.Stream,
					Message:   e.Message,
				})
			}
			flusher.Flush()
		}
	}

	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			_, _ = fmt.Fprint(w, ": heartbeat\n\n")
			flusher.Flush()
		case entry, ok := <-subCh:
			if !ok {
				return
			}
			writeSSEEntry(w, contracts.LogEntryDTO{
				Timestamp: entry.Timestamp,
				Stream:    entry.Stream,
				Message:   entry.Message,
			})
			flusher.Flush()
		}
	}
}

func writeSSEEntry(w http.ResponseWriter, dto contracts.LogEntryDTO) {
	raw, err := json.Marshal(dto)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintf(w, "event: log\ndata: %s\n\n", raw)
}

func toDeploymentDTO(d core.Deployment) contracts.DeploymentDTO {
	return contracts.DeploymentDTO{
		ID:            d.ID,
		AppID:         d.AppID,
		SequenceNum:   d.SequenceNum,
		CommitSHA:     d.CommitSHA,
		CommitMessage: d.CommitMessage,
		TriggerType:   string(d.TriggerType),
		Status:        string(d.Status),
		ReleaseDir:    d.ReleaseDir,
		AssignedPort:  d.AssignedPort,
		ErrorMessage:  d.ErrorMessage,
		LogPath:       d.LogPath,
		StartedAt:     d.StartedAt,
		FinishedAt:    d.FinishedAt,
		CreatedAt:     d.CreatedAt,
	}
}

func toProcessInstanceDTO(p core.ProcessInstance) contracts.ProcessInstanceDTO {
	return contracts.ProcessInstanceDTO{
		ID:           p.ID,
		AppID:        p.AppID,
		DeploymentID: p.DeploymentID,
		PID:          p.PID,
		Port:         p.Port,
		Status:       string(p.Status),
		RestartCount: p.RestartCount,
		StartedAt:    p.StartedAt,
		StoppedAt:    p.StoppedAt,
	}
}
