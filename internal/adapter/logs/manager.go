package logs

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	DefaultMaxFileBytes = 10 << 20 // 10 MiB per log file
	DefaultMaxBackups   = 3
)

type Entry struct {
	Timestamp time.Time `json:"timestamp"`
	Stream    string    `json:"stream"` // stdout, stderr, deploy, system
	Message   string    `json:"message"`
	// Seq orders the live entries of one app within this process. It is 0 for entries read from disk.
	Seq uint64 `json:"-"`
}

// Manager handles rotating per-app log files, secret redaction, historical tail, and live SSE pub/sub.
type Manager struct {
	baseDir    string
	maxBytes   int64
	maxBackups int

	mu          sync.RWMutex
	fileLocks   map[string]*sync.Mutex
	secrets     map[string][]string // appID -> secret strings sorted longest-first
	subscribers map[string]map[chan Entry]struct{}

	bootID   [bootIDLen]byte // random per process, part of every live cursor
	live     map[string]*liveLog
	seqFloor uint64 // highest Seq of any released live buffer
}

func NewManager(baseDir string, maxBytes int64, maxBackups int) *Manager {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxFileBytes
	}
	if maxBackups <= 0 {
		maxBackups = DefaultMaxBackups
	}
	return &Manager{
		baseDir:     baseDir,
		maxBytes:    maxBytes,
		maxBackups:  maxBackups,
		fileLocks:   make(map[string]*sync.Mutex),
		secrets:     make(map[string][]string),
		subscribers: make(map[string]map[chan Entry]struct{}),
		bootID:      newBootID(),
		live:        make(map[string]*liveLog),
	}
}

func (m *Manager) AppLogPath(appID string) string {
	return filepath.Join(m.baseDir, "apps", appID+".log")
}

func (m *Manager) DeploymentLogPath(deploymentID string) string {
	return filepath.Join(m.baseDir, "deployments", deploymentID+".log")
}

// RegisterSecrets replaces the active secret redaction list for an app.
func (m *Manager) RegisterSecrets(appID string, values []string) {
	cleaned := make([]string, 0, len(values))
	for _, v := range values {
		if len(v) >= 4 {
			cleaned = append(cleaned, v)
		}
	}
	// Longest-first avoids partial replacement artifacts when one secret contains another.
	sort.Slice(cleaned, func(i, j int) bool { return len(cleaned[i]) > len(cleaned[j]) })

	m.mu.Lock()
	m.secrets[appID] = cleaned
	m.mu.Unlock()
}

func (m *Manager) Redact(appID, text string) string {
	m.mu.RLock()
	vals := m.secrets[appID]
	m.mu.RUnlock()

	out := text
	for _, s := range vals {
		if strings.Contains(out, s) {
			out = strings.ReplaceAll(out, s, "[REDACTED]")
		}
	}
	return out
}

func (m *Manager) Append(appID, stream, message string, deployLogFile string) {
	redacted := m.Redact(appID, strings.TrimRight(message, "\r\n"))

	live := m.lockAppend(appID)
	defer live.appendMu.Unlock()

	entry := Entry{
		Timestamp: time.Now().UTC(),
		Stream:    stream,
		Message:   redacted,
	}

	raw, err := json.Marshal(entry)
	if err == nil {
		line := append(raw, '\n')
		_ = m.writeRotating(m.AppLogPath(appID), line)
		if deployLogFile != "" {
			_ = m.writeRotating(deployLogFile, line)
		}
	}

	m.publish(appID, live.push(entry))
}

// NewStreamWriter returns a line-buffered io.Writer that redacts secrets,
// persists to rotating log files, and fans out live entries to subscribers.
func (m *Manager) NewStreamWriter(appID, stream, deployLogFile string) io.WriteCloser {
	return &lineWriter{
		mgr:           m,
		appID:         appID,
		stream:        stream,
		deployLogFile: deployLogFile,
	}
}

func (m *Manager) Subscribe(appID string) (<-chan Entry, func()) {
	ch := make(chan Entry, 128)
	m.mu.Lock()
	if m.subscribers[appID] == nil {
		m.subscribers[appID] = make(map[chan Entry]struct{})
	}
	m.subscribers[appID][ch] = struct{}{}
	m.mu.Unlock()

	cancel := func() {
		m.mu.Lock()
		if subs, ok := m.subscribers[appID]; ok {
			if _, exists := subs[ch]; exists {
				delete(subs, ch)
				close(ch)
			}
			if len(subs) == 0 {
				delete(m.subscribers, appID)
			}
		}
		m.mu.Unlock()
	}
	return ch, cancel
}

func (m *Manager) Tail(appID string, limit int) ([]Entry, error) {
	return m.readTailFile(m.AppLogPath(appID), limit)
}

func (m *Manager) TailDeployment(deploymentID string, limit int) ([]Entry, error) {
	return m.readTailFile(m.DeploymentLogPath(deploymentID), limit)
}

func (m *Manager) readTailFile(path string, limit int) ([]Entry, error) {
	if limit <= 0 {
		limit = 100
	}
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return []Entry{}, nil
		}
		return nil, err
	}
	defer f.Close()

	var all []Entry
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var e Entry
		if err := json.Unmarshal(line, &e); err != nil {
			e = Entry{Timestamp: time.Now().UTC(), Stream: "raw", Message: string(line)}
		}
		all = append(all, e)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if len(all) > limit {
		return all[len(all)-limit:], nil
	}
	return all, nil
}

func (m *Manager) publish(appID string, entry Entry) {
	m.mu.RLock()
	subs := m.subscribers[appID]
	for ch := range subs {
		select {
		case ch <- entry:
		default:
			// Slow consumer drops oldest-unseen live frame rather than blocking app stdout/stderr.
		}
	}
	m.mu.RUnlock()
}

func (m *Manager) getFileLock(path string) *sync.Mutex {
	m.mu.Lock()
	defer m.mu.Unlock()
	lk, ok := m.fileLocks[path]
	if !ok {
		lk = &sync.Mutex{}
		m.fileLocks[path] = lk
	}
	return lk
}

func (m *Manager) writeRotating(path string, data []byte) error {
	lk := m.getFileLock(path)
	lk.Lock()
	defer lk.Unlock()

	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}

	if info, err := os.Stat(path); err == nil && info.Size()+int64(len(data)) > m.maxBytes {
		m.rotateLocked(path)
	}

	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(data)
	return err
}

func (m *Manager) rotateLocked(path string) {
	oldest := fmt.Sprintf("%s.%d", path, m.maxBackups)
	_ = os.Remove(oldest)
	for i := m.maxBackups - 1; i >= 1; i-- {
		src := fmt.Sprintf("%s.%d", path, i)
		dst := fmt.Sprintf("%s.%d", path, i+1)
		_ = os.Rename(src, dst)
	}
	_ = os.Rename(path, fmt.Sprintf("%s.1", path))
}

type lineWriter struct {
	mu            sync.Mutex
	buf           bytes.Buffer
	mgr           *Manager
	appID         string
	stream        string
	deployLogFile string
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	w.buf.Write(p)
	for {
		data := w.buf.Bytes()
		idx := bytes.IndexByte(data, '\n')
		if idx < 0 {
			break
		}
		line := string(data[:idx])
		w.buf.Next(idx + 1)
		w.mgr.Append(w.appID, w.stream, line, w.deployLogFile)
	}
	return len(p), nil
}

func (w *lineWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.buf.Len() > 0 {
		w.mgr.Append(w.appID, w.stream, w.buf.String(), w.deployLogFile)
		w.buf.Reset()
	}
	return nil
}
