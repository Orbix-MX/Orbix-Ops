package logs

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"time"
)

// maxTailLineBytes bounds the memory used for one line of a log file.
const maxTailLineBytes = 1 << 20

const oversizedLineMessage = "[line omitted: longer than 1 MiB]"

// EntryFilter transforms an entry and reports whether to keep it.
type EntryFilter func(Entry) (Entry, bool)

// TailWithCursor returns the last limit entries of the app log that pass filter, plus the cursor
// that continues exactly after them: nothing is skipped or repeated between both reads. Unlike
// Tail it streams the file, so memory depends on limit and not on the file size.
func (m *Manager) TailWithCursor(ctx context.Context, appID string, limit int, filter EntryFilter) ([]Entry, string, error) {
	// Appends write the file and the live buffer under appendMu, so size and position match.
	l := m.lockAppend(appID)
	seq := l.position()
	f, size, err := openForTail(m.AppLogPath(appID))
	l.appendMu.Unlock()

	cursor := m.CursorAt(appID, seq)
	if errors.Is(err, fs.ErrNotExist) {
		return []Entry{}, cursor, nil
	}
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	entries, err := tailFiltered(ctx, io.LimitReader(f, size), limit, filter)
	return entries, cursor, err
}

// TailDeploymentFiltered returns the last limit entries of a deployment log that pass filter.
func (m *Manager) TailDeploymentFiltered(ctx context.Context, deploymentID string, limit int, filter EntryFilter) ([]Entry, error) {
	f, size, err := openForTail(m.DeploymentLogPath(deploymentID))
	if errors.Is(err, fs.ErrNotExist) {
		return []Entry{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return tailFiltered(ctx, io.LimitReader(f, size), limit, filter)
}

func openForTail(path string) (*os.File, int64, error) {
	f, err := openShared(path)
	if err != nil {
		return nil, 0, err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, 0, err
	}
	return f, info.Size(), nil
}

func tailFiltered(ctx context.Context, r io.Reader, limit int, filter EntryFilter) ([]Entry, error) {
	if limit <= 0 {
		return []Entry{}, nil
	}
	br := bufio.NewReaderSize(r, 64*1024)
	var (
		ring []Entry
		next int
		line []byte
		last time.Time
	)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var oversized bool
		var err error
		line, oversized, err = readLine(br, line[:0])
		if err != nil && err != io.EOF {
			return nil, err
		}
		if e, ok := parseLine(line, oversized, last); ok {
			last = e.Timestamp
			if e, ok = filter(e); ok {
				if len(ring) < limit {
					ring = append(ring, e)
				} else {
					ring[next] = e
					next = (next + 1) % limit
				}
			}
		}
		if err == io.EOF {
			break
		}
	}
	return append(append(make([]Entry, 0, len(ring)), ring[next:]...), ring[:next]...), nil
}

// readLine reads one line into buf. It consumes but does not keep lines over maxTailLineBytes.
func readLine(br *bufio.Reader, buf []byte) (line []byte, oversized bool, err error) {
	for {
		chunk, err := br.ReadSlice('\n')
		if !oversized && len(buf)+len(chunk) > maxTailLineBytes {
			oversized = true
			buf = buf[:0]
		}
		if !oversized {
			buf = append(buf, chunk...)
		}
		if err != bufio.ErrBufferFull {
			return buf, oversized, err
		}
	}
}

func parseLine(line []byte, oversized bool, last time.Time) (Entry, bool) {
	if oversized {
		return Entry{Timestamp: last, Stream: "raw", Message: oversizedLineMessage}, true
	}
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return Entry{}, false
	}
	var e Entry
	if err := json.Unmarshal(line, &e); err != nil {
		// Same fallback as Tail, but dated like its neighbour instead of "now".
		return Entry{Timestamp: last, Stream: "raw", Message: string(line)}, true
	}
	return e, true
}
