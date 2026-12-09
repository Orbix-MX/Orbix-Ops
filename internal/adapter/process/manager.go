package process

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	gproc "github.com/shirou/gopsutil/v4/process"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/logs"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

const DefaultShutdownGrace = 5 * time.Second

type StartRequest struct {
	AppID         string
	DeploymentID  string
	Port          int
	RestartPolicy core.RestartPolicy
	Spec          core.LaunchSpec
	OnStateChange func(inst core.ProcessInstance)
}

type managedProcess struct {
	mu           sync.Mutex
	id           string
	appID        string
	deploymentID string
	port         int
	policy       core.RestartPolicy
	spec         core.LaunchSpec
	onState      func(core.ProcessInstance)

	pid          int
	status       core.ProcessStatus
	restartCount int
	startedAt    time.Time
	stoppedAt    *time.Time

	stopRequested bool
	stopCh        chan struct{}
	exitedCh      chan struct{}
	cmd           *exec.Cmd
	osHandle      *osHandle
}

func (mp *managedProcess) snapshot() core.ProcessInstance {
	mp.mu.Lock()
	defer mp.mu.Unlock()
	return core.ProcessInstance{
		ID:           mp.id,
		AppID:        mp.appID,
		DeploymentID: mp.deploymentID,
		PID:          mp.pid,
		Port:         mp.port,
		Status:       mp.status,
		RestartCount: mp.restartCount,
		StartedAt:    mp.startedAt,
		StoppedAt:    mp.stoppedAt,
	}
}

// Manager supervises native OS process trees across Windows and Linux.
type Manager struct {
	logs   *logs.Manager
	logger *slog.Logger

	mu        sync.RWMutex
	instances map[string]*managedProcess // instanceID -> process
	active    map[string]string          // appID -> active instanceID
}

func NewManager(logMgr *logs.Manager, logger *slog.Logger) *Manager {
	if logger == nil {
		logger = slog.Default()
	}
	return &Manager{
		logs:      logMgr,
		logger:    logger,
		instances: make(map[string]*managedProcess),
		active:    make(map[string]string),
	}
}

// Start launches a supervised process tree (candidate or active). Call Promote
// to mark it as the app's primary active instance after health checks pass.
func (m *Manager) Start(ctx context.Context, req StartRequest) (core.ProcessInstance, error) {
	if req.Spec.Command == "" {
		return core.ProcessInstance{}, fmt.Errorf("launch spec command is required")
	}
	if req.RestartPolicy == "" {
		req.RestartPolicy = core.RestartOnFailure
	}

	mp := &managedProcess{
		id:           uuid.NewString(),
		appID:        req.AppID,
		deploymentID: req.DeploymentID,
		port:         req.Port,
		policy:       req.RestartPolicy,
		spec:         req.Spec,
		onState:      req.OnStateChange,
		status:       core.ProcessStarting,
		startedAt:    time.Now().UTC(),
		stopCh:       make(chan struct{}),
		exitedCh:     make(chan struct{}),
	}

	cmd, osH, waitDone, err := m.spawnOnce(mp)
	if err != nil {
		return core.ProcessInstance{}, err
	}

	mp.mu.Lock()
	mp.cmd = cmd
	mp.osHandle = osH
	mp.pid = cmd.Process.Pid
	mp.status = core.ProcessRunning
	mp.mu.Unlock()

	m.mu.Lock()
	m.instances[mp.id] = mp
	m.mu.Unlock()

	snap := mp.snapshot()
	if mp.onState != nil {
		mp.onState(snap)
	}

	go m.supervise(mp, waitDone)
	return snap, nil
}

// Promote sets instanceID as the active running instance for appID and returns
// the previously active instance ID (if any) so the caller can stop it gracefully.
func (m *Manager) Promote(appID, instanceID string) (previousInstanceID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	prev := m.active[appID]
	m.active[appID] = instanceID
	if prev == instanceID {
		return ""
	}
	return prev
}

// ActiveInstance returns the currently active process instance for appID, if any.
func (m *Manager) ActiveInstance(appID string) (core.ProcessInstance, bool) {
	m.mu.RLock()
	instID, ok := m.active[appID]
	if !ok {
		m.mu.RUnlock()
		return core.ProcessInstance{}, false
	}
	mp, exists := m.instances[instID]
	m.mu.RUnlock()
	if !exists {
		return core.ProcessInstance{}, false
	}
	return mp.snapshot(), true
}

// ActivePorts returns the set of ports currently held by managed processes.
func (m *Manager) ActivePorts() map[int]bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	ports := make(map[int]bool)
	for _, mp := range m.instances {
		snap := mp.snapshot()
		if snap.Status == core.ProcessRunning || snap.Status == core.ProcessStarting {
			if snap.Port > 0 {
				ports[snap.Port] = true
			}
		}
	}
	return ports
}

// Stop terminates a specific supervised process tree cleanly.
func (m *Manager) Stop(ctx context.Context, instanceID string, grace time.Duration) error {
	if grace <= 0 {
		grace = DefaultShutdownGrace
	}

	m.mu.RLock()
	mp, ok := m.instances[instanceID]
	m.mu.RUnlock()
	if !ok {
		return nil
	}

	mp.mu.Lock()
	if !mp.stopRequested {
		mp.stopRequested = true
		mp.status = core.ProcessStopping
		close(mp.stopCh)
	}
	mp.mu.Unlock()

	select {
	case <-mp.exitedCh:
	case <-time.After(grace + 5*time.Second):
	case <-ctx.Done():
		return ctx.Err()
	}

	m.mu.Lock()
	if m.active[mp.appID] == instanceID {
		delete(m.active, mp.appID)
	}
	delete(m.instances, instanceID)
	m.mu.Unlock()
	return nil
}

// StopApp stops the currently active instance for an application.
func (m *Manager) StopApp(ctx context.Context, appID string, grace time.Duration) error {
	m.mu.RLock()
	instID := m.active[appID]
	m.mu.RUnlock()
	if instID == "" {
		return nil
	}
	return m.Stop(ctx, instID, grace)
}

// ShutdownAll gracefully stops every supervised process tree when orbixd exits.
func (m *Manager) ShutdownAll(ctx context.Context) {
	m.mu.RLock()
	ids := make([]string, 0, len(m.instances))
	for id := range m.instances {
		ids = append(ids, id)
	}
	m.mu.RUnlock()

	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Add(1)
		go func(instID string) {
			defer wg.Done()
			_ = m.Stop(ctx, instID, DefaultShutdownGrace)
		}(id)
	}
	wg.Wait()
}

// Metrics inspects real OS CPU and RSS memory usage for the active process of appID.
func (m *Manager) Metrics(ctx context.Context, appID string) (core.ProcessMetrics, bool) {
	inst, ok := m.ActiveInstance(appID)
	if !ok {
		return core.ProcessMetrics{}, false
	}

	out := core.ProcessMetrics{
		AppID:        inst.AppID,
		DeploymentID: inst.DeploymentID,
		PID:          inst.PID,
		Port:         inst.Port,
		Status:       inst.Status,
		RestartCount: inst.RestartCount,
	}
	if inst.Status == core.ProcessRunning {
		out.UptimeSec = int64(time.Since(inst.StartedAt).Seconds())
		if inst.PID > 0 {
			if gp, err := gproc.NewProcessWithContext(ctx, int32(inst.PID)); err == nil {
				if cpuPct, err := gp.CPUPercentWithContext(ctx); err == nil {
					out.CPUPercent = cpuPct
				}
				if memInfo, err := gp.MemoryInfoWithContext(ctx); err == nil && memInfo != nil {
					out.MemoryBytes = memInfo.RSS
				}
			}
		}
	}
	return out, true
}

func (m *Manager) spawnOnce(mp *managedProcess) (*exec.Cmd, *osHandle, <-chan error, error) {
	cmd := exec.Command(mp.spec.Command, mp.spec.Args...)
	cmd.Dir = mp.spec.WorkDir
	cmd.Env = mergeEnv(mp.spec.Env)
	configureProcessTree(cmd)

	var stdoutWriter, stderrWriter interface {
		Write([]byte) (int, error)
		Close() error
	}
	if m.logs != nil {
		stdoutWriter = m.logs.NewStreamWriter(mp.appID, "stdout", "")
		stderrWriter = m.logs.NewStreamWriter(mp.appID, "stderr", "")
		cmd.Stdout = stdoutWriter
		cmd.Stderr = stderrWriter
	}

	if err := cmd.Start(); err != nil {
		if stdoutWriter != nil {
			_ = stdoutWriter.Close()
			_ = stderrWriter.Close()
		}
		return nil, nil, nil, fmt.Errorf("start process %q: %w", mp.spec.Command, err)
	}

	osH, err := attachProcessTree(cmd)
	if err != nil {
		m.logger.Warn("failed to attach process tree handle; falling back to direct pid control",
			slog.String("app_id", mp.appID),
			slog.Int("pid", cmd.Process.Pid),
			slog.String("error", err.Error()),
		)
	}

	waitDone := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		if stdoutWriter != nil {
			_ = stdoutWriter.Close()
			_ = stderrWriter.Close()
		}
		waitDone <- err
		close(waitDone)
	}()

	return cmd, osH, waitDone, nil
}

func (m *Manager) supervise(mp *managedProcess, waitDone <-chan error) {
	defer close(mp.exitedCh)

	backoff := 1 * time.Second
	const maxBackoff = 30 * time.Second
	lastStart := time.Now()

	for {
		var exitErr error
		select {
		case <-mp.stopCh:
			mp.mu.Lock()
			cmd := mp.cmd
			osH := mp.osHandle
			mp.mu.Unlock()

			doneSignal := make(chan struct{})
			go func() {
				<-waitDone
				close(doneSignal)
			}()
			terminateProcessTree(cmd, osH, doneSignal, DefaultShutdownGrace)

			now := time.Now().UTC()
			mp.mu.Lock()
			mp.status = core.ProcessStopped
			mp.stoppedAt = &now
			mp.osHandle = nil
			mp.mu.Unlock()
			if mp.onState != nil {
				mp.onState(mp.snapshot())
			}
			return

		case exitErr = <-waitDone:
			mp.mu.Lock()
			cleanupOSHandle(mp.osHandle)
			mp.osHandle = nil
			stopReq := mp.stopRequested
			mp.mu.Unlock()

			if stopReq {
				now := time.Now().UTC()
				mp.mu.Lock()
				mp.status = core.ProcessStopped
				mp.stoppedAt = &now
				mp.mu.Unlock()
				if mp.onState != nil {
					mp.onState(mp.snapshot())
				}
				return
			}
		}

		// Reset backoff if the process ran stably for at least 60 seconds.
		if time.Since(lastStart) >= 60*time.Second {
			backoff = 1 * time.Second
		}

		shouldRestart := false
		switch mp.policy {
		case core.RestartAlways:
			shouldRestart = true
		case core.RestartOnFailure:
			shouldRestart = exitErr != nil
		case core.RestartNever:
			shouldRestart = false
		}

		if !shouldRestart {
			now := time.Now().UTC()
			mp.mu.Lock()
			if exitErr != nil {
				mp.status = core.ProcessCrashed
			} else {
				mp.status = core.ProcessStopped
			}
			mp.stoppedAt = &now
			mp.mu.Unlock()
			if mp.onState != nil {
				mp.onState(mp.snapshot())
			}
			return
		}

		if m.logs != nil {
			m.logs.Append(mp.appID, "system", fmt.Sprintf("process exited (%v); restarting in %s", exitErr, backoff), "")
		}

		mp.mu.Lock()
		mp.status = core.ProcessCrashed
		mp.mu.Unlock()
		if mp.onState != nil {
			mp.onState(mp.snapshot())
		}

		select {
		case <-mp.stopCh:
			now := time.Now().UTC()
			mp.mu.Lock()
			mp.status = core.ProcessStopped
			mp.stoppedAt = &now
			mp.mu.Unlock()
			if mp.onState != nil {
				mp.onState(mp.snapshot())
			}
			return
		case <-time.After(backoff):
		}

		backoff *= 2
		if backoff > maxBackoff {
			backoff = maxBackoff
		}

		cmd, osH, nextWait, err := m.spawnOnce(mp)
		if err != nil {
			m.logger.Error("failed to restart supervised process",
				slog.String("app_id", mp.appID),
				slog.String("error", err.Error()),
			)
			continue
		}
		lastStart = time.Now()
		waitDone = nextWait

		mp.mu.Lock()
		mp.cmd = cmd
		mp.osHandle = osH
		mp.pid = cmd.Process.Pid
		mp.restartCount++
		mp.status = core.ProcessRunning
		mp.mu.Unlock()
		if mp.onState != nil {
			mp.onState(mp.snapshot())
		}
	}
}

func mergeEnv(overrides map[string]string) []string {
	merged := make(map[string]string)
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok {
			merged[k] = v
		}
	}
	for k, v := range overrides {
		merged[k] = v
	}
	out := make([]string, 0, len(merged))
	for k, v := range merged {
		out = append(out, k+"="+v)
	}
	return out
}
