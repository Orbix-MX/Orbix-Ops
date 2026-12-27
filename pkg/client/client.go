package client

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/orbix-deploy/orbix-deploy/pkg/contracts"
)

// APIError represents an error returned by the orbixd Admin API.
type APIError struct {
	StatusCode int
	Code       string
	Message    string
	Field      string
}

func (e *APIError) Error() string {
	if e.Field != "" {
		return fmt.Sprintf("orbixd api error (%d %s on %s): %s", e.StatusCode, e.Code, e.Field, e.Message)
	}
	return fmt.Sprintf("orbixd api error (%d %s): %s", e.StatusCode, e.Code, e.Message)
}

type Option func(*Client)

// WithTransport allows swapping the underlying transport (e.g. UDS / Named Pipes in the future).
func WithTransport(rt http.RoundTripper) Option {
	return func(c *Client) {
		c.httpClient.Transport = rt
		c.streamClient.Transport = rt
	}
}

// WithClientName identifies the caller in audit logs (e.g., "cli", "desktop").
func WithClientName(name string) Option {
	return func(c *Client) {
		c.clientName = name
	}
}

// WithTimeout configures the HTTP client request timeout for standard RPC calls.
func WithTimeout(d time.Duration) Option {
	return func(c *Client) {
		c.httpClient.Timeout = d
	}
}

type Client struct {
	baseURL      string
	token        string
	clientName   string
	httpClient   *http.Client
	streamClient *http.Client // No client-wide timeout for long-running deploys & SSE streams.
}

func New(adminAddr, token string, opts ...Option) *Client {
	base := strings.TrimRight(adminAddr, "/")
	if !strings.HasPrefix(base, "http://") && !strings.HasPrefix(base, "https://") {
		base = "http://" + base
	}
	c := &Client{
		baseURL:    base,
		token:      token,
		clientName: "sdk",
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
		streamClient: &http.Client{
			Timeout: 0,
		},
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

func (c *Client) Health(ctx context.Context) (contracts.HealthResponse, error) {
	var out contracts.HealthResponse
	err := c.doJSON(ctx, c.httpClient, http.MethodGet, "/api/v1/system/health", nil, &out)
	return out, err
}

func (c *Client) SystemInfo(ctx context.Context) (contracts.SystemInfoResponse, error) {
	var out contracts.SystemInfoResponse
	err := c.doJSON(ctx, c.httpClient, http.MethodGet, "/api/v1/system/info", nil, &out)
	return out, err
}

func (c *Client) UpdateStatus(ctx context.Context) (contracts.UpdateStatusDTO, error) {
	var out contracts.UpdateStatusDTO
	err := c.doJSON(ctx, c.httpClient, http.MethodGet, "/api/v1/system/update", nil, &out)
	return out, err
}

func (c *Client) CheckForUpdates(ctx context.Context) (contracts.UpdateStatusDTO, error) {
	var out contracts.UpdateStatusDTO
	err := c.doJSON(ctx, c.httpClient, http.MethodPost, "/api/v1/system/update/check", nil, &out)
	return out, err
}

func (c *Client) UpdateSelfUpdateConfig(ctx context.Context, req contracts.UpdateConfigRequest) (contracts.UpdateStatusDTO, error) {
	var out contracts.UpdateStatusDTO
	err := c.doJSON(ctx, c.httpClient, http.MethodPut, "/api/v1/system/update/config", req, &out)
	return out, err
}

func (c *Client) ApplyUpdate(ctx context.Context, req contracts.ApplyUpdateRequest) (contracts.UpdateApplyResponse, error) {
	var out contracts.UpdateApplyResponse
	err := c.doJSON(ctx, c.streamClient, http.MethodPost, "/api/v1/system/update/apply", req, &out)
	return out, err
}

func (c *Client) ListApps(ctx context.Context) (contracts.ApplicationListResponse, error) {
	var out contracts.ApplicationListResponse
	err := c.doJSON(ctx, c.httpClient, http.MethodGet, "/api/v1/apps", nil, &out)
	return out, err
}

func (c *Client) CreateApp(ctx context.Context, req contracts.CreateApplicationRequest) (contracts.ApplicationDTO, error) {
	var out contracts.ApplicationDTO
	err := c.doJSON(ctx, c.httpClient, http.MethodPost, "/api/v1/apps", req, &out)
	return out, err
}

func (c *Client) GetApp(ctx context.Context, idOrName string) (contracts.ApplicationDTO, error) {
	var out contracts.ApplicationDTO
	err := c.doJSON(ctx, c.httpClient, http.MethodGet, "/api/v1/apps/"+url.PathEscape(idOrName), nil, &out)
	return out, err
}

func (c *Client) UpdateApp(ctx context.Context, idOrName string, req contracts.UpdateApplicationRequest) (contracts.ApplicationDTO, error) {
	var out contracts.ApplicationDTO
	err := c.doJSON(ctx, c.httpClient, http.MethodPatch, "/api/v1/apps/"+url.PathEscape(idOrName), req, &out)
	return out, err
}

func (c *Client) DeleteApp(ctx context.Context, idOrName string) error {
	return c.doJSON(ctx, c.httpClient, http.MethodDelete, "/api/v1/apps/"+url.PathEscape(idOrName), nil, nil)
}

func (c *Client) ListEnv(ctx context.Context, idOrName string) (contracts.EnvVarListResponse, error) {
	var out contracts.EnvVarListResponse
	err := c.doJSON(ctx, c.httpClient, http.MethodGet, "/api/v1/apps/"+url.PathEscape(idOrName)+"/env", nil, &out)
	return out, err
}

func (c *Client) SetEnv(ctx context.Context, idOrName string, req contracts.SetEnvVarRequest) (contracts.EnvVarDTO, error) {
	var out contracts.EnvVarDTO
	err := c.doJSON(ctx, c.httpClient, http.MethodPut, "/api/v1/apps/"+url.PathEscape(idOrName)+"/env", req, &out)
	return out, err
}

func (c *Client) DeleteEnv(ctx context.Context, idOrName, key string) error {
	return c.doJSON(ctx, c.httpClient, http.MethodDelete, "/api/v1/apps/"+url.PathEscape(idOrName)+"/env/"+url.PathEscape(key), nil, nil)
}

func (c *Client) GetAppGitTokenStatus(ctx context.Context, idOrName string) (contracts.GitTokenStatusResponse, error) {
	var out contracts.GitTokenStatusResponse
	err := c.doJSON(ctx, c.httpClient, http.MethodGet, "/api/v1/apps/"+url.PathEscape(idOrName)+"/git-token", nil, &out)
	return out, err
}

func (c *Client) SetAppGitToken(ctx context.Context, idOrName, token string) (contracts.GitTokenStatusResponse, error) {
	var out contracts.GitTokenStatusResponse
	err := c.doJSON(ctx, c.httpClient, http.MethodPut, "/api/v1/apps/"+url.PathEscape(idOrName)+"/git-token", contracts.SetGitTokenRequest{Token: token}, &out)
	return out, err
}

func (c *Client) DeleteAppGitToken(ctx context.Context, idOrName string) error {
	return c.doJSON(ctx, c.httpClient, http.MethodDelete, "/api/v1/apps/"+url.PathEscape(idOrName)+"/git-token", nil, nil)
}

// Deploy triggers a real deployment (uses streamClient so builds aren't cut off at 30s).
func (c *Client) Deploy(ctx context.Context, idOrName string) (contracts.DeploymentDTO, error) {
	var out contracts.DeploymentDTO
	req, err := c.newRequest(ctx, http.MethodPost, "/api/v1/apps/"+url.PathEscape(idOrName)+"/deploy", nil)
	if err != nil {
		return out, err
	}
	resp, err := c.streamClient.Do(req)
	if err != nil {
		return out, fmt.Errorf("request orbixd deploy: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return out, fmt.Errorf("read deploy response: %w", err)
	}

	if resp.StatusCode == http.StatusUnprocessableEntity {
		_ = json.Unmarshal(respBytes, &out)
		msg := out.ErrorMessage
		if msg == "" {
			msg = "deployment failed"
		}
		return out, &APIError{
			StatusCode: resp.StatusCode,
			Code:       "deployment_failed",
			Message:    msg,
		}
	}
	if resp.StatusCode >= 400 {
		return out, parseAPIError(resp.StatusCode, respBytes)
	}
	if err := json.Unmarshal(respBytes, &out); err != nil {
		return out, fmt.Errorf("decode deploy response: %w", err)
	}
	return out, nil
}

func (c *Client) ListDeployments(ctx context.Context, idOrName string, limit int) (contracts.DeploymentListResponse, error) {
	var out contracts.DeploymentListResponse
	q := ""
	if limit > 0 {
		q = "?limit=" + strconv.Itoa(limit)
	}
	err := c.doJSON(ctx, c.httpClient, http.MethodGet, "/api/v1/apps/"+url.PathEscape(idOrName)+"/deployments"+q, nil, &out)
	return out, err
}

func (c *Client) GetDeployment(ctx context.Context, deploymentID string) (contracts.DeploymentDTO, error) {
	var out contracts.DeploymentDTO
	err := c.doJSON(ctx, c.httpClient, http.MethodGet, "/api/v1/deployments/"+url.PathEscape(deploymentID), nil, &out)
	return out, err
}

func (c *Client) StartApp(ctx context.Context, idOrName string) (contracts.ProcessInstanceDTO, error) {
	var out contracts.ProcessInstanceDTO
	err := c.doJSON(ctx, c.streamClient, http.MethodPost, "/api/v1/apps/"+url.PathEscape(idOrName)+"/start", nil, &out)
	return out, err
}

func (c *Client) StopApp(ctx context.Context, idOrName string) error {
	return c.doJSON(ctx, c.httpClient, http.MethodPost, "/api/v1/apps/"+url.PathEscape(idOrName)+"/stop", nil, nil)
}

func (c *Client) RestartApp(ctx context.Context, idOrName string) (contracts.ProcessInstanceDTO, error) {
	var out contracts.ProcessInstanceDTO
	err := c.doJSON(ctx, c.streamClient, http.MethodPost, "/api/v1/apps/"+url.PathEscape(idOrName)+"/restart", nil, &out)
	return out, err
}

func (c *Client) AppMetrics(ctx context.Context, idOrName string) (contracts.ProcessMetricsDTO, error) {
	var out contracts.ProcessMetricsDTO
	err := c.doJSON(ctx, c.httpClient, http.MethodGet, "/api/v1/apps/"+url.PathEscape(idOrName)+"/metrics", nil, &out)
	return out, err
}

func (c *Client) TailLogs(ctx context.Context, idOrName string, tail int) (contracts.LogTailResponse, error) {
	var out contracts.LogTailResponse
	q := fmt.Sprintf("?tail=%d", tail)
	err := c.doJSON(ctx, c.httpClient, http.MethodGet, "/api/v1/apps/"+url.PathEscape(idOrName)+"/logs"+q, nil, &out)
	return out, err
}

func (c *Client) SetAgentLogAccess(ctx context.Context, idOrName string, enabled bool) (contracts.ApplicationDTO, error) {
	var out contracts.ApplicationDTO
	req := contracts.AgentLogAccessRequest{Enabled: &enabled}
	err := c.doJSON(ctx, c.httpClient, http.MethodPut, "/api/v1/apps/"+url.PathEscape(idOrName)+"/agent-log-access", req, &out)
	return out, err
}

func (c *Client) ListAgentTokens(ctx context.Context) (contracts.AgentTokenListResponse, error) {
	var out contracts.AgentTokenListResponse
	err := c.doJSON(ctx, c.httpClient, http.MethodGet, "/api/v1/agent-tokens", nil, &out)
	return out, err
}

func (c *Client) CreateAgentToken(ctx context.Context, req contracts.CreateAgentTokenRequest) (contracts.CreateAgentTokenResponse, error) {
	var out contracts.CreateAgentTokenResponse
	err := c.doJSON(ctx, c.httpClient, http.MethodPost, "/api/v1/agent-tokens", req, &out)
	return out, err
}

func (c *Client) RevokeAgentToken(ctx context.Context, tokenID string) error {
	return c.doJSON(ctx, c.httpClient, http.MethodDelete, "/api/v1/agent-tokens/"+url.PathEscape(tokenID), nil, nil)
}

func (c *Client) ListAgentSessions(ctx context.Context) (contracts.AgentSessionListResponse, error) {
	var out contracts.AgentSessionListResponse
	err := c.doJSON(ctx, c.httpClient, http.MethodGet, "/api/v1/agent-sessions", nil, &out)
	return out, err
}

func (c *Client) DisconnectAgentSession(ctx context.Context, sessionID string) error {
	return c.doJSON(ctx, c.httpClient, http.MethodDelete, "/api/v1/agent-sessions/"+url.PathEscape(sessionID), nil, nil)
}

func (c *Client) ListDomains(ctx context.Context, appFilter string) (contracts.DomainListResponse, error) {
	var out contracts.DomainListResponse
	q := ""
	if appFilter != "" {
		q = "?app=" + url.QueryEscape(appFilter)
	}
	err := c.doJSON(ctx, c.httpClient, http.MethodGet, "/api/v1/domains"+q, nil, &out)
	return out, err
}

func (c *Client) AddDomain(ctx context.Context, req contracts.AddDomainRequest) (contracts.DomainDTO, error) {
	var out contracts.DomainDTO
	err := c.doJSON(ctx, c.streamClient, http.MethodPost, "/api/v1/domains", req, &out)
	return out, err
}

func (c *Client) RemoveDomain(ctx context.Context, hostname string) error {
	return c.doJSON(ctx, c.httpClient, http.MethodDelete, "/api/v1/domains/"+url.PathEscape(hostname), nil, nil)
}

func (c *Client) SetupTunnel(ctx context.Context, req contracts.TunnelSetupRequest) (contracts.TunnelStatusDTO, error) {
	var out contracts.TunnelStatusDTO
	err := c.doJSON(ctx, c.streamClient, http.MethodPost, "/api/v1/tunnel/setup", req, &out)
	return out, err
}

func (c *Client) TunnelStatus(ctx context.Context) (contracts.TunnelStatusDTO, error) {
	var out contracts.TunnelStatusDTO
	err := c.doJSON(ctx, c.httpClient, http.MethodGet, "/api/v1/tunnel/status", nil, &out)
	return out, err
}

func (c *Client) SetupGoDaddy(ctx context.Context, req contracts.GoDaddySetupRequest) (contracts.GoDaddyStatusDTO, error) {
	var out contracts.GoDaddyStatusDTO
	err := c.doJSON(ctx, c.httpClient, http.MethodPost, "/api/v1/dns/godaddy/setup", req, &out)
	return out, err
}

func (c *Client) GoDaddyStatus(ctx context.Context) (contracts.GoDaddyStatusDTO, error) {
	var out contracts.GoDaddyStatusDTO
	err := c.doJSON(ctx, c.httpClient, http.MethodGet, "/api/v1/dns/godaddy/status", nil, &out)
	return out, err
}

// ProxyStatus returns the combined Caddy edge + Nginx bridge status.
func (c *Client) ProxyStatus(ctx context.Context) (contracts.ProxyStatusDTO, error) {
	var out contracts.ProxyStatusDTO
	err := c.doJSON(ctx, c.httpClient, http.MethodGet, "/api/v1/proxy/status", nil, &out)
	return out, err
}

// SetupNginx enables/disables and configures the Linux Nginx bridge.
func (c *Client) SetupNginx(ctx context.Context, req contracts.NginxSetupRequest) (contracts.NginxStatusDTO, error) {
	var out contracts.NginxStatusDTO
	err := c.doJSON(ctx, c.httpClient, http.MethodPost, "/api/v1/proxy/nginx/setup", req, &out)
	return out, err
}

func (c *Client) Rollback(ctx context.Context, idOrName, targetDeploymentID string) (contracts.DeploymentDTO, error) {
	var out contracts.DeploymentDTO
	err := c.doJSON(ctx, c.streamClient, http.MethodPost, "/api/v1/apps/"+url.PathEscape(idOrName)+"/rollback", contracts.RollbackRequest{
		DeploymentID: targetDeploymentID,
	}, &out)
	return out, err
}

func (c *Client) CancelDeployment(ctx context.Context, deploymentID string) (contracts.DeploymentDTO, error) {
	var out contracts.DeploymentDTO
	err := c.doJSON(ctx, c.httpClient, http.MethodPost, "/api/v1/deployments/"+url.PathEscape(deploymentID)+"/cancel", nil, &out)
	return out, err
}

func (c *Client) ConfigureWebhook(ctx context.Context, idOrName string, req contracts.ConfigureWebhookRequest) (contracts.ConfigureWebhookResponse, error) {
	var out contracts.ConfigureWebhookResponse
	err := c.doJSON(ctx, c.httpClient, http.MethodPost, "/api/v1/apps/"+url.PathEscape(idOrName)+"/webhook", req, &out)
	return out, err
}

func (c *Client) SetWebhookWatchPaths(ctx context.Context, idOrName string, req contracts.SetWebhookWatchPathsRequest) (contracts.WebhookWatchPathsResponse, error) {
	var out contracts.WebhookWatchPathsResponse
	err := c.doJSON(ctx, c.httpClient, http.MethodPut, "/api/v1/apps/"+url.PathEscape(idOrName)+"/webhook/paths", req, &out)
	return out, err
}

func (c *Client) WebhookStatus(ctx context.Context, idOrName string) (contracts.WebhookStatusResponse, error) {
	var out contracts.WebhookStatusResponse
	err := c.doJSON(ctx, c.httpClient, http.MethodGet, "/api/v1/apps/"+url.PathEscape(idOrName)+"/webhook", nil, &out)
	return out, err
}

func (c *Client) ListRuntimes(ctx context.Context) (contracts.RuntimeListResponse, error) {
	var out contracts.RuntimeListResponse
	err := c.doJSON(ctx, c.httpClient, http.MethodGet, "/api/v1/runtimes", nil, &out)
	return out, err
}

func (c *Client) InspectRuntime(ctx context.Context, runtimeType string) (contracts.RuntimeInfoDTO, error) {
	var out contracts.RuntimeInfoDTO
	err := c.doJSON(ctx, c.httpClient, http.MethodGet, "/api/v1/runtimes/"+url.PathEscape(runtimeType), nil, &out)
	return out, err
}

func (c *Client) Backup(ctx context.Context, outputPath string) (contracts.BackupResponse, error) {
	var out contracts.BackupResponse
	err := c.doJSON(ctx, c.httpClient, http.MethodPost, "/api/v1/system/backup", contracts.BackupRequest{
		OutputPath: outputPath,
	}, &out)
	return out, err
}

// StreamLogs consumes the live Server-Sent Events log endpoint until ctx is cancelled.
func (c *Client) StreamLogs(ctx context.Context, idOrName string, tail int, onEntry func(contracts.LogEntryDTO)) error {
	path := fmt.Sprintf("/api/v1/apps/%s/logs?tail=%d&follow=true", url.PathEscape(idOrName), tail)
	req, err := c.newRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")

	resp, err := c.streamClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return parseAPIError(resp.StatusCode, b)
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		payload := strings.TrimPrefix(line, "data: ")
		var entry contracts.LogEntryDTO
		if err := json.Unmarshal([]byte(payload), &entry); err == nil && onEntry != nil {
			onEntry(entry)
		}
	}
	if err := scanner.Err(); err != nil && ctx.Err() == nil {
		return err
	}
	return nil
}

func (c *Client) newRequest(ctx context.Context, method, path string, body any) (*http.Request, error) {
	var bodyReader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("marshal request: %w", err)
		}
		bodyReader = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bodyReader)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	if c.clientName != "" {
		req.Header.Set("X-Orbix-Client", c.clientName)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return req, nil
}

func (c *Client) doJSON(ctx context.Context, hc *http.Client, method, path string, body any, out any) error {
	req, err := c.newRequest(ctx, method, path, body)
	if err != nil {
		return err
	}

	resp, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("request orbixd %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode >= 400 {
		return parseAPIError(resp.StatusCode, respBytes)
	}

	if out != nil && len(respBytes) > 0 {
		if err := json.Unmarshal(respBytes, out); err != nil {
			return fmt.Errorf("decode response JSON: %w", err)
		}
	}
	return nil
}

func parseAPIError(statusCode int, respBytes []byte) error {
	var errBody contracts.ErrorResponse
	_ = json.Unmarshal(respBytes, &errBody)
	if errBody.Message == "" {
		errBody.Message = strings.TrimSpace(string(respBytes))
	}
	if errBody.Code == "" {
		errBody.Code = http.StatusText(statusCode)
	}
	return &APIError{
		StatusCode: statusCode,
		Code:       errBody.Code,
		Message:    errBody.Message,
		Field:      errBody.Field,
	}
}
