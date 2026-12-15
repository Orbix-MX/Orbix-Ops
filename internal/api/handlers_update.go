package api

import (
	"errors"
	"net/http"

	"github.com/orbix-deploy/orbix-deploy/internal/core"
	"github.com/orbix-deploy/orbix-deploy/internal/service"
	"github.com/orbix-deploy/orbix-deploy/pkg/contracts"
)

func (s *AdminServer) handleUpdateStatus(w http.ResponseWriter, r *http.Request) {
	if s.updates == nil {
		writeError(w, http.StatusNotImplemented, "not_implemented", "self-update service is not enabled", "")
		return
	}
	st := s.updates.Status(r.Context())
	writeJSON(w, http.StatusOK, toUpdateStatusDTO(st))
}

func (s *AdminServer) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	if s.updates == nil {
		writeError(w, http.StatusNotImplemented, "not_implemented", "self-update service is not enabled", "")
		return
	}
	st, err := s.updates.Check(r.Context(), actorFromRequest(r))
	if err != nil {
		s.writeUpdateError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toUpdateStatusDTO(st))
}

func (s *AdminServer) handleUpdateConfig(w http.ResponseWriter, r *http.Request) {
	if s.updates == nil {
		writeError(w, http.StatusNotImplemented, "not_implemented", "self-update service is not enabled", "")
		return
	}
	var req contracts.UpdateConfigRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error(), "")
		return
	}

	patch := service.UpdateConfigPatch{
		Repo:             req.Repo,
		CheckIntervalSec: req.CheckIntervalSec,
		GitHubToken:      req.GitHubToken,
		ClearToken:       req.ClearToken,
	}
	if req.Mode != nil {
		m := core.UpdateMode(*req.Mode)
		patch.Mode = &m
	}
	if req.Channel != nil {
		ch := core.UpdateChannel(*req.Channel)
		patch.Channel = &ch
	}

	st, err := s.updates.UpdateConfig(r.Context(), actorFromRequest(r), patch)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toUpdateStatusDTO(st))
}

func (s *AdminServer) handleUpdateApply(w http.ResponseWriter, r *http.Request) {
	if s.updates == nil {
		writeError(w, http.StatusNotImplemented, "not_implemented", "self-update service is not enabled", "")
		return
	}
	var req contracts.ApplyUpdateRequest
	if r.Body != nil && r.ContentLength > 0 {
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_json", err.Error(), "")
			return
		}
	}

	restart := true
	if req.Restart != nil {
		restart = *req.Restart
	}

	outcome, err := s.updates.Apply(r.Context(), actorFromRequest(r), service.ApplyUpdateInput{
		TargetVersion: req.TargetVersion,
		StageOnly:     req.StageOnly,
		Restart:       restart,
	})
	if err != nil {
		s.writeUpdateError(w, err)
		return
	}

	httpStatus := http.StatusOK
	if outcome.RestartIssued {
		httpStatus = http.StatusAccepted
	}
	writeJSON(w, httpStatus, contracts.UpdateApplyResponse{
		Status:          toUpdateStatusDTO(outcome.Status),
		ApplyMode:       string(outcome.ApplyMode),
		InstalledDir:    outcome.InstalledDir,
		ReplacedFiles:   outcome.ReplacedFiles,
		ManualCommand:   outcome.ManualCommand,
		RestartRequired: outcome.RestartRequired,
		RestartIssued:   outcome.RestartIssued,
	})
}

func (s *AdminServer) writeUpdateError(w http.ResponseWriter, err error) {
	var valErr core.ValidationError
	if errors.As(err, &valErr) || errors.Is(err, core.ErrValidation) || errors.Is(err, core.ErrConflict) {
		s.writeDomainError(w, err)
		return
	}
	if errors.Is(err, core.ErrNoReleasesPublished) {
		writeError(w, http.StatusNotFound, "no_releases", err.Error(), "")
		return
	}
	writeError(w, http.StatusBadGateway, "update_failed", err.Error(), "")
}

func toUpdateStatusDTO(st core.UpdateStatus) contracts.UpdateStatusDTO {
	dto := contracts.UpdateStatusDTO{
		CurrentVersion: st.CurrentVersion,
		Commit:         st.Commit,
		OS:             st.OS,
		Arch:           st.Arch,
		InstallDir:     st.InstallDir,
		Policy: contracts.UpdatePolicyDTO{
			Repo:             st.Policy.Repo,
			Mode:             string(st.Policy.Mode),
			Channel:          string(st.Policy.Channel),
			CheckIntervalSec: st.Policy.CheckIntervalSec,
		},
		TokenConfigured: st.TokenConfigured,
		State:           string(st.State),
		UpdateAvailable: st.UpdateAvailable,
		StagedVersion:   st.StagedVersion,
		StagedDir:       st.StagedDir,
		StagedSHA256:    st.StagedSHA256,
		StagedBinaries:  st.StagedBinaries,
		ApplyMode:       string(st.ApplyMode),
		CanSelfApply:    st.CanSelfApply,
		ManualCommand:   st.ManualCommand,
		RestartRequired: st.RestartRequired,
		LastCheckedAt:   st.LastCheckedAt,
		LastAppliedAt:   st.LastAppliedAt,
		LastError:       st.LastError,
	}
	if st.Latest != nil {
		dto.Latest = &contracts.ReleaseInfoDTO{
			TagName:        st.Latest.TagName,
			Version:        st.Latest.Version,
			Name:           st.Latest.Name,
			Body:           st.Latest.Body,
			HTMLURL:        st.Latest.HTMLURL,
			PublishedAt:    st.Latest.PublishedAt,
			Prerelease:     st.Latest.Prerelease,
			AssetName:      st.Latest.AssetName,
			AssetSize:      st.Latest.AssetSize,
			ExpectedSHA256: st.Latest.ExpectedSHA256,
		}
	}
	return dto
}
