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
	// ExposeNginxHTTPS publishes the hostname through the server's existing Nginx
	// (public :80/:443 + TLS), which proxies to the embedded Caddy edge on loopback.
	ExposeNginxHTTPS ExposeMode = "nginx_https"
)

// NginxTLSMode selects how Orbix-managed Nginx vhosts obtain TLS.
type NginxTLSMode string

const (
	NginxTLSNone     NginxTLSMode = "none"     // HTTP only
	NginxTLSCertbot  NginxTLSMode = "certbot"  // certbot certonly --webroot (HTTP-01)
	NginxTLSWildcard NginxTLSMode = "wildcard" // existing certificate referenced by path
)

// Valid reports whether m is one of the supported TLS modes.
func (m NginxTLSMode) Valid() bool {
	switch m {
	case NginxTLSNone, NginxTLSCertbot, NginxTLSWildcard:
		return true
	}
	return false
}

// NginxSettings are the runtime-editable Nginx bridge settings (persisted in
// system_settings, editable from the web panel and CLI). Paths owned by the
// installer live in config.NginxConfig and are never accepted from the API.
type NginxSettings struct {
	Enabled          bool
	TLSMode          NginxTLSMode
	CertbotEmail     string
	WildcardCertPath string
	WildcardKeyPath  string
}

// NginxProbeResult is what the privileged helper reports for a "probe" request.
type NginxProbeResult struct {
	NginxVersion     string
	CertbotFound     bool
	WildcardReadable bool
}

// NginxBridgeStatus is the bridge state observed without triggering the helper.
type NginxBridgeStatus struct {
	Supported       bool // false on non-Linux hosts
	BridgeInstalled bool // sites dir present and the helper has answered at least once
	ReloadMode      string
	SitesDir        string
	ManagedSites    []string
	LastReloadAt    time.Time
	LastError       string
}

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
