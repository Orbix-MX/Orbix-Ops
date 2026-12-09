package service

import (
	"fmt"
	"net"
	"sync"

	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

const (
	defaultPortMin = 18000
	defaultPortMax = 29999
)

type PortAllocator struct {
	mu      sync.Mutex
	minPort int
	maxPort int
	next    int
}

func NewPortAllocator(minPort, maxPort int) *PortAllocator {
	if minPort <= 0 {
		minPort = defaultPortMin
	}
	if maxPort < minPort {
		maxPort = defaultPortMax
	}
	return &PortAllocator{
		minPort: minPort,
		maxPort: maxPort,
		next:    minPort,
	}
}

// Allocate returns either the requested fixed port (if >0 and available) or the next
// free loopback TCP port not present in inUse and bindable on 127.0.0.1.
func (a *PortAllocator) Allocate(desiredPort int, inUse map[int]bool) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if desiredPort > 0 {
		if inUse[desiredPort] || !isLoopbackPortFree(desiredPort) {
			return 0, fmt.Errorf("%w: requested port %d is already in use", core.ErrConflict, desiredPort)
		}
		return desiredPort, nil
	}

	span := a.maxPort - a.minPort + 1
	for i := 0; i < span; i++ {
		candidate := a.minPort + ((a.next - a.minPort + i) % span)
		if inUse[candidate] {
			continue
		}
		if isLoopbackPortFree(candidate) {
			a.next = a.minPort + ((candidate - a.minPort + 1) % span)
			return candidate, nil
		}
	}
	return 0, fmt.Errorf("%w: no available internal ports in range %d-%d", core.ErrConflict, a.minPort, a.maxPort)
}

func isLoopbackPortFree(port int) bool {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return false
	}
	_ = ln.Close()
	return true
}
