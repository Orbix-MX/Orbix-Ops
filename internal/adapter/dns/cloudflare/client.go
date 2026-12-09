package cloudflare

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

const (
	DefaultBaseURL     = "https://api.cloudflare.com/client/v4"
	ManagedRecordMark  = "managed-by:orbix-deploy"
)

type Client struct {
	baseURL    string
	apiToken   string
	httpClient *http.Client
}

func NewClient(apiToken string) *Client {
	return NewClientWithBaseURL(DefaultBaseURL, apiToken)
}

func NewClientWithBaseURL(baseURL, apiToken string) *Client {
	return &Client{
		baseURL:    strings.TrimRight(baseURL, "/"),
		apiToken:   apiToken,
		httpClient: &http.Client{Timeout: 20 * time.Second},
	}
}

type apiEnvelope[T any] struct {
	Success bool `json:"success"`
	Errors  []struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"errors"`
	Result T `json:"result"`
}

func (c *Client) VerifyToken(ctx context.Context) error {
	var res struct {
		Status string `json:"status"`
	}
	if err := c.do(ctx, http.MethodGet, "/user/tokens/verify", nil, &res); err != nil {
		return err
	}
	if !strings.EqualFold(res.Status, "active") {
		return fmt.Errorf("cloudflare token is not active (status=%s)", res.Status)
	}
	return nil
}

type Zone struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// FindZoneForHostname walks DNS labels from most-specific to root until a matching active Cloudflare zone is found.
func (c *Client) FindZoneForHostname(ctx context.Context, hostname string) (Zone, error) {
	labels := strings.Split(strings.ToLower(strings.TrimSuffix(hostname, ".")), ".")
	if len(labels) < 2 {
		return Zone{}, core.NewValidationError("hostname", "invalid hostname for zone lookup")
	}
	for i := 0; i <= len(labels)-2; i++ {
		candidate := strings.Join(labels[i:], ".")
		var zones []Zone
		path := "/zones?name=" + url.QueryEscape(candidate) + "&status=active"
		if err := c.do(ctx, http.MethodGet, path, nil, &zones); err != nil {
			return Zone{}, err
		}
		for _, z := range zones {
			if strings.EqualFold(z.Name, candidate) {
				return z, nil
			}
		}
	}
	return Zone{}, fmt.Errorf("%w: no active Cloudflare zone found for hostname %q", core.ErrNotFound, hostname)
}

type DNSRecord struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Name    string `json:"name"`
	Content string `json:"content"`
	Proxied bool   `json:"proxied"`
	TTL     int    `json:"ttl"`
	Comment string `json:"comment,omitempty"`
}

// EnsureManagedCNAME creates a proxied CNAME for hostname -> target (e.g. <tunnelID>.cfargotunnel.com).
// It refuses to overwrite any existing unmanaged DNS record (returns core.ErrConflict).
func (c *Client) EnsureManagedCNAME(ctx context.Context, zoneID, hostname, target string) (DNSRecord, error) {
	var existing []DNSRecord
	path := fmt.Sprintf("/zones/%s/dns_records?name=%s", url.PathEscape(zoneID), url.QueryEscape(hostname))
	if err := c.do(ctx, http.MethodGet, path, nil, &existing); err != nil {
		return DNSRecord{}, err
	}

	for _, rec := range existing {
		if strings.EqualFold(rec.Name, hostname) {
			if strings.EqualFold(rec.Type, "CNAME") && strings.EqualFold(rec.Content, target) && strings.Contains(rec.Comment, ManagedRecordMark) {
				return rec, nil
			}
			return DNSRecord{}, fmt.Errorf("%w: DNS record %s (%s -> %s) already exists and is not managed by Orbix Deploy", core.ErrConflict, rec.Name, rec.Type, rec.Content)
		}
	}

	payload := map[string]any{
		"type":    "CNAME",
		"name":    hostname,
		"content": target,
		"proxied": true,
		"ttl":     1, // Automatic TTL when proxied
		"comment": ManagedRecordMark,
	}
	var created DNSRecord
	createPath := fmt.Sprintf("/zones/%s/dns_records", url.PathEscape(zoneID))
	if err := c.do(ctx, http.MethodPost, createPath, payload, &created); err != nil {
		return DNSRecord{}, err
	}
	return created, nil
}

// DeleteManagedRecord deletes only the specific Orbix-tracked DNS record ID.
func (c *Client) DeleteManagedRecord(ctx context.Context, zoneID, recordID string) error {
	if zoneID == "" || recordID == "" {
		return nil
	}
	path := fmt.Sprintf("/zones/%s/dns_records/%s", url.PathEscape(zoneID), url.PathEscape(recordID))
	var res map[string]any
	return c.do(ctx, http.MethodDelete, path, nil, &res)
}

type TunnelInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Status      string `json:"status"`
	Token       string `json:"token,omitempty"`
	Connections []any  `json:"connections,omitempty"`
}

// CreateTunnel provisions a new remotely-managed Cloudflare Tunnel (config_src = "cloudflare").
func (c *Client) CreateTunnel(ctx context.Context, accountID, name string) (TunnelInfo, error) {
	path := fmt.Sprintf("/accounts/%s/cfd_tunnel", url.PathEscape(accountID))
	payload := map[string]any{
		"name":       name,
		"config_src": "cloudflare",
	}
	var res TunnelInfo
	if err := c.do(ctx, http.MethodPost, path, payload, &res); err != nil {
		return TunnelInfo{}, err
	}
	return res, nil
}

func (c *Client) GetTunnel(ctx context.Context, accountID, tunnelID string) (TunnelInfo, error) {
	path := fmt.Sprintf("/accounts/%s/cfd_tunnel/%s", url.PathEscape(accountID), url.PathEscape(tunnelID))
	var res TunnelInfo
	if err := c.do(ctx, http.MethodGet, path, nil, &res); err != nil {
		return TunnelInfo{}, err
	}
	return res, nil
}

func (c *Client) GetTunnelToken(ctx context.Context, accountID, tunnelID string) (string, error) {
	path := fmt.Sprintf("/accounts/%s/cfd_tunnel/%s/token", url.PathEscape(accountID), url.PathEscape(tunnelID))
	var token string
	if err := c.do(ctx, http.MethodGet, path, nil, &token); err != nil {
		return "", err
	}
	return token, nil
}

type IngressRule struct {
	Hostname string `json:"hostname,omitempty"`
	Service  string `json:"service"`
}

// UpdateTunnelIngress pushes explicit opt-in hostname rules pointing to Caddy's loopback proxy URL.
func (c *Client) UpdateTunnelIngress(ctx context.Context, accountID, tunnelID string, hostnames []string, caddyURL string) error {
	rules := make([]IngressRule, 0, len(hostnames)+1)
	for _, h := range hostnames {
		rules = append(rules, IngressRule{
			Hostname: h,
			Service:  caddyURL,
		})
	}
	rules = append(rules, IngressRule{Service: "http_status:404"})

	path := fmt.Sprintf("/accounts/%s/cfd_tunnel/%s/configurations", url.PathEscape(accountID), url.PathEscape(tunnelID))
	payload := map[string]any{
		"config": map[string]any{
			"ingress": rules,
		},
	}
	var out map[string]any
	return c.do(ctx, http.MethodPut, path, payload, &out)
}

func (c *Client) do(ctx context.Context, method, path string, body any, dst any) error {
	var bodyReader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("marshal cloudflare request: %w", err)
		}
		bodyReader = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bodyReader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.apiToken)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("cloudflare %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return fmt.Errorf("read cloudflare response: %w", err)
	}

	var env apiEnvelope[json.RawMessage]
	if err := json.Unmarshal(respBytes, &env); err != nil {
		return fmt.Errorf("decode cloudflare response (HTTP %d): %w", resp.StatusCode, err)
	}
	if !env.Success || resp.StatusCode >= 400 {
		msg := "cloudflare API error"
		if len(env.Errors) > 0 {
			msg = fmt.Sprintf("[%d] %s", env.Errors[0].Code, env.Errors[0].Message)
		}
		return fmt.Errorf("cloudflare %s %s failed (HTTP %d): %s", method, path, resp.StatusCode, msg)
	}

	if dst != nil && len(env.Result) > 0 {
		if err := json.Unmarshal(env.Result, dst); err != nil {
			return fmt.Errorf("decode cloudflare result: %w", err)
		}
	}
	return nil
}
