package service

import (
	"context"

	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

// NginxManager is the consumer-side port for the Linux Nginx bridge
// (implemented by internal/adapter/proxy/nginx). Runtime settings are passed on
// every call so a change made from the web panel applies without restarting
// orbixd. Errors wrap core.ErrConflict (bridge missing, hostname already served
// by a non-Orbix Nginx site, nginx -t failure) or core.ErrValidation.
// Protocol: docs/architecture/nginx-bridge-protocol.md.
type NginxManager interface {
	// Probe checks that the bridge is installed and the privileged helper answers
	// a "probe" request (nginx -t only, no reload, no vhost changes).
	Probe(ctx context.Context, s core.NginxSettings) (core.NginxProbeResult, error)
	// EnsureSite renders, atomically writes and applies the vhost for hostname,
	// rolling back the previous file when validation or reload fails.
	EnsureSite(ctx context.Context, hostname string, s core.NginxSettings) error
	// RemoveSite deletes the Orbix-managed vhost (certificates are kept) and reloads.
	RemoveSite(ctx context.Context, hostname string) error
	// Reconcile regenerates the vhosts of hostnames and removes Orbix-managed
	// vhosts not in the list. It returns per-hostname failures; an empty map
	// means every site applied.
	Reconcile(ctx context.Context, hostnames []string, s core.NginxSettings) (map[string]error, error)
	// Status reports bridge state without triggering the helper.
	Status(ctx context.Context) core.NginxBridgeStatus
}
