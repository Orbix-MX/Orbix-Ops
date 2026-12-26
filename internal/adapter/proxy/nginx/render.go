package nginx

import (
	"fmt"
	"net"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

var hostnamePattern = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
var emailPattern = regexp.MustCompile(`^[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,63}$`)

func normalizeHostname(raw string) (string, error) {
	if strings.ContainsAny(raw, "\r\n") {
		return "", core.NewValidationError("hostname", "must not contain newlines")
	}
	h, err := core.NormalizeAndValidateHostname(raw)
	if err != nil {
		return "", err
	}
	if !hostnamePattern.MatchString(h) {
		return "", core.NewValidationError("hostname", "must match the bridge FQDN format")
	}
	return h, nil
}

func safePath(raw string) bool {
	if raw == "" || strings.ContainsAny(raw, " \t\r\n;{}#$\"'\\") {
		return false
	}
	for _, component := range strings.Split(filepath.ToSlash(raw), "/") {
		if component == ".." {
			return false
		}
	}
	return path.IsAbs(raw) || filepath.IsAbs(raw)
}

func (m *Manager) certificatePath(raw string) (string, error) {
	if !safePath(raw) {
		return "", core.NewValidationError("certificate", "must be an absolute safe path without traversal")
	}
	clean := filepath.Clean(raw)
	for _, root := range m.cfg.AllowedCertDirs {
		if !safePath(root) {
			continue
		}
		rel, err := filepath.Rel(filepath.Clean(root), clean)
		if err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel) {
			return filepath.ToSlash(clean), nil
		}
	}
	return "", core.NewValidationError("certificate", "must be inside an allowed certificate directory")
}

func (m *Manager) validateSettings(s core.NginxSettings) (core.NginxSettings, error) {
	if !s.TLSMode.Valid() {
		return s, core.NewValidationError("tls_mode", "unsupported TLS mode")
	}
	if s.TLSMode == core.NginxTLSCertbot && !emailPattern.MatchString(s.CertbotEmail) {
		return s, core.NewValidationError("certbot_email", "must be a valid email")
	}
	if s.TLSMode == core.NginxTLSWildcard {
		var err error
		if s.WildcardCertPath, err = m.certificatePath(s.WildcardCertPath); err != nil {
			return s, err
		}
		if s.WildcardKeyPath, err = m.certificatePath(s.WildcardKeyPath); err != nil {
			return s, err
		}
	}
	return s, nil
}

const proxyLocation = `    location / {
        proxy_pass http://%s;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection $connection_upgrade_orbix;
        proxy_buffering off;
        proxy_request_buffering off;
        proxy_read_timeout 3600s;
        proxy_send_timeout 3600s;
    }
`

func (m *Manager) render(hostname string, s core.NginxSettings, cert certificate) ([]byte, error) {
	h, err := normalizeHostname(hostname)
	if err != nil {
		return nil, err
	}
	s, err = m.validateSettings(s)
	if err != nil {
		return nil, err
	}
	if !safePath(m.cfg.AcmeWebroot) {
		return nil, core.NewValidationError("acme_webroot", "must be an absolute safe path")
	}
	host, port, err := net.SplitHostPort(m.cfg.UpstreamAddr)
	portNumber, portErr := strconv.Atoi(port)
	if err != nil || net.ParseIP(host) == nil || portErr != nil || portNumber < 1 || portNumber > 65535 || strings.IndexFunc(port, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
		return nil, core.NewValidationError("upstream_addr", "must be an IP address and numeric port")
	}
	if s.TLSMode == core.NginxTLSWildcard {
		cert = certificate{s.WildcardCertPath, s.WildcardKeyPath}
	}
	tls := s.TLSMode != core.NginxTLSNone && cert.CertPath != "" && cert.KeyPath != ""
	if tls {
		if cert.CertPath, err = m.certificatePath(cert.CertPath); err != nil {
			return nil, err
		}
		if cert.KeyPath, err = m.certificatePath(cert.KeyPath); err != nil {
			return nil, err
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Managed by Orbix Deploy. Do not edit: changes are overwritten.\nserver {\n    listen 80;\n    listen [::]:80;\n    server_name %s;\n\n    location ^~ /.well-known/acme-challenge/ {\n        root %s;\n    }\n\n", h, filepath.ToSlash(filepath.Clean(m.cfg.AcmeWebroot)))
	if tls {
		b.WriteString("    location / {\n        return 301 https://$host$request_uri;\n    }\n")
	} else {
		fmt.Fprintf(&b, proxyLocation, m.cfg.UpstreamAddr)
	}
	b.WriteString("}\n")
	if tls {
		fmt.Fprintf(&b, "\nserver {\n    listen 443 ssl;\n    listen [::]:443 ssl;\n    server_name %s;\n\n    ssl_certificate     %s;\n    ssl_certificate_key %s;\n    ssl_protocols TLSv1.2 TLSv1.3;\n\n    client_max_body_size 100m;\n\n", h, cert.CertPath, cert.KeyPath)
		fmt.Fprintf(&b, proxyLocation, m.cfg.UpstreamAddr)
		b.WriteString("}\n")
	}
	return []byte(b.String()), nil
}
