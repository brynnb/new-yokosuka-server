package realtime

import (
	"github.com/brynnb/new-yokosuka-server/internal/ippolicy"
	"github.com/brynnb/new-yokosuka-server/internal/protocol"
)

// SetIPPolicy is startup configuration. Changes require a restart so existing
// connections cannot retain a stale name or enforcement mode.
func (h *Hub) SetIPPolicy(policy *ippolicy.Policy) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.ipPolicy = policy
}

func (c *Client) isSilentChat() bool {
	return c.silentChat || (c.hub != nil && (c.hub.ipPolicy.Match(c.remoteIP) == ippolicy.SilentChat || c.hub.ipPolicy.SilentAccount(c.accountID)))
}
func (c *Client) publicName() string {
	if c.isSilentChat() && c.guestName != "" {
		return c.guestName
	}
	return c.name
}

func (h *Hub) refreshSilentNames() {
	type update struct {
		clients []*Client
		state   protocol.PlayerState
	}
	var updates []update
	h.mu.Lock()
	for id, presence := range h.presences {
		client := h.clients[id]
		if client == nil || !client.isSilentChat() || presence.state.Name == client.publicName() {
			continue
		}
		presence.state.Name = client.publicName()
		h.presences[id] = presence
		updates = append(updates, update{h.roomRecipientsLocked(presence.state.WorldID, id), presence.state})
	}
	h.mu.Unlock()
	for _, u := range updates {
		h.sendMany(u.clients, protocol.PlayerStateEvent{Header: protocol.NewHeader(protocol.TypePlayerState), Player: u.state})
	}
}
