package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/config"
)

const (
	// mcpWriteTimeout must leave room for the longest follow_logs wait (30 s) plus the response.
	mcpWriteTimeout   = 75 * time.Second
	mcpMaxHeaderBytes = 32 << 10
)

// MCPListener is a running MCP endpoint.
type MCPListener struct {
	server *MCPServer
	http   *http.Server
	addr   net.Addr
	stop   context.CancelFunc
}

// StartMCPListener validates cfg, binds its address and serves in the background. It returns nil
// without an error when the listener is disabled. On error nothing is left running; callers are
// expected to log it and go on without the MCP endpoint.
func StartMCPListener(cfg config.MCPConfig, deps MCPServerDeps) (*MCPListener, error) {
	if !cfg.Enabled {
		return nil, nil
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	deps.AllowedHosts = cfg.AllowedHosts
	deps.TrustProxy = cfg.TrustProxy
	server, err := NewMCPServer(deps)
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		return nil, fmt.Errorf("bind mcp listener (%s): %w", cfg.Addr, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	l := &MCPListener{
		server: server,
		addr:   ln.Addr(),
		stop:   cancel,
		http: &http.Server{
			Handler:           server.Handler(),
			ReadHeaderTimeout: 10 * time.Second,
			WriteTimeout:      mcpWriteTimeout,
			IdleTimeout:       60 * time.Second,
			MaxHeaderBytes:    mcpMaxHeaderBytes,
		},
	}
	go server.Run(ctx)
	go func() {
		if err := l.http.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			server.logger.Error("mcp listener stopped", slog.String("error", err.Error()))
		}
	}()
	return l, nil
}

// Addr is the address the listener is bound to.
func (l *MCPListener) Addr() net.Addr { return l.addr }

// Shutdown ends open reads, closes the listener and writes pending audit events. It must run before
// the database closes. A nil listener is a no-op.
func (l *MCPListener) Shutdown(ctx context.Context) error {
	if l == nil {
		return nil
	}
	l.stop()
	l.server.StopCalls()
	err := l.http.Shutdown(ctx)
	if err != nil {
		_ = l.http.Close()
	}
	l.server.Finish(ctx)
	return err
}
