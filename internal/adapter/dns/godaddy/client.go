package godaddy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

const DefaultBaseURL = "https://api.godaddy.com/v1"

// Client implements GoDaddy DNS REST API v1 (Authorization: sso-key <key>:<secret>).
type Client struct {
	baseURL    string
	apiKey     string
	apiSecret  string
	httpClient *http.Client
}

func NewClient(apiKey, apiSecret string) *Client {
	return NewClientWithBaseURL(DefaultBaseURL, apiKey, apiSecret)
}

func NewClientWithBaseURL(baseURL, apiKey, apiSecret string) *Client {
	return &Client{
		baseURL:    strings.TrimRight(baseURL, "/"),
		apiKey:     apiKey,
		apiSecret:  apiSecret,
		httpClient: &http.Client{Timeout: 20 * time.Second},
	}
}

type DNSRecord struct {
	Type string `json:"type"`
	Name string `json:"name"`
	Data string `json:"data"`
	TTL  int    `json:"ttl"`
}

func (c *Client) VerifyCredentials(ctx context.Context) error {
	var domains []map[string]any
	return c.do(ctx, http.MethodGet, "/domains?limit=1", nil, &domains)
}

// ResolveDomainSplit walks DNS labels from most-specific to root to find the registered
// GoDaddy domain and returns (rootDomain, relativeRecordName).
// Example: "argos.example.com" -> ("example.com", "argos"); "example.com" -> ("example.com", "@").
func (c *Client) ResolveDomainSplit(ctx context.Context, hostname string) (string, string, error) {
	clean := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(hostname), "."))
	labels := strings.Split(clean, ".")
	if len(labels) < 2 {
		return "", "", core.NewValidationError("hostname", "invalid hostname for GoDaddy domain lookup")
	}

	for i := 0; i <= len(labels)-2; i++ {
		candidate := strings.Join(labels[i:], ".")
		var info map[string]any
		err := c.do(ctx, http.MethodGet, "/domains/"+url.PathEscape(candidate), nil, &info)
		if err == nil {
			rel := "@"
			if i > 0 {
				rel = strings.Join(labels[:i], ".")
			}
			return candidate, rel, nil
		}
	}
	return "", "", fmt.Errorf("%w: no active GoDaddy domain found matching %q (note: GoDaddy Production API requires eligible account permissions)", core.ErrNotFound, hostname)
}

// EnsureARecord creates or verifies an A record pointing to publicIP without overwriting
// conflicting existing A records owned outside Orbix.
func (c *Client) EnsureARecord(ctx context.Context, rootDomain, recordName, publicIP string) error {
	if net.ParseIP(publicIP) == nil {
		return core.NewValidationError("public_ip", "must be a valid IPv4 address")
	}

	var existing []DNSRecord
	getPath := fmt.Sprintf("/domains/%s/records/A/%s", url.PathEscape(rootDomain), url.PathEscape(recordName))
	if err := c.do(ctx, http.MethodGet, getPath, nil, &existing); err == nil && len(existing) > 0 {
		for _, r := range existing {
			if r.Data == publicIP {
				return nil
			}
		}
		return fmt.Errorf("%w: GoDaddy A record %s.%s already points to %s; remove or update it manually to avoid overwriting unmanaged DNS", core.ErrConflict, recordName, rootDomain, existing[0].Data)
	}

	records := []DNSRecord{
		{
			Type: "A",
			Name: recordName,
			Data: publicIP,
			TTL:  600,
		},
	}
	putPath := fmt.Sprintf("/domains/%s/records/A/%s", url.PathEscape(rootDomain), url.PathEscape(recordName))
	return c.do(ctx, http.MethodPut, putPath, records, nil)
}

func (c *Client) DeleteARecord(ctx context.Context, rootDomain, recordName string) error {
	if rootDomain == "" || recordName == "" {
		return nil
	}
	delPath := fmt.Sprintf("/domains/%s/records/A/%s", url.PathEscape(rootDomain), url.PathEscape(recordName))
	return c.do(ctx, http.MethodDelete, delPath, nil, nil)
}

// DetectPublicIP queries api.ipify.org for the host's current egress IPv4 address.
func DetectPublicIP(ctx context.Context) (string, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, "https://api.ipify.org", nil)
	if err != nil {
		return "", err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 128))
	if err != nil {
		return "", err
	}
	ip := strings.TrimSpace(string(raw))
	if net.ParseIP(ip) == nil {
		return "", fmt.Errorf("unexpected public IP response %q", ip)
	}
	return ip, nil
}

func (c *Client) do(ctx context.Context, method, path string, body any, dst any) error {
	var bodyReader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("marshal godaddy request: %w", err)
		}
		bodyReader = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bodyReader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", fmt.Sprintf("sso-key %s:%s", c.apiKey, c.apiSecret))
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("godaddy %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return fmt.Errorf("read godaddy response: %w", err)
	}

	if resp.StatusCode >= 400 {
		var apiErr struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		_ = json.Unmarshal(respBytes, &apiErr)
		msg := apiErr.Message
		if msg == "" {
			msg = strings.TrimSpace(string(respBytes))
		}
		return fmt.Errorf("godaddy %s %s failed (HTTP %d %s): %s", method, path, resp.StatusCode, apiErr.Code, msg)
	}

	if dst != nil && len(respBytes) > 0 {
		if err := json.Unmarshal(respBytes, dst); err != nil {
			return fmt.Errorf("decode godaddy response: %w", err)
		}
	}
	return nil
}
