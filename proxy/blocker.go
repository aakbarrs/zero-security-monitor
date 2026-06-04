package proxy

import (
	"sync"
)

type Blocker struct {
	mu      sync.RWMutex
	blocked map[string]bool
	routes  map[string]bool
}

func NewBlocker() *Blocker {
	return &Blocker{
		blocked: make(map[string]bool),
		routes:  make(map[string]bool),
	}
}

func (b *Blocker) BlockIP(ip string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.blocked[ip] = true
}

func (b *Blocker) UnblockIP(ip string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.blocked, ip)
}

func (b *Blocker) IsBlocked(ip string) bool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.blocked[ip]
}

func (b *Blocker) ListBlocked() []string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	ips := make([]string, 0, len(b.blocked))
	for ip := range b.blocked {
		ips = append(ips, ip)
	}
	return ips
}

func (b *Blocker) DisableRoute(route string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.routes[route] = true
}

func (b *Blocker) EnableRoute(route string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.routes, route)
}

func (b *Blocker) IsRouteDisabled(route string) bool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.routes[route] {
		return true
	}
	for disabled := range b.routes {
		if len(route) >= len(disabled) && route[:len(disabled)] == disabled {
			return true
		}
	}
	return false
}

func (b *Blocker) ListRoutes() map[string]bool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	routes := make(map[string]bool, len(b.routes))
	for k, v := range b.routes {
		routes[k] = v
	}
	return routes
}
