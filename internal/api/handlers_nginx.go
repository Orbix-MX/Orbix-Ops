package api

import (
	"net/http"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/service"
	"github.com/orbix-deploy/orbix-deploy/pkg/contracts"
)

func (s *AdminServer) handleProxyStatus(w http.ResponseWriter, r *http.Request) {
	if s.network == nil {
		writeError(w, http.StatusNotImplemented, "not_configured", "network service unavailable", "")
		return
	}
	status := s.network.GetProxyStatus(r.Context())
	writeJSON(w, http.StatusOK, contracts.ProxyStatusDTO{CaddyRunning: status.CaddyRunning, CaddyProxyAddr: status.CaddyProxyAddr,
		CaddyRouteCount: status.CaddyRouteCount, Nginx: toNginxStatusDTO(status.Nginx)})
}

func (s *AdminServer) handleNginxSetup(w http.ResponseWriter, r *http.Request) {
	if s.network == nil {
		writeError(w, http.StatusNotImplemented, "not_configured", "network service unavailable", "")
		return
	}
	var req contracts.NginxSetupRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error(), "")
		return
	}
	status, err := s.network.SetupNginx(r.Context(), actorFromRequest(r), service.NginxSetupRequest{
		Enabled: req.Enabled, TLSMode: req.TLSMode, CertbotEmail: req.CertbotEmail, WildcardCertPath: req.WildcardCertPath, WildcardKeyPath: req.WildcardKeyPath,
	})
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toNginxStatusDTO(status))
}

func toNginxStatusDTO(status service.NginxStatusView) contracts.NginxStatusDTO {
	dto := contracts.NginxStatusDTO{Supported: status.Supported, Enabled: status.Enabled, BridgeInstalled: status.BridgeInstalled,
		ReloadMode: status.ReloadMode, SitesDir: status.SitesDir, TLSMode: string(status.TLSMode), CertbotEmail: status.CertbotEmail,
		CertbotFound: status.CertbotFound, NginxVersion: status.NginxVersion, ManagedSites: status.ManagedSites, LastError: status.LastError, BootstrapHint: status.BootstrapHint}
	if !status.LastReloadAt.IsZero() {
		dto.LastReloadAt = status.LastReloadAt.UTC().Format(time.RFC3339)
	}
	return dto
}
