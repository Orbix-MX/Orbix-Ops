package nginx

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"time"
)

type request struct {
	Version          int      `json:"version"`
	RequestID        string   `json:"request_id"`
	Action           string   `json:"action"`
	TLSMode          string   `json:"tls_mode,omitempty"`
	CertbotEmail     string   `json:"certbot_email,omitempty"`
	CheckHostnames   []string `json:"check_hostnames"`
	IssueCerts       []string `json:"issue_certs,omitempty"`
	WildcardCertPath string   `json:"wildcard_cert_path,omitempty"`
	WildcardKeyPath  string   `json:"wildcard_key_path,omitempty"`
}

type certificate struct {
	CertPath string `json:"cert_path"`
	KeyPath  string `json:"key_path"`
}

type response struct {
	Version          int                    `json:"version"`
	RequestID        string                 `json:"request_id"`
	Action           string                 `json:"action"`
	OK               bool                   `json:"ok"`
	Status           string                 `json:"status"`
	Error            string                 `json:"error"`
	NginxVersion     string                 `json:"nginx_version"`
	CertbotFound     bool                   `json:"certbot_found"`
	WildcardReadable bool                   `json:"wildcard_readable"`
	Certs            map[string]certificate `json:"certs"`
	Reloaded         bool                   `json:"reloaded"`
	FinishedAt       time.Time              `json:"finished_at"`
}

type transport interface {
	Exchange(context.Context, request) (response, error)
}

type fileTransport struct{ cfg Config }

func (t fileTransport) Exchange(ctx context.Context, req request) (response, error) {
	data, err := json.Marshal(req)
	if err != nil {
		return response{}, err
	}
	if err = atomicWrite(t.cfg.TriggerFile, data); err != nil {
		return response{}, fmt.Errorf("write bridge trigger: %w", err)
	}
	switch t.cfg.ReloadMode {
	case "systemd_path":
	case "sudo", "direct":
		command := t.cfg.HelperPath
		args := []string{t.cfg.TriggerFile, t.cfg.StatusFile}
		if t.cfg.ReloadMode == "sudo" {
			command = "sudo"
			args = append([]string{"-n", t.cfg.HelperPath}, args...)
		}
		// Helper failures are described by the correlated status, even on nonzero exit.
		if runErr := exec.CommandContext(ctx, command, args...).Run(); runErr != nil {
			if status, readErr := readStatus(t.cfg.StatusFile); readErr == nil && status.RequestID == req.RequestID && status.Action == req.Action {
				return status, nil
			}
			return response{}, fmt.Errorf("execute bridge helper: %w", runErr)
		}
	default:
		return response{}, fmt.Errorf("unsupported reload mode")
	}
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		if status, err := readStatus(t.cfg.StatusFile); err == nil && status.RequestID == req.RequestID && status.Action == req.Action {
			return status, nil
		}
		select {
		case <-ctx.Done():
			return response{}, ctx.Err()
		case <-ticker.C:
		}
	}
}

func readStatus(filename string) (response, error) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return response{}, err
	}
	var status response
	if err = json.Unmarshal(data, &status); err != nil {
		return response{}, err
	}
	if status.Version != 1 || status.RequestID == "" || (status.Action != "probe" && status.Action != "apply") || status.OK != (status.Status == "ok") {
		return response{}, fmt.Errorf("invalid bridge status")
	}
	switch status.Status {
	case "ok", "invalid", "conflict", "nginx_test_failed", "reload_failed", "certbot_failed":
	default:
		return response{}, fmt.Errorf("unknown bridge status")
	}
	return status, nil
}

func atomicWrite(filename string, data []byte) error {
	tmp := filename + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o640)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp, filename)
}
