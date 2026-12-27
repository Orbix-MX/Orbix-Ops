package api

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"

	rt "github.com/orbix-deploy/orbix-deploy/internal/adapter/runtime"
	"github.com/orbix-deploy/orbix-deploy/pkg/contracts"
)

func (s *AdminServer) handleRollbackApp(w http.ResponseWriter, r *http.Request) {
	if s.deploy == nil {
		writeError(w, http.StatusNotImplemented, "not_configured", "deployment service unavailable", "")
		return
	}
	var req contracts.RollbackRequest
	if r.Body != nil && r.ContentLength > 0 {
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_json", err.Error(), "")
			return
		}
	}
	dep, err := s.deploy.Rollback(r.Context(), actorFromRequest(r), chi.URLParam(r, "idOrName"), req.DeploymentID)
	if err != nil {
		if dep.ID != "" {
			writeJSON(w, http.StatusUnprocessableEntity, toDeploymentDTO(dep))
			return
		}
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toDeploymentDTO(dep))
}

func (s *AdminServer) handleCancelDeployment(w http.ResponseWriter, r *http.Request) {
	if s.deploy == nil {
		writeError(w, http.StatusNotImplemented, "not_configured", "deployment service unavailable", "")
		return
	}
	dep, err := s.deploy.CancelDeployment(r.Context(), actorFromRequest(r), chi.URLParam(r, "deploymentID"))
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toDeploymentDTO(dep))
}

func (s *AdminServer) handleConfigureWebhook(w http.ResponseWriter, r *http.Request) {
	if s.webhooks == nil {
		writeError(w, http.StatusNotImplemented, "not_configured", "webhook service unavailable", "")
		return
	}
	var req contracts.ConfigureWebhookRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error(), "")
		return
	}
	res, err := s.webhooks.Configure(r.Context(), actorFromRequest(r), chi.URLParam(r, "idOrName"), req.Secret, req.AutoDeploy, req.WebhookHostname, req.WatchPaths)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, contracts.ConfigureWebhookResponse{
		AppID:             res.AppID,
		AppName:           res.AppName,
		Configured:        res.Configured,
		AutoDeploy:        res.AutoDeploy,
		EndpointPath:      res.EndpointPath,
		AzureEndpointPath: res.AzureEndpointPath,
		WebhookSecret:     res.WebhookSecret,
		WebhookHostname:   res.WebhookHostname,
		WatchPaths:        nonNilStrings(res.WatchPaths),
	})
}

func (s *AdminServer) handleWebhookStatus(w http.ResponseWriter, r *http.Request) {
	if s.webhooks == nil {
		writeError(w, http.StatusNotImplemented, "not_configured", "webhook service unavailable", "")
		return
	}
	st, err := s.webhooks.Status(r.Context(), chi.URLParam(r, "idOrName"))
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	events := make([]contracts.WebhookEventDTO, 0, len(st.RecentEvents))
	for _, ev := range st.RecentEvents {
		events = append(events, contracts.WebhookEventDTO{
			ID:             ev.ID,
			DeliveryID:     ev.DeliveryID,
			EventType:      ev.EventType,
			Branch:         ev.Branch,
			CommitSHA:      ev.CommitSHA,
			SignatureValid: ev.SignatureValid,
			Status:         string(ev.Status),
			Reason:         ev.Reason,
			ReceivedAt:     ev.ReceivedAt,
		})
	}
	writeJSON(w, http.StatusOK, contracts.WebhookStatusResponse{
		AppID:             st.AppID,
		AppName:           st.AppName,
		Configured:        st.Configured,
		AutoDeploy:        st.AutoDeploy,
		EndpointPath:      st.EndpointPath,
		AzureEndpointPath: st.AzureEndpointPath,
		WatchPaths:        nonNilStrings(st.WatchPaths),
		RecentEvents:      events,
	})
}

func (s *AdminServer) handleSetWebhookWatchPaths(w http.ResponseWriter, r *http.Request) {
	if s.webhooks == nil {
		writeError(w, http.StatusNotImplemented, "not_configured", "webhook service unavailable", "")
		return
	}
	var req contracts.SetWebhookWatchPathsRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error(), "")
		return
	}
	app, err := s.webhooks.SetWatchPaths(r.Context(), actorFromRequest(r), chi.URLParam(r, "idOrName"), req.WatchPaths)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, contracts.WebhookWatchPathsResponse{
		AppID:      app.ID,
		AppName:    app.Name,
		WatchPaths: nonNilStrings(app.WatchPaths),
	})
}

// nonNilStrings keeps JSON arrays as [] instead of null for clients.
func nonNilStrings(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

func (s *AdminServer) handleGetAppGitToken(w http.ResponseWriter, r *http.Request) {
	if s.env == nil {
		writeError(w, http.StatusNotImplemented, "not_configured", "env service unavailable", "")
		return
	}
	configured, err := s.env.HasAppGitToken(r.Context(), chi.URLParam(r, "idOrName"))
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, contracts.GitTokenStatusResponse{Configured: configured})
}

func (s *AdminServer) handleSetAppGitToken(w http.ResponseWriter, r *http.Request) {
	if s.env == nil {
		writeError(w, http.StatusNotImplemented, "not_configured", "env service unavailable", "")
		return
	}
	var req contracts.SetGitTokenRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error(), "")
		return
	}
	if err := s.env.SetAppGitToken(r.Context(), actorFromRequest(r), chi.URLParam(r, "idOrName"), req.Token); err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, contracts.GitTokenStatusResponse{Configured: true})
}

func (s *AdminServer) handleDeleteAppGitToken(w http.ResponseWriter, r *http.Request) {
	if s.env == nil {
		writeError(w, http.StatusNotImplemented, "not_configured", "env service unavailable", "")
		return
	}
	if err := s.env.DeleteAppGitToken(r.Context(), actorFromRequest(r), chi.URLParam(r, "idOrName")); err != nil {
		s.writeDomainError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *AdminServer) handleListRuntimes(w http.ResponseWriter, r *http.Request) {
	if s.runtimes == nil {
		writeJSON(w, http.StatusOK, contracts.RuntimeListResponse{Items: []contracts.RuntimeInfoDTO{}, Total: 0})
		return
	}
	engines := s.runtimes.Engines()
	items := make([]contracts.RuntimeInfoDTO, 0, len(engines))
	for _, eng := range engines {
		detail, err := runtimeDetail(r.Context(), eng)
		items = append(items, contracts.RuntimeInfoDTO{
			Type:      string(eng.Type()),
			Available: err == nil,
			Detail:    detail,
		})
	}
	writeJSON(w, http.StatusOK, contracts.RuntimeListResponse{
		Items: items,
		Total: len(items),
	})
}

func (s *AdminServer) handleInspectRuntime(w http.ResponseWriter, r *http.Request) {
	if s.runtimes == nil {
		writeError(w, http.StatusNotFound, "not_found", "runtime not found", "")
		return
	}
	target := chi.URLParam(r, "runtimeType")
	for _, eng := range s.runtimes.Engines() {
		if string(eng.Type()) == target {
			detail, err := runtimeDetail(r.Context(), eng)
			writeJSON(w, http.StatusOK, contracts.RuntimeInfoDTO{
				Type:      string(eng.Type()),
				Available: err == nil,
				Detail:    detail,
			})
			return
		}
	}
	writeError(w, http.StatusNotFound, "not_found", "runtime not found", "")
}

func runtimeDetail(ctx context.Context, eng rt.Engine) (string, error) {
	detail := "ready"
	var err error
	if d, ok := eng.(interface {
		Diagnostics(context.Context) (string, error)
	}); ok {
		detail, err = d.Diagnostics(ctx)
	} else {
		err = eng.ValidateHost(ctx)
	}
	if err != nil {
		return err.Error(), err
	}
	return detail, nil
}
