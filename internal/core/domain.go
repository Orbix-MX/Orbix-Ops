package core

import (
	"net"
	"regexp"
	"strings"
	"time"
)

type TunnelRouteStatus string

const (
	TunnelRoutePending   TunnelRouteStatus = "pending"
	TunnelRouteActive    TunnelRouteStatus = "active"
	TunnelRouteLocalOnly TunnelRouteStatus = "local_only"
	TunnelRouteError     TunnelRouteStatus = "error"
)

type ExposeMode string

const (
	ExposeCloudflareTunnel ExposeMode = "cloudflare_tunnel"
	ExposeDirectHTTPS      ExposeMode = "direct_https"
	ExposeLocalOnly        ExposeMode = "local_only"
)

type DomainBinding struct {
	ID                 string
	AppID              string
	Hostname           string
	ExposeMode         ExposeMode
	DNSProvider        string // cloudflare, godaddy, manual, or empty
	PublicIP           string
	CloudflareZoneID   string
	CloudflareRecordID string
	TunnelRouteStatus  TunnelRouteStatus
	TLSVerified        bool
	LastError          string
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

var domainLabelRegexp = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// NormalizeAndValidateHostname enforces a valid non-wildcard FQDN (no scheme, port, IP, or localhost).
func NormalizeAndValidateHostname(raw string) (string, error) {
	h := strings.ToLower(strings.TrimSpace(raw))
	h = strings.TrimSuffix(h, ".")

	if h == "" || len(h) > 253 {
		return "", NewValidationError("hostname", "must be a valid FQDN between 1 and 253 characters")
	}
	if strings.ContainsAny(h, ":/\\* \t\r\n") {
		return "", NewValidationError("hostname", "must be an explicit domain name without scheme, port, path, or wildcards")
	}
	if h == "localhost" || strings.HasSuffix(h, ".localhost") || net.ParseIP(h) != nil {
		return "", NewValidationError("hostname", "must be a domain name, not an IP address or localhost")
	}
	labels := strings.Split(h, ".")
	if len(labels) < 2 {
		return "", NewValidationError("hostname", "must contain at least two DNS labels (e.g. agent.example.com)")
	}
	for _, lbl := range labels {
		if !domainLabelRegexp.MatchString(lbl) {
			return "", NewValidationError("hostname", "contains invalid DNS label: "+lbl)
		}
	}
	return h, nil
}
