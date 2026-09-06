package realtime

import "github.com/brynnb/new-yokosuka-server/internal/ippolicy"

// SetIPPolicy is startup configuration. Changes require a restart so existing
// connections cannot retain a stale name or enforcement mode.
func (h *Hub) SetIPPolicy(policy *ippolicy.Policy) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.ipPolicy = policy
}
