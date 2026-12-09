package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/orbix-deploy/orbix-deploy/internal/core"
	"github.com/orbix-deploy/orbix-deploy/internal/service"
	"github.com/orbix-deploy/orbix-deploy/pkg/contracts"
)

func (s *AdminServer) handleListDomains(w http.ResponseWriter, r *http.Request) {
	if s.network == nil {
		writeError(w, http.StatusNotImplemented, "not_configured", "network service unavailable", "")
		return
	}
	domains, err := s.network.ListDomains(r.Context(), r.URL.Query().Get("app"))
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	items := make([]contracts.DomainDTO, 0, len(domains))
	for _, d := range domains {
		items = append(items, toDomainDTO(d))
	}
	writeJSON(w, http.StatusOK, contracts.DomainListResponse{
		Items: items,
		Total: len(items),
	})
}

func (s *AdminServer) handleAddDomain(w http.ResponseWriter, r *http.Request) {
	if s.network == nil {
		writeError(w, http.StatusNotImplemented, "not_configured", "network service unavailable", "")
		return
	}
	var req contracts.AddDomainRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error(), "")
		return
	}
	if req.App == "" {
		writeError(w, http.StatusBadRequest, "validation_error", "app is required", "app")
		return
	}
	mode := core.ExposeMode(req.ExposeMode)
	if mode == "" {
		if req.LocalOnly {
			mode = core.ExposeLocalOnly
		} else {
			mode = core.ExposeCloudflareTunnel
		}
	}
	created, err := s.network.AddDomainWithMode(r.Context(), actorFromRequest(r), req.App, req.Hostname, mode)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toDomainDTO(created))
}

func (s *AdminServer) handleRemoveDomain(w http.ResponseWriter, r *http.Request) {
	if s.network == nil {
		writeError(w, http.StatusNotImplemented, "not_configured", "network service unavailable", "")
		return
	}
	if err := s.network.RemoveDomain(r.Context(), actorFromRequest(r), chi.URLParam(r, "hostname")); err != nil {
		s.writeDomainError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *AdminServer) handleGoDaddySetup(w http.ResponseWriter, r *http.Request) {
	if s.network == nil {
		writeError(w, http.StatusNotImplemented, "not_configured", "network service unavailable", "")
		return
	}
	var req contracts.GoDaddySetupRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error(), "")
		return
	}
	st, err := s.network.SetupGoDaddy(r.Context(), actorFromRequest(r), service.GoDaddySetupRequest{
		APIKey:    req.APIKey,
		APISecret: req.APISecret,
		PublicIP:  req.PublicIP,
	})
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toGoDaddyStatusDTO(st))
}

func (s *AdminServer) handleGoDaddyStatus(w http.ResponseWriter, r *http.Request) {
	if s.network == nil {
		writeError(w, http.StatusNotImplemented, "not_configured", "network service unavailable", "")
		return
	}
	st := s.network.GoDaddyStatus(r.Context())
	writeJSON(w, http.StatusOK, toGoDaddyStatusDTO(st))
}

func (s *AdminServer) handleTunnelSetup(w http.ResponseWriter, r *http.Request) {
	if s.network == nil {
		writeError(w, http.StatusNotImplemented, "not_configured", "network service unavailable", "")
		return
	}
	var req contracts.TunnelSetupRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error(), "")
		return
	}
	st, err := s.network.SetupTunnel(r.Context(), actorFromRequest(r), service.TunnelSetupRequest{
		AccountID:  req.AccountID,
		APIToken:   req.APIToken,
		TunnelName: req.TunnelName,
		TunnelID:   req.TunnelID,
	})
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toTunnelStatusDTO(st))
}

func (s *AdminServer) handleTunnelStatus(w http.ResponseWriter, r *http.Request) {
	if s.network == nil {
		writeError(w, http.StatusNotImplemented, "not_configured", "network service unavailable", "")
		return
	}
	st := s.network.TunnelStatus(r.Context())
	writeJSON(w, http.StatusOK, toTunnelStatusDTO(st))
}

func toDomainDTO(d core.DomainBinding) contracts.DomainDTO {
	return contracts.DomainDTO{
		ID:                 d.ID,
		AppID:              d.AppID,
		Hostname:           d.Hostname,
		ExposeMode:         string(d.ExposeMode),
		DNSProvider:        d.DNSProvider,
		PublicIP:           d.PublicIP,
		CloudflareZoneID:   d.CloudflareZoneID,
		CloudflareRecordID: d.CloudflareRecordID,
		TunnelRouteStatus:  string(d.TunnelRouteStatus),
		TLSVerified:        d.TLSVerified,
		LastError:          d.LastError,
		CreatedAt:          d.CreatedAt,
		UpdatedAt:          d.UpdatedAt,
	}
}

func toGoDaddyStatusDTO(st service.GoDaddyStatusView) contracts.GoDaddyStatusDTO {
	return contracts.GoDaddyStatusDTO{
		APIConfigured: st.APIConfigured,
		PublicIP:      st.PublicIP,
		DetectedIP:    st.DetectedIP,
	}
}

func toTunnelStatusDTO(st service.TunnelStatusView) contracts.TunnelStatusDTO {
	return contracts.TunnelStatusDTO{
		Configured:         st.Configured,
		AccountID:          st.AccountID,
		TunnelID:           st.TunnelID,
		TunnelName:         st.TunnelName,
		RemoteStatus:       st.RemoteStatus,
		Connections:        st.Connections,
		CloudflaredRunning: st.CloudflaredRunning,
		CloudflaredPID:     st.CloudflaredPID,
		CaddyRunning:       st.CaddyRunning,
		CaddyProxyAddr:     st.CaddyProxyAddr,
		CaddyRouteCount:    st.CaddyRouteCount,
	}
}
