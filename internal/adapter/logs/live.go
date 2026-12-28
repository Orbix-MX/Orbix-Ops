package logs

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/fnv"
	"sync"
)

const (
	// LiveBufferEntries is how many recent entries per app stay in memory for cursor reads.
	LiveBufferEntries = 2000
	// liveBufferBytes bounds the memory of one app buffer: apps may print very long lines.
	liveBufferBytes = 8 << 20
	// liveEntryBytes bounds a single buffered message. The log file keeps the whole line.
	liveEntryBytes = 1 << 20

	bootIDLen     = 8
	cursorVersion = 1
	cursorLen     = 1 + bootIDLen + 8 + 4
)

// ErrInvalidCursor means the cursor was not produced by this package.
var ErrInvalidCursor = errors.New("invalid log cursor")

// LiveBatch is the result of a cursor read.
type LiveBatch struct {
	Entries []Entry
	// Next continues right after the last entry of the batch.
	Next string
	// Gap reports that entries between the given cursor and this batch are no longer available.
	Gap bool
}

// liveLog is the in-memory tail of one app. appendMu serializes the file write and the Seq
// assignment, so the file and the buffer hold the same order; mu protects the buffer only, so
// readers never wait for the disk. Lock order: appendMu, Manager.mu, mu.
type liveLog struct {
	appendMu sync.Mutex

	mu      sync.Mutex
	entries []Entry // entries[head:] are live, contiguous in Seq and end at lastSeq
	head    int
	bytes   int
	lastSeq uint64
	changed chan struct{} // closed on the next push; nil when nobody waits
	dropped bool
}

func newBootID() [bootIDLen]byte {
	var id [bootIDLen]byte
	_, _ = rand.Read(id[:]) // never fails: crypto/rand aborts the program instead
	return id
}

func (m *Manager) liveFor(appID string) *liveLog {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.live[appID]
	if !ok {
		// Starting at the floor keeps Seq increasing when a released buffer is created again, so
		// an old cursor reports a gap instead of silently matching unrelated entries.
		l = &liveLog{lastSeq: m.seqFloor}
		m.live[appID] = l
	}
	return l
}

// lockAppend returns the current buffer of an app with appendMu held.
func (m *Manager) lockAppend(appID string) *liveLog {
	for {
		l := m.liveFor(appID)
		l.appendMu.Lock()
		l.mu.Lock()
		dropped := l.dropped
		l.mu.Unlock()
		if !dropped {
			return l
		}
		l.appendMu.Unlock()
	}
}

// push assigns the next Seq, stores the entry and wakes every waiter.
func (l *liveLog) push(e Entry) Entry {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.lastSeq++
	e.Seq = l.lastSeq
	stored := e
	if len(stored.Message) > liveEntryBytes {
		stored.Message = string([]byte(stored.Message[:liveEntryBytes])) // copy: do not pin the long line
	}
	l.entries = append(l.entries, stored)
	l.bytes += len(stored.Message)
	for len(l.entries)-l.head > LiveBufferEntries || (l.bytes > liveBufferBytes && len(l.entries)-l.head > 1) {
		l.bytes -= len(l.entries[l.head].Message)
		l.entries[l.head] = Entry{}
		l.head++
	}
	if l.head >= LiveBufferEntries {
		n := copy(l.entries, l.entries[l.head:])
		clear(l.entries[n:])
		l.entries = l.entries[:n]
		l.head = 0
	}
	l.wakeLocked()
	return e
}

func (l *liveLog) wakeLocked() {
	if l.changed != nil {
		close(l.changed)
		l.changed = nil
	}
}

func (l *liveLog) position() uint64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.lastSeq
}

// CursorAt returns the opaque cursor that continues right after seq.
func (m *Manager) CursorAt(appID string, seq uint64) string {
	raw := make([]byte, 0, cursorLen)
	raw = append(raw, cursorVersion)
	raw = append(raw, m.bootID[:]...)
	raw = binary.BigEndian.AppendUint64(raw, seq)
	raw = binary.BigEndian.AppendUint32(raw, appTag(appID))
	return base64.RawURLEncoding.EncodeToString(raw)
}

// appTag ties a cursor to its app: Seq values of different apps are unrelated.
func appTag(appID string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(appID))
	return h.Sum32()
}

// decodeCursor returns the position of a cursor and whether it belongs to this boot and app.
func (m *Manager) decodeCursor(appID, cursor string) (seq uint64, known bool, err error) {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(cursor)
	if err != nil || len(raw) != cursorLen || raw[0] != cursorVersion {
		return 0, false, ErrInvalidCursor
	}
	boot := raw[1 : 1+bootIDLen]
	seq = binary.BigEndian.Uint64(raw[1+bootIDLen:])
	tag := binary.BigEndian.Uint32(raw[1+bootIDLen+8:])
	return seq, string(boot) == string(m.bootID[:]) && tag == appTag(appID), nil
}

// ReadSince returns the buffered entries after cursor without waiting. An empty cursor means
// "from now". When the cursor position is not available (another boot, evicted, or in the future)
// the batch has Gap set and starts at the oldest entry available.
func (m *Manager) ReadSince(appID, cursor string, limit int) (LiveBatch, error) {
	batch, _, err := m.readSince(appID, cursor, limit, false)
	return batch, err
}

// WaitSince is ReadSince that blocks until there is something to report (entries or a gap) or ctx
// ends. When ctx ends first it returns an empty batch, a cursor to retry with, and ctx.Err().
func (m *Manager) WaitSince(ctx context.Context, appID, cursor string, limit int) (LiveBatch, error) {
	for {
		batch, changed, err := m.readSince(appID, cursor, limit, true)
		if err != nil || len(batch.Entries) > 0 || batch.Gap {
			return batch, err
		}
		cursor = batch.Next
		select {
		case <-ctx.Done():
			return batch, ctx.Err()
		case <-changed:
		}
	}
}

func (m *Manager) readSince(appID, cursor string, limit int, wait bool) (LiveBatch, <-chan struct{}, error) {
	if limit <= 0 {
		return LiveBatch{}, nil, fmt.Errorf("limit must be positive, got %d", limit)
	}
	var after uint64
	known := true
	if cursor != "" {
		var err error
		if after, known, err = m.decodeCursor(appID, cursor); err != nil {
			return LiveBatch{}, nil, err
		}
	}

	l := m.liveFor(appID)
	l.mu.Lock()
	defer l.mu.Unlock()

	live := l.entries[l.head:]
	first := l.lastSeq - uint64(len(live)) // position right before the oldest entry
	var batch LiveBatch
	switch {
	case cursor == "":
		after = l.lastSeq
	case !known || after > l.lastSeq || after < first:
		batch.Gap = true
		after = first
	}
	pending := live[after-first:]
	if len(pending) > limit {
		pending = pending[:limit]
	}
	batch.Entries = append([]Entry(nil), pending...)
	batch.Next = m.CursorAt(appID, after+uint64(len(pending)))

	// The channel is taken under the same lock as the read, so a push in between cannot be missed.
	var changed chan struct{}
	if wait && len(pending) == 0 && !batch.Gap {
		if l.dropped {
			changed = make(chan struct{})
			close(changed) // look the buffer up again
		} else {
			if l.changed == nil {
				l.changed = make(chan struct{})
			}
			changed = l.changed
		}
	}
	return batch, changed, nil
}

// ReleaseLiveExcept frees the in-memory buffers of apps that keep rejects (deleted apps). Log files
// are not touched, and a buffer comes back by itself if the app logs again.
func (m *Manager) ReleaseLiveExcept(keep func(appID string) bool) {
	m.mu.RLock()
	stale := make(map[string]*liveLog)
	for id, l := range m.live {
		if !keep(id) {
			stale[id] = l
		}
	}
	m.mu.RUnlock()

	for id, l := range stale {
		l.appendMu.Lock()
		m.mu.Lock()
		l.mu.Lock()
		if !l.dropped {
			l.dropped = true
			l.entries, l.head, l.bytes = nil, 0, 0
			m.seqFloor = max(m.seqFloor, l.lastSeq)
			delete(m.live, id)
			l.wakeLocked()
		}
		l.mu.Unlock()
		m.mu.Unlock()
		l.appendMu.Unlock()
	}
}
