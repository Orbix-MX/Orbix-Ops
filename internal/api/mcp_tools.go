package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/logs"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
	"github.com/orbix-deploy/orbix-deploy/internal/service"
)

const (
	mcpToolListApps      = "list_log_apps"
	mcpToolGetLogs       = "get_logs"
	mcpToolFollowLogs    = "follow_logs"
	mcpToolDeploymentLog = "get_deployment_log"
)

var mcpToolNames = map[string]struct{}{
	mcpToolListApps: {}, mcpToolGetLogs: {}, mcpToolFollowLogs: {}, mcpToolDeploymentLog: {},
}

// The schemas carry the limits, so the SDK rejects invalid arguments before a handler runs.
const (
	mcpListAppsSchema = `{"type":"object","properties":{},"additionalProperties":false}`

	mcpGetLogsSchema = `{"type":"object","additionalProperties":false,"required":["app"],"properties":{
		"app":{"type":"string","minLength":1,"maxLength":100,"description":"Application name, as returned by list_log_apps"},
		"tail":{"type":"integer","minimum":1,"maximum":500,"default":100,"description":"Return at most this many of the most recent matching entries"},
		"since":{"type":"string","maxLength":64,"description":"Only entries from this moment on: an RFC 3339 time, or an age such as 15m or 2h"},
		"streams":{"type":"array","maxItems":4,"items":{"type":"string","enum":["stdout","stderr","deploy","system"]},"description":"Only these streams; all when omitted"},
		"contains":{"type":"string","maxLength":256,"description":"Only entries whose message contains this exact text (case-sensitive, not a regular expression)"}}}`

	mcpFollowLogsSchema = `{"type":"object","additionalProperties":false,"required":["app"],"properties":{
		"app":{"type":"string","minLength":1,"maxLength":100,"description":"Application name, as returned by list_log_apps"},
		"cursor":{"type":"string","maxLength":128,"description":"Cursor from get_logs or from the previous follow_logs; when omitted, follow from now on"},
		"wait_seconds":{"type":"integer","minimum":0,"maximum":30,"default":25,"description":"How long to wait for the first new entry"},
		"max_entries":{"type":"integer","minimum":1,"maximum":200,"default":100,"description":"Return at most this many entries"}}}`

	mcpDeploymentLogSchema = `{"type":"object","additionalProperties":false,"required":["app","deployment_id"],"properties":{
		"app":{"type":"string","minLength":1,"maxLength":100,"description":"Application name, as returned by list_log_apps"},
		"deployment_id":{"type":"string","minLength":1,"maxLength":100,"description":"Deployment ID, such as last_deployment.id of list_log_apps"},
		"tail":{"type":"integer","minimum":1,"maximum":500,"default":100,"description":"Return at most this many of the most recent entries"}}}`
)

type mcpListAppsInput struct{}

type mcpGetLogsInput struct {
	App      string   `json:"app"`
	Tail     int      `json:"tail"`
	Since    string   `json:"since"`
	Streams  []string `json:"streams"`
	Contains string   `json:"contains"`
}

type mcpFollowLogsInput struct {
	App         string `json:"app"`
	Cursor      string `json:"cursor"`
	WaitSeconds int    `json:"wait_seconds"`
	MaxEntries  int    `json:"max_entries"`
}

type mcpDeploymentLogInput struct {
	App          string `json:"app"`
	DeploymentID string `json:"deployment_id"`
	Tail         int    `json:"tail"`
}

type mcpCallCtxKey struct{}

// mcpCall is what the middleware knows about the running tool call.
type mcpCall struct {
	caller    *mcpCaller
	sessionID string
}

func (s *MCPServer) addTools(server *mcp.Server) {
	addMCPTool(server, mcpToolListApps, "List applications with readable logs", mcpListAppsSchema,
		"List the applications whose logs this token can read, with their process status and last deployment.", s.listLogApps)
	addMCPTool(server, mcpToolGetLogs, "Get recent logs", mcpGetLogsSchema,
		"Get the most recent log entries of an application, oldest first, and a cursor for follow_logs. "+mcpUntrustedNotice, s.getLogs)
	addMCPTool(server, mcpToolFollowLogs, "Follow logs", mcpFollowLogsSchema,
		"Wait for log entries newer than a cursor and return them with the next cursor. Returns as soon as there are entries, "+
			"or empty when the wait ends; call it again with the returned cursor to keep following. "+mcpUntrustedNotice, s.followLogs)
	addMCPTool(server, mcpToolDeploymentLog, "Get a deployment log", mcpDeploymentLogSchema,
		"Get the most recent entries of the log of one deployment, oldest first. "+mcpUntrustedNotice, s.getDeploymentLog)
}

func addMCPTool[In, Out any](server *mcp.Server, name, title, schema, description string, run func(context.Context, *mcpCall, In) (Out, *mcpToolError)) {
	tool := &mcp.Tool{
		Name:        name,
		Title:       title,
		Description: description,
		InputSchema: json.RawMessage(schema),
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: new(false)},
	}
	mcp.AddTool(server, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		var zero Out
		call, ok := ctx.Value(mcpCallCtxKey{}).(*mcpCall)
		if !ok {
			return toolErrorResult(errMCPInternal), zero, nil
		}
		out, failure := run(ctx, call, in)
		if failure != nil {
			return toolErrorResult(failure), zero, nil
		}
		// Set here so that the SDK does not build its own fallback from the entries.
		text, err := mcpText(out)
		if err != nil {
			return toolErrorResult(errMCPInternal), zero, nil
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, out, nil
	})
}

// authorize checks the token and the app flag against current data. It ignores the cancellation of
// ctx because it also decides what to answer when a read was cut.
func (s *MCPServer) authorize(ctx context.Context, call *mcpCall, appRef string) (core.AgentToken, core.Application, *mcpToolError) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), mcpAccessTimeout)
	defer cancel()
	token, err := s.verifyAgain(ctx, call)
	if err != nil {
		return token, core.Application{}, err
	}
	app, getErr := s.apps.Get(ctx, appRef)
	switch {
	case errors.Is(getErr, core.ErrNotFound):
		return token, core.Application{}, errMCPAppNotFound
	case getErr != nil:
		s.logger.Error("mcp could not resolve an application", slog.String("error", getErr.Error()))
		return token, core.Application{}, errMCPInternal
	case token.CanReadLogs(app):
		return token, app, nil
	case token.NamesApp(app.ID) && !app.AgentLogAccess:
		return token, core.Application{}, errMCPAccessDisabled
	default:
		return token, core.Application{}, errMCPAppNotFound
	}
}

func (s *MCPServer) verifyAgain(ctx context.Context, call *mcpCall) (core.AgentToken, *mcpToolError) {
	token, err := call.caller.verify(ctx)
	if err != nil || token.ID != call.caller.token.ID || !token.HasScope(core.ScopeLogsRead) {
		return core.AgentToken{}, errMCPInvalidToken
	}
	return token, nil
}

// readApp runs read with access checked around it. The read is registered as cancellable before the
// deciding check, so a disable or revoke at any point either fails a check or cancels the read, and
// access is checked once more before anything is returned.
func (s *MCPServer) readApp(ctx context.Context, call *mcpCall, tool, appRef string, read func(ctx context.Context, app core.Application) (entries int, failure *mcpToolError)) *mcpToolError {
	_, resolved, failure := s.authorize(ctx, call, appRef)
	if failure != nil {
		return failure
	}
	readCtx, done := s.sessions.BeginRead(ctx, call.sessionID, resolved.ID, tool == mcpToolFollowLogs)
	defer done()

	recheck := func() (core.AgentToken, core.Application, *mcpToolError) {
		token, app, failure := s.authorize(ctx, call, appRef)
		if failure == nil && app.ID != resolved.ID { // the name now belongs to another application
			failure = errMCPAppNotFound
		}
		return token, app, failure
	}
	token, app, failure := recheck()
	if failure != nil {
		return failure
	}
	entries, readFailure := read(readCtx, app)
	if readFailure == nil && readCtx.Err() == nil {
		// Audited before the last check because the insert may block: a withdrawal meanwhile must
		// still cut the answer. At worst the audit counts a read that was not delivered.
		s.audit.read(ctx, token, tool, app, entries)
	}
	if _, _, failure = recheck(); failure != nil {
		return failure
	}
	if failure = cutFailure(readCtx); failure != nil {
		return failure
	}
	if readFailure != nil {
		return readFailure
	}
	s.sessions.RecordAppRead(call.sessionID, app.Name)
	return nil
}

// cutFailure explains why a registered read was cancelled, or returns nil if it was not.
func cutFailure(readCtx context.Context) *mcpToolError {
	if readCtx.Err() == nil {
		return nil
	}
	switch cause := context.Cause(readCtx); {
	case errors.Is(cause, service.ErrAgentDisconnected):
		return errMCPDisconnected
	case errors.Is(cause, service.ErrAgentTokenRevoked):
		return errMCPInvalidToken
	case errors.Is(cause, service.ErrAgentListenerStopped):
		return errMCPStopping
	default:
		return errMCPInterrupted
	}
}

func (s *MCPServer) listLogApps(ctx context.Context, call *mcpCall, _ mcpListAppsInput) (mcpListAppsResult, *mcpToolError) {
	out := mcpListAppsResult{Apps: []mcpAppInfo{}}
	readCtx, done := s.sessions.BeginRead(ctx, call.sessionID, "", false)
	defer done()
	token, apps, failure := s.readableApps(ctx, call)
	if failure != nil {
		return out, failure
	}
	infos := make(map[string]mcpAppInfo, len(apps))
	appReads := make(map[string]context.Context, len(apps))
	for _, app := range apps {
		// Registered per app before the final query, so a disable is seen by one or the other.
		appCtx, appDone := s.sessions.BeginRead(readCtx, call.sessionID, app.ID, false)
		defer appDone()
		appReads[app.ID] = appCtx
		status, _, _ := s.deploys.ObservedState(app.ID)
		info := mcpAppInfo{Name: app.Name, Status: string(status), Running: status == core.ProcessRunning}
		deployments, err := s.deploys.ListDeployments(readCtx, app.ID, 1)
		if cut := cutFailure(readCtx); cut != nil {
			return out, cut
		}
		if err != nil && !errors.Is(err, core.ErrNotFound) {
			s.logger.Error("mcp could not list deployments", slog.String("error", err.Error()))
			return out, errMCPInternal
		}
		if len(deployments) > 0 {
			d := deployments[0]
			info.LastDeployment = &mcpDeploymentInfo{ID: d.ID, Status: string(d.Status), CreatedAt: d.CreatedAt, FinishedAt: d.FinishedAt}
		}
		infos[app.ID] = info
	}
	s.audit.read(ctx, token, mcpToolListApps, core.Application{}, 0)

	// The queries above may block, so only apps that are still readable now are returned.
	if _, apps, failure = s.readableApps(ctx, call); failure != nil {
		return out, failure
	}
	if failure = cutFailure(readCtx); failure != nil {
		return out, failure
	}
	var visible []mcpAppInfo
	for _, app := range apps {
		if info, ok := infos[app.ID]; ok && appReads[app.ID].Err() == nil {
			visible = append(visible, info)
		}
	}
	n := fitItems(out, len(visible), func(i int) any { return visible[i] })
	out.Apps = append(out.Apps, visible[:n]...)
	out.Truncated = n < len(visible)
	return out, nil
}

// readableApps checks the token again and returns the apps whose logs it can read right now.
func (s *MCPServer) readableApps(ctx context.Context, call *mcpCall) (core.AgentToken, []core.Application, *mcpToolError) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), mcpAccessTimeout)
	defer cancel()
	token, failure := s.verifyAgain(ctx, call)
	if failure != nil {
		return token, nil, failure
	}
	all, err := s.apps.List(ctx)
	if err != nil {
		s.logger.Error("mcp could not list applications", slog.String("error", err.Error()))
		return token, nil, errMCPInternal
	}
	return token, slices.DeleteFunc(all, func(app core.Application) bool { return !token.CanReadLogs(app) }), nil
}

func (s *MCPServer) getLogs(ctx context.Context, call *mcpCall, in mcpGetLogsInput) (mcpGetLogsResult, *mcpToolError) {
	var out mcpGetLogsResult
	since, failure := parseSince(in.Since, s.now())
	if failure != nil {
		return out, failure
	}
	failure = s.readApp(ctx, call, mcpToolGetLogs, in.App, func(ctx context.Context, app core.Application) (int, *mcpToolError) {
		found, cursor, err := s.logs.TailWithCursor(ctx, app.ID, in.Tail, func(e logs.Entry) (logs.Entry, bool) {
			if !since.IsZero() && e.Timestamp.Before(since) {
				return e, false
			}
			if len(in.Streams) > 0 && !slices.Contains(in.Streams, e.Stream) {
				return e, false
			}
			// The filter sees the redacted text. Matching the original would let an agent guess a
			// hidden secret piece by piece.
			e.Message = s.logs.AgentText(app.ID, e.Message)
			return e, strings.Contains(e.Message, in.Contains)
		})
		if err != nil {
			return 0, s.readFailure(ctx, err)
		}
		out = mcpGetLogsResult{mcpLogHeader: newLogHeader(app.Name), Cursor: cursor}
		out.Entries, out.Truncated = newestThatFit(out, toLogEntries(found))
		return len(out.Entries), nil
	})
	return out, failure
}

func (s *MCPServer) followLogs(ctx context.Context, call *mcpCall, in mcpFollowLogsInput) (mcpFollowLogsResult, *mcpToolError) {
	var out mcpFollowLogsResult
	wait := time.Duration(in.WaitSeconds) * time.Second
	release, retry, ok := s.limits.startFollow(call.caller.token.ID, wait)
	if !ok {
		return out, rateLimited("too many simultaneous follow_logs calls for this token", retry)
	}
	defer release()

	failure := s.readApp(ctx, call, mcpToolFollowLogs, in.App, func(ctx context.Context, app core.Application) (int, *mcpToolError) {
		waitCtx, cancel := context.WithTimeout(ctx, wait)
		defer cancel()
		batch, err := s.logs.WaitSince(waitCtx, app.ID, in.Cursor, in.MaxEntries)
		if errors.Is(err, logs.ErrInvalidCursor) {
			return 0, errMCPInvalidCursor
		}
		// Running out of time without entries is a normal, empty answer.
		if err != nil && (ctx.Err() != nil || !errors.Is(err, context.DeadlineExceeded)) {
			return 0, s.readFailure(ctx, err)
		}
		entries := make([]mcpLogEntry, 0, len(batch.Entries))
		for _, e := range batch.Entries {
			e.Message = s.logs.AgentText(app.ID, e.Message)
			entries = append(entries, toLogEntry(e))
		}
		out = mcpFollowLogsResult{mcpLogHeader: newLogHeader(app.Name), Cursor: batch.Next, Gap: batch.Gap}
		n := fitItems(out, len(entries), func(i int) any { return entries[i] })
		out.Entries = entries[:n]
		if n < len(entries) {
			// Continue from the last entry delivered; the rest comes with the next call.
			out.Cursor = s.logs.CursorAt(app.ID, batch.Entries[n].Seq-1)
		}
		return n, nil
	})
	return out, failure
}

func (s *MCPServer) getDeploymentLog(ctx context.Context, call *mcpCall, in mcpDeploymentLogInput) (mcpDeploymentLogResult, *mcpToolError) {
	var out mcpDeploymentLogResult
	failure := s.readApp(ctx, call, mcpToolDeploymentLog, in.App, func(ctx context.Context, app core.Application) (int, *mcpToolError) {
		deployment, err := s.deploys.GetDeployment(ctx, in.DeploymentID)
		if errors.Is(err, core.ErrNotFound) || (err == nil && deployment.AppID != app.ID) {
			return 0, errMCPDeploymentNotFound
		}
		if err != nil {
			return 0, s.readFailure(ctx, err)
		}
		// The path is built from the stored ID, never from the argument.
		found, err := s.logs.TailDeploymentFiltered(ctx, deployment.ID, in.Tail, func(e logs.Entry) (logs.Entry, bool) { return e, true })
		if err != nil {
			return 0, s.readFailure(ctx, err)
		}
		for i := range found {
			found[i].Message = s.logs.AgentText(app.ID, found[i].Message)
		}
		out = mcpDeploymentLogResult{mcpLogHeader: newLogHeader(app.Name), DeploymentID: deployment.ID, Status: string(deployment.Status)}
		out.Entries, out.Truncated = newestThatFit(out, toLogEntries(found))
		return len(out.Entries), nil
	})
	return out, failure
}

func (s *MCPServer) readFailure(ctx context.Context, err error) *mcpToolError {
	if ctx.Err() == nil {
		s.logger.Error("mcp log read failed", slog.String("error", err.Error()))
	}
	return errMCPInternal
}

func toLogEntries(entries []logs.Entry) []mcpLogEntry {
	out := make([]mcpLogEntry, 0, len(entries))
	for _, e := range entries {
		out = append(out, toLogEntry(e))
	}
	return out
}

// parseSince accepts an RFC 3339 time or an age such as 15m.
func parseSince(value string, now time.Time) (time.Time, *mcpToolError) {
	if value == "" {
		return time.Time{}, nil
	}
	if at, err := time.Parse(time.RFC3339, value); err == nil {
		return at, nil
	}
	if age, err := time.ParseDuration(value); err == nil && age > 0 {
		return now.Add(-age), nil
	}
	return time.Time{}, invalidArgument("since must be an RFC 3339 time or a positive duration such as 15m")
}
