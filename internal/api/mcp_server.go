package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/logs"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
	"github.com/orbix-deploy/orbix-deploy/internal/service"
)

const (
	mcpPath              = "/mcp"
	mcpMaxBodyBytes      = 64 << 10
	mcpMaxRequestIDBytes = 128 // echoed in the response, inside the space of mcpEnvelopeBytes
	mcpBodyReadTimeout   = 10 * time.Second
	mcpStreamKeepAlive   = 10 * time.Second
	mcpSessionIdle       = 30 * time.Minute
	mcpAccessTimeout     = 5 * time.Second
	mcpJanitorInterval   = 15 * time.Second
	mcpCloseGrace        = 250 * time.Millisecond
	mcpAgentTokenPrefix  = "orbx_agt_"
	mcpProtocolHeader    = "Mcp-Protocol-Version"
	mcpSessionlessSince  = "2026-07-28" // first protocol version without sessions
	mcpCallerKey         = "orbix_caller"
	mcpMethodInitialize  = "initialize"
	mcpMethodCallTool    = "tools/call"
	mcpMethodSubscribe   = "subscriptions/listen"
	mcpInvalidTokenError = "invalid or expired agent token"
)

// MCPApps resolves the applications an agent asks for.
type MCPApps interface {
	Get(ctx context.Context, idOrName string) (core.Application, error)
	List(ctx context.Context) ([]core.Application, error)
}

// MCPDeployments provides the deployment data exposed to agents.
type MCPDeployments interface {
	ListDeployments(ctx context.Context, appIDOrName string, limit int64) ([]core.Deployment, error)
	GetDeployment(ctx context.Context, deploymentID string) (core.Deployment, error)
	ObservedState(appID string) (core.ProcessStatus, int, int)
}

type MCPServerDeps struct {
	Verifier     service.AgentTokenVerifier
	Sessions     *service.AgentSessionRegistry
	Apps         MCPApps
	Deployments  MCPDeployments
	Logs         *logs.Manager
	Audit        service.AuditRecorder
	AllowedHosts []string // accepted Host names besides loopback
	TrustProxy   bool
	Logger       *slog.Logger
	Now          func() time.Time
}

// MCPServer is the read-only log surface for AI agents. It shares nothing with the Admin API: it
// has its own credentials and mounts no /api/v1 route.
type MCPServer struct {
	verifier   service.AgentTokenVerifier
	sessions   *service.AgentSessionRegistry
	apps       MCPApps
	deploys    MCPDeployments
	logs       *logs.Manager
	audit      *mcpAuditor
	limits     *mcpLimiter
	hosts      map[string]struct{}
	trustProxy bool
	logger     *slog.Logger
	now        func() time.Time
	handler    http.Handler

	mu       sync.Mutex
	stopping bool
	calls    sync.WaitGroup
}

// mcpCaller is the authenticated agent behind an HTTP request.
type mcpCaller struct {
	token      core.AgentToken
	remoteAddr string
	// verify checks the same credential again. It keeps the raw token out of any printable struct.
	verify func(ctx context.Context) (core.AgentToken, error)
}

func NewMCPServer(deps MCPServerDeps) (*MCPServer, error) {
	if deps.Verifier == nil || deps.Sessions == nil || deps.Apps == nil || deps.Deployments == nil || deps.Logs == nil || deps.Audit == nil {
		return nil, errors.New("mcp server: missing dependency")
	}
	if deps.Logger == nil {
		deps.Logger = slog.Default()
	}
	if deps.Now == nil {
		deps.Now = time.Now
	}
	s := &MCPServer{
		verifier:   deps.Verifier,
		sessions:   deps.Sessions,
		apps:       deps.Apps,
		deploys:    deps.Deployments,
		logs:       deps.Logs,
		audit:      newMCPAuditor(deps.Audit, deps.Logger, deps.Now),
		limits:     newMCPLimiter(deps.Now),
		hosts:      map[string]struct{}{"127.0.0.1": {}, "localhost": {}, "::1": {}},
		trustProxy: deps.TrustProxy,
		logger:     deps.Logger,
		now:        deps.Now,
	}
	for _, h := range deps.AllowedHosts {
		if host := normalizeHost(h); host != "" {
			s.hosts[host] = struct{}{}
		}
	}

	server := mcp.NewServer(&mcp.Implementation{Name: "orbix-logs", Title: "Orbix Deploy logs", Version: core.Version}, &mcp.ServerOptions{
		Instructions: mcpInstructions,
		// Nothing is pushed to clients: no log messages and no list changes.
		Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}},
	})
	s.addTools(server)
	server.AddReceivingMiddleware(s.receive)

	getServer := func(*http.Request) *mcp.Server { return server }
	// The SDK serves protocol versions with and without sessions from different modes. Its own
	// localhost protection would reject allowed_hosts behind a local proxy; hostGuard replaces it.
	stateful := mcp.NewStreamableHTTPHandler(getServer, &mcp.StreamableHTTPOptions{
		SessionTimeout:             mcpSessionIdle,
		MaxRequestBodyBytes:        mcpMaxBodyBytes,
		StreamKeepAlive:            mcpStreamKeepAlive,
		DisableLocalhostProtection: true,
	})
	sessionless := mcp.NewStreamableHTTPHandler(getServer, &mcp.StreamableHTTPOptions{
		Stateless:                    true,
		PropagateRequestCancellation: true,
		MaxRequestBodyBytes:          mcpMaxBodyBytes,
		StreamKeepAlive:              mcpStreamKeepAlive,
		DisableLocalhostProtection:   true,
	})
	protocol := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(mcpProtocolHeader) >= mcpSessionlessSince {
			sessionless.ServeHTTP(w, r)
			return
		}
		stateful.ServeHTTP(w, r)
	})

	// RequireBearerToken binds MCP sessions to TokenInfo.UserID, which is the agent token ID.
	requireToken := auth.RequireBearerToken(s.verifyBearer, &auth.RequireBearerTokenOptions{Scopes: []string{core.ScopeLogsRead}})
	mux := http.NewServeMux()
	mux.Handle(mcpPath, requireToken(limitMCPRequest(protocol)))
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "this listener only serves "+mcpPath, "")
	})
	s.handler = s.hostGuard(mux)
	return s, nil
}

func (s *MCPServer) Handler() http.Handler { return s.handler }

// hostGuard blocks DNS rebinding and cross-origin browser requests.
func (s *MCPServer) hostGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := s.hosts[normalizeHost(r.Host)]; !ok {
			writeError(w, http.StatusForbidden, "forbidden_host", "request Host header is not allowed on the MCP listener", "")
			return
		}
		for _, origin := range r.Header.Values("Origin") {
			if !s.allowedOrigin(origin) {
				writeError(w, http.StatusForbidden, "forbidden_origin", "request Origin is not allowed on the MCP listener", "")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *MCPServer) allowedOrigin(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return false
	}
	_, ok := s.hosts[strings.ToLower(u.Hostname())]
	return ok
}

// verifyBearer adapts AgentTokenVerifier to the SDK. Every failure is reported as the same 401.
func (s *MCPServer) verifyBearer(ctx context.Context, raw string, r *http.Request) (*auth.TokenInfo, error) {
	caller := &mcpCaller{remoteAddr: clientIP(r, s.trustProxy)}
	caller.verify = func(ctx context.Context) (core.AgentToken, error) {
		// Anything that is not an agent token, such as the admin token, never reaches the verifier.
		if !strings.HasPrefix(raw, mcpAgentTokenPrefix) {
			return core.AgentToken{}, errors.New("not an agent token")
		}
		token, err := s.verifier.VerifyAgentToken(ctx, raw)
		if err != nil {
			return core.AgentToken{}, err
		}
		if token.ID == "" || !token.ActiveAt(s.now()) {
			return core.AgentToken{}, errors.New("agent token is not active")
		}
		return token, nil
	}
	token, err := caller.verify(ctx)
	if err != nil {
		// The error text comes from outside this package and is not logged: it could quote the token.
		s.logger.Info("mcp authentication failed", slog.String("remote_addr", caller.remoteAddr))
		return nil, mcpAuthError{}
	}
	caller.token = token
	return &auth.TokenInfo{
		UserID:     token.ID,
		Scopes:     token.Scopes,
		Expiration: token.ExpiresAt,
		Extra:      map[string]any{mcpCallerKey: caller},
	}, nil
}

type mcpAuthError struct{}

func (mcpAuthError) Error() string { return mcpInvalidTokenError }
func (mcpAuthError) Unwrap() error { return auth.ErrInvalidToken }

// limitMCPRequest reads the whole body with a size and time limit. The read deadline cannot be a
// server-wide ReadTimeout because it would also cut a follow_logs that is waiting for entries.
func limitMCPRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost, http.MethodDelete:
		default:
			// The GET stream is optional in the protocol, and this server never pushes messages.
			w.Header().Set("Allow", "POST, DELETE")
			writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST or DELETE", "")
			return
		}
		rc := http.NewResponseController(w)
		_ = rc.SetReadDeadline(time.Now().Add(mcpBodyReadTimeout))
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, mcpMaxBodyBytes))
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				writeError(w, http.StatusRequestEntityTooLarge, "body_too_large", "request body is too large", "")
				return
			}
			writeError(w, http.StatusBadRequest, "invalid_body", "could not read the request body", "")
			return
		}
		_ = rc.SetReadDeadline(time.Time{})
		if msg := checkMCPBody(body); msg != "" {
			writeError(w, http.StatusBadRequest, "invalid_request", msg, "")
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		next.ServeHTTP(w, r)
	})
}

// checkMCPBody rejects what would let one HTTP response exceed the size limit: batches, whose
// answers are sent together, and long request IDs, which the response repeats. It looks at every
// spelling and repetition of "id" because parsers differ on which one counts. Anything else that
// is malformed is left for the SDK to report.
func checkMCPBody(body []byte) string {
	if bytes.HasPrefix(bytes.TrimSpace(body), []byte("[")) {
		return "JSON-RPC batches are not supported"
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	if start, err := dec.Token(); err != nil || start != json.Delim('{') {
		return ""
	}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return "malformed JSON"
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return "malformed JSON"
		}
		if name, _ := key.(string); strings.EqualFold(name, "id") && len(value) > mcpMaxRequestIDBytes {
			return "the JSON-RPC id is too long"
		}
	}
	return ""
}

// receive runs for every MCP message: it tracks the agent session and guards tool calls.
func (s *MCPServer) receive(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (res mcp.Result, err error) {
		caller := callerOf(req)
		if caller == nil {
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidRequest, Message: "unauthenticated request"}
		}
		activity := service.AgentCall{
			TokenID:    caller.token.ID,
			TokenName:  caller.token.Name,
			RemoteAddr: caller.remoteAddr,
		}
		if info := clientInfoOf(req); info != nil {
			activity.ClientName = info.Name
			activity.ClientVersion = info.Version
		}
		session, _ := req.GetSession().(*mcp.ServerSession)

		switch method {
		case mcpMethodCallTool:
			call, _ := req.(*mcp.CallToolRequest)
			if call == nil || call.Params == nil {
				return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "missing tool call parameters"}
			}
			return s.callTool(ctx, caller, activity, session, call, next)
		case mcpMethodInitialize:
			res, err = next(ctx, method, req)
			if err == nil && session != nil && session.ID() != "" {
				s.trackMCPSession(activity, session)
			}
			return res, err
		case mcpMethodSubscribe:
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeMethodNotFound, Message: "subscriptions are not supported"}
		default:
			s.touch(activity, session)
			return next(ctx, method, req)
		}
	}
}

func (s *MCPServer) callTool(ctx context.Context, caller *mcpCaller, activity service.AgentCall, session *mcp.ServerSession, req *mcp.CallToolRequest, next mcp.MethodHandler) (res mcp.Result, err error) {
	if !s.enter() {
		return toolErrorResult(errMCPStopping), nil
	}
	defer s.calls.Done()
	if retry, ok := s.limits.allowCall(caller.token.ID); !ok {
		return toolErrorResult(rateLimited("too many calls for this token", retry)), nil
	}

	tool := req.Params.Name
	if _, known := mcpToolNames[tool]; known {
		activity.Tool = tool
	}
	call := &mcpCall{caller: caller, sessionID: s.touch(activity, session)}
	// Tool handlers run on goroutines of the SDK, where a panic would take orbixd down.
	defer func() {
		if p := recover(); p != nil {
			s.logger.Error("mcp tool panicked", slog.String("tool", activity.Tool))
			res, err = toolErrorResult(errMCPInternal), nil
		}
	}()
	res, err = next(context.WithValue(ctx, mcpCallCtxKey{}, call), mcpMethodCallTool, req)
	if out, ok := res.(*mcp.CallToolResult); ok && err == nil && out != nil && out.IsError {
		return structuredToolError(out), nil
	}
	return res, err
}

func (s *MCPServer) touch(activity service.AgentCall, session *mcp.ServerSession) string {
	id := s.sessions.Touch(activity)
	if session != nil {
		s.sessions.UseMCPSession(session.ID())
	}
	return id
}

func (s *MCPServer) trackMCPSession(activity service.AgentCall, session *mcp.ServerSession) {
	id := session.ID()
	s.sessions.AttachMCPSession(activity, service.AgentMCPSession{ID: id, Close: func() {
		// Open reads were cancelled already. Closing at once would drop the answer that tells the
		// agent why its call ended.
		time.Sleep(mcpCloseGrace)
		_ = session.Close()
	}})
	go func() {
		_ = session.Wait() // ends on DELETE, idle timeout or Close
		s.sessions.DetachMCPSession(id)
	}()
}

func callerOf(req mcp.Request) *mcpCaller {
	extra := req.GetExtra()
	if extra == nil || extra.TokenInfo == nil {
		return nil
	}
	caller, _ := extra.TokenInfo.Extra[mcpCallerKey].(*mcpCaller)
	return caller
}

func clientInfoOf(req mcp.Request) *mcp.Implementation {
	if init, ok := req.(*mcp.ServerRequest[*mcp.InitializeParams]); ok && init.Params != nil {
		return init.Params.ClientInfo
	}
	if r, ok := req.(interface{ ClientInfo() *mcp.Implementation }); ok {
		return r.ClientInfo()
	}
	return nil
}

// enter registers a running tool call, or reports false when the server is stopping.
func (s *MCPServer) enter() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopping {
		return false
	}
	s.calls.Add(1)
	return true
}

// Run does periodic maintenance until ctx ends.
func (s *MCPServer) Run(ctx context.Context) {
	ticker := time.NewTicker(mcpJanitorInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.Maintain(ctx)
		}
	}
}

// Maintain expires idle sessions, writes the grouped audit events that are due and releases the
// memory of tokens and apps no longer in use.
func (s *MCPServer) Maintain(ctx context.Context) {
	s.sessions.Expire()
	s.audit.flushDue(ctx)
	s.limits.prune()

	apps, err := s.apps.List(ctx)
	if err != nil {
		return // keep every buffer: without the list there is no telling which app was deleted
	}
	known := make(map[string]struct{}, len(apps))
	for _, app := range apps {
		known[app.ID] = struct{}{}
	}
	s.logs.ReleaseLiveExcept(func(id string) bool { _, ok := known[id]; return ok })
}

// StopCalls ends open reads and sessions, and rejects new calls.
func (s *MCPServer) StopCalls() {
	s.mu.Lock()
	s.stopping = true
	s.mu.Unlock()
	s.sessions.Stop()
}

// Finish waits for running calls (up to ctx) and writes the audit events still grouped in memory.
func (s *MCPServer) Finish(ctx context.Context) {
	done := make(chan struct{})
	go func() {
		s.calls.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
	s.audit.close(context.WithoutCancel(ctx))
}
