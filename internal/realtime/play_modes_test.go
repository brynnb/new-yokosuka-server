package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/dialoguestate"
	"github.com/brynnb/new-yokosuka-server/internal/npc"
	"github.com/brynnb/new-yokosuka-server/internal/npcdata"
	"github.com/brynnb/new-yokosuka-server/internal/protocol"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func drainModeEvents(client *Client) []json.RawMessage {
	var out []json.RawMessage
	for {
		select {
		case message := <-client.send:
			out = append(out, message)
		default:
			return out
		}
	}
}

func TestModeSwitchRejectsDelayedOldSocket(t *testing.T) {
	rig := newTestRig(t, 5)
	character := store.Character{ID: 123, AccountID: 7, Name: "Tester", AvatarKey: "ryo", PlayMode: store.FreeRoamMode}
	metadata := ConnectionMetadata{AccountID: 7, Character: &character}
	old, err := rig.hub.Register(nil, metadata)
	if err != nil {
		t.Fatal(err)
	}
	rig.hub.DisconnectOldMode(7, 123, 1)
	select {
	case <-old.replace:
	default:
		t.Fatal("old tab was not told to stop reconnecting")
	}
	// The socket writer normally unregisters after sending the terminal event.
	rig.hub.Unregister(old)
	if _, err = rig.hub.Register(nil, metadata); !errors.Is(err, store.ErrRevisionConflict) {
		t.Fatalf("delayed old handshake accepted: %v", err)
	}
	character.ModeRevision = 1
	current, err := rig.hub.Register(nil, metadata)
	if err != nil {
		t.Fatal(err)
	}
	defer rig.hub.Unregister(current)
	// A delayed HTTP retry must not disconnect the freshly resumed connection.
	rig.hub.DisconnectOldMode(7, 123, 1)
	if rig.hub.clients[old.id] != nil || rig.hub.clients[current.id] != current {
		t.Fatal("incorrect mode connection survived")
	}
}

func TestPersonalClockAndNPCsKeepSharedPlayerRoom(t *testing.T) {
	rig := newTestRig(t, 5)
	manifest, err := npcdata.Load()
	if err != nil {
		t.Fatal(err)
	}
	engine, err := npc.NewEngine(manifest)
	if err != nil {
		t.Fatal(err)
	}
	rig.hub.SetNPCEngine(engine)
	snapshot := dialoguestate.Default()
	register := func(id int64, mode string) *Client {
		char := &store.Character{ID: id, AccountID: id, Name: "Test Player", AvatarKey: "ine", WorldID: "dobuita", PlayMode: mode, StoryTimeMs: store.StoryStartTime.UnixMilli()}
		client, err := rig.hub.Register(nil, ConnectionMetadata{AccountID: id, Character: char, DialogueState: &snapshot})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { rig.hub.Unregister(client) })
		return client
	}
	story, free := register(1, store.StoryMode), register(2, store.FreeRoamMode)
	drainModeEvents(story)
	drainModeEvents(free)
	rig.hub.BroadcastWorldState(rig.hub.world.Snapshot())
	if len(drainModeEvents(story)) != 0 {
		t.Fatal("public clock reached story viewer")
	}
	if len(drainModeEvents(free)) != 1 {
		t.Fatal("public clock missing for free viewer")
	}
	for _, client := range []*Client{story, free} {
		ok := rig.hub.HandlePresence(client, protocol.Presence{Header: protocol.NewHeader(protocol.TypePresence), WorldID: "dobuita", AvatarID: "ine", Sequence: 1, Movement: "idle"})
		if !ok {
			t.Fatal("presence rejected")
		}
	}
	if len(rig.hub.rooms["dobuita"]) != 2 {
		t.Fatal("players were split into different rooms")
	}
	if rig.hub.presences[story.id].state.AvatarID != "ryo" || rig.hub.presences[free.id].state.AvatarID != "ine" {
		t.Fatal("story avatar override not enforced or leaked")
	}
	seenStory := false
	for _, payload := range drainModeEvents(free) {
		var event protocol.Snapshot
		if json.Unmarshal(payload, &event) == nil && event.Type == protocol.TypeSnapshot {
			for _, p := range event.Players {
				if p.ID == story.id {
					seenStory = true
				}
			}
		}
	}
	if !seenStory {
		t.Fatal("free viewer cannot see story player")
	}
	drainModeEvents(story)
	// Evaluate public NPCs first and ensure none of that stream leaks through.
	world := rig.hub.world.Snapshot()
	changes, err := engine.Tick(npc.TickTime{ServerTime: time.UnixMilli(world.ServerTimeMs), GameTime: time.UnixMilli(world.GameTimeMs), DayNumber: world.DayNumber, DayLength: time.Duration(world.DayLengthMs) * time.Millisecond}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range changes {
		rig.hub.publishNPCChange(change)
	}
	if len(drainModeEvents(story)) != 0 {
		t.Fatal("public NPCs reached personal stream")
	}
	drainModeEvents(free)
	rig.hub.tickPersonalNPCs()
	if len(drainModeEvents(story)) == 0 {
		t.Fatal("no personal clock/NPC updates")
	}
	if len(drainModeEvents(free)) != 0 {
		t.Fatal("personal NPCs reached free viewer")
	}
	saver := &recordingLocationSaver{}
	// Clear the movement dirty bit: a stationary story clock still persists.
	story.locationMu.Lock()
	story.dirtyLocation = nil
	story.locationMu.Unlock()
	if err := story.flushLocation(context.Background(), saver); err != nil {
		t.Fatal(err)
	}
	if len(saver.saves) != 1 || saver.saves[0].location.StoryTimeMs < store.StoryStartTime.UnixMilli()-25 {
		t.Fatal("stationary personal time not saved")
	}
	if story.worldState().GameTimeMs == free.worldState().GameTimeMs {
		t.Fatal("clocks were shared")
	}
}
