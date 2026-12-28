package api

import (
	"sync"
	"time"
)

const (
	mcpCallsPerMinute = 60
	mcpCallWindow     = time.Minute
	mcpMaxFollows     = 2
)

// mcpLimiter enforces the per-token call rate (sliding window) and the concurrent follows.
type mcpLimiter struct {
	now func() time.Time

	mu      sync.Mutex
	calls   map[string][]time.Time             // token ID -> calls in the last minute, oldest first
	follows map[string]map[*mcpFollow]struct{} // token ID -> open follows
}

type mcpFollow struct{ deadline time.Time }

func newMCPLimiter(now func() time.Time) *mcpLimiter {
	return &mcpLimiter{
		now:     now,
		calls:   make(map[string][]time.Time),
		follows: make(map[string]map[*mcpFollow]struct{}),
	}
}

func (l *mcpLimiter) allowCall(tokenID string) (retryAfter time.Duration, ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	recent := dropOldCalls(l.calls[tokenID], now)
	if len(recent) >= mcpCallsPerMinute {
		l.calls[tokenID] = recent
		return recent[0].Add(mcpCallWindow).Sub(now), false
	}
	l.calls[tokenID] = append(recent, now)
	return 0, true
}

// startFollow reserves a follow slot for at most wait. The caller must call release.
func (l *mcpLimiter) startFollow(tokenID string, wait time.Duration) (release func(), retryAfter time.Duration, ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	open := l.follows[tokenID]
	if len(open) >= mcpMaxFollows {
		retryAfter = wait
		for f := range open {
			retryAfter = min(retryAfter, f.deadline.Sub(now))
		}
		return nil, retryAfter, false
	}
	if open == nil {
		open = make(map[*mcpFollow]struct{})
		l.follows[tokenID] = open
	}
	f := &mcpFollow{deadline: now.Add(wait)}
	open[f] = struct{}{}
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		delete(open, f)
		if len(open) == 0 && len(l.follows[tokenID]) == 0 {
			delete(l.follows, tokenID)
		}
	}, 0, true
}

func (l *mcpLimiter) prune() {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	for id, calls := range l.calls {
		if recent := dropOldCalls(calls, now); len(recent) == 0 {
			delete(l.calls, id)
		} else {
			l.calls[id] = recent
		}
	}
}

func dropOldCalls(calls []time.Time, now time.Time) []time.Time {
	i := 0
	for i < len(calls) && now.Sub(calls[i]) >= mcpCallWindow {
		i++
	}
	return calls[i:]
}
