package realtime

import (
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/dialoguestate"
	"github.com/brynnb/new-yokosuka-server/internal/npc"
	"github.com/brynnb/new-yokosuka-server/internal/protocol"
	"github.com/brynnb/new-yokosuka-server/internal/store"
	"github.com/brynnb/new-yokosuka-server/internal/worldstate"
)

func (c *Client) worldState() protocol.WorldState {
	if c.storyClock != nil {
		state := c.storyClock.Snapshot()
		// Weather still comes from the configured server weather policy. Dates,
		// day/night and seasonal layers follow this personal clock.
		public := c.hub.world.Snapshot()
		state.Weather, state.WeatherIndex = public.Weather, public.WeatherIndex
		return state
	}
	return c.hub.world.Snapshot()
}

func (h *Hub) tickPersonalNPCs() {
	type viewer struct {
		client *Client
		player npc.Player
	}
	h.mu.RLock()
	viewers := make([]viewer, 0)
	for id, client := range h.clients {
		if client.storyClock == nil {
			continue
		}
		presence, exists := h.presences[id]
		if !exists {
			continue
		}
		p := presence.state
		viewers = append(viewers, viewer{client, npc.Player{ID: id, WorldID: p.WorldID, Position: npc.Vector3{X: p.X, Y: p.Y, Z: p.Z}, Radius: .45}})
	}
	h.mu.RUnlock()
	for _, view := range viewers {
		client := view.client
		world := client.worldState()
		// Regular snapshots synchronize calendar/season even when public time has
		// no boundary. Same room membership still supplies shared player presence.
		client.locationMu.Lock()
		publishClock := world.ServerTimeMs-client.lastStoryClockPublish >= 2000
		if publishClock {
			client.lastStoryClockPublish = world.ServerTimeMs
		}
		client.locationMu.Unlock()
		if publishClock {
			h.sendOne(client, protocol.WorldStateEvent{Header: protocol.NewHeader(protocol.TypeWorldState), WorldState: world})
		}
		if client.storyNPCs == nil {
			continue
		}
		changes, err := client.storyNPCs.Tick(npc.TickTime{ServerTime: time.UnixMilli(world.ServerTimeMs),
			GameTime: time.UnixMilli(world.GameTimeMs), DayNumber: world.DayNumber,
			DayLength: time.Duration(world.DayLengthMs) * time.Millisecond}, []npc.Player{view.player})
		if err != nil {
			h.logf("personal NPC tick character=%d: %v", client.characterID, err)
			continue
		}
		for _, change := range changes {
			h.publishNPCChangeTo(change, func(worldID string) []*Client {
				if worldID == client.worldID() {
					return []*Client{client}
				}
				return nil
			})
		}
	}
}

func (h *Hub) DisconnectOldMode(accountID, characterID, revision int64) {
	h.mu.Lock()
	if revision > h.modeRevisions[characterID] {
		h.modeRevisions[characterID] = revision
	}
	client := h.clients[h.activeCharacters[characterID]]
	h.mu.Unlock()
	if client != nil && client.accountID == accountID && client.modeRevision < revision {
		// Use the existing terminal-session event so another tab stops playing
		// instead of reconnecting into a different mode with its old local scene.
		h.notifySessionReplaced(client, "This character's play mode changed. Reload to continue.")
	}
}

// HTTP loads need the same weather policy as the subsequent socket welcome.
// If already connected, return live personal time rather than its last checkpoint.
func (h *Hub) PersonalWorldState(character store.Character) protocol.WorldState {
	h.mu.RLock()
	client := h.clients[h.activeCharacters[character.ID]]
	h.mu.RUnlock()
	if client != nil && client.modeRevision == character.ModeRevision && client.storyClock != nil {
		return client.worldState()
	}
	state := worldstate.NewPersonalClock(time.UnixMilli(character.StoryTimeMs)).Snapshot()
	public := h.world.Snapshot()
	state.Weather, state.WeatherIndex = public.Weather, public.WeatherIndex
	return state
}

func (h *Hub) UpdatePersonalDialogue(characterID int64, snapshot dialoguestate.Snapshot) {
	h.mu.RLock()
	client := h.clients[h.activeCharacters[characterID]]
	h.mu.RUnlock()
	if client != nil {
		client.applyPersonalDialogue(snapshot)
	}
}

func (client *Client) applyPersonalDialogue(snapshot dialoguestate.Snapshot) {
	client.locationMu.Lock()
	defer client.locationMu.Unlock()
	if client.storyNPCs != nil && snapshot.Revision > client.storyDialogueRevision {
		client.storyNPCs.SetStoryFlags(snapshot.State.Banks.Bank2)
		client.storyDialogueRevision = snapshot.Revision
	}
}

func (client *Client) applyStoryTime(target int64, revision int64) bool {
	client.locationMu.Lock()
	defer client.locationMu.Unlock()
	if client.storyClock == nil || revision <= client.storyTimeRevision || target < client.storyClock.Snapshot().GameTimeMs {
		return false
	}
	if err := client.storyClock.AdvancePersonalTime(time.UnixMilli(target)); err != nil {
		return false
	}
	client.storyTimeRevision = revision
	return true
}
