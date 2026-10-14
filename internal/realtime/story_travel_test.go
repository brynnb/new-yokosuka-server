package realtime

import (
	"github.com/brynnb/new-yokosuka-server/internal/protocol"
	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptevent"
	"github.com/brynnb/new-yokosuka-server/internal/store"
	"testing"
)

func TestStoryDestinationFencesSourcePacketsAndFirstArrival(t *testing.T) {
	rig := newTestRig(t, 10)
	character := store.Character{ID: 61, AccountID: 61, PlayMode: store.StoryMode, ModeRevision: 7, WorldID: "dobuita", StoryTimeMs: store.StoryOpeningCompletedTime.UnixMilli()}
	client, err := rig.hub.Register(nil, ConnectionMetadata{AccountID: 61, Character: &character})
	if err != nil {
		t.Fatal(err)
	}
	defer rig.hub.Unregister(client)
	if !rig.hub.HandlePresence(client, protocol.Presence{WorldID: "dobuita", AvatarID: "ryo", Sequence: 1, Movement: "idle"}) {
		t.Fatal("initial presence")
	}
	drainModeEvents(client)
	destination, err := scriptcontent.ResolveStoryDestination("s1.harbor.bus-arrival")
	if err != nil {
		t.Fatal(err)
	}
	receipt := scriptevent.Settlement{AccountID: 61, CharacterID: 61, ModeRevision: 7, RunID: 91, State: store.CharacterScriptState{Revision: 1, Destination: &destination}}
	rig.hub.PublishScriptSettlement(receipt)
	if client.worldID() != "mfsy" || client.lastLocation.X != 130.5 {
		t.Fatal("live arrival missing")
	}
	if rig.hub.HandlePresence(client, protocol.Presence{WorldID: "dobuita", AvatarID: "ryo", Sequence: 2, Movement: "idle"}) {
		t.Fatal("late source packet accepted")
	}
	if rig.hub.HandlePresence(client, protocol.Presence{WorldID: "exterior", AvatarID: "ryo", Sequence: 3, Movement: "idle"}) {
		t.Fatal("foreign world consumed reserved arrival")
	}
	if !rig.hub.HandlePresence(client, protocol.Presence{WorldID: "mfsy", AvatarID: "ryo", Sequence: 4, X: 999, Y: 999, Z: 999, Movement: "idle"}) {
		t.Fatal("reserved arrival rejected")
	}
	if client.lastLocation.X != 130.5 || client.lastLocation.Y != 0 {
		t.Fatal("browser overwrote first arrival")
	}
	rig.hub.mu.RLock()
	presence := rig.hub.presences[client.id]
	rig.hub.mu.RUnlock()
	if presence.state.X != 130.5 || presence.state.Y != 0 {
		t.Fatal("shared presence differs from saved arrival")
	}
	rig.hub.PublishScriptSettlement(receipt)
	if client.storyArrival != nil {
		t.Fatal("duplicate receipt restarted travel")
	}
}

func TestStoryReconnectRejectsOldRoomPresence(t *testing.T) {
	rig := newTestRig(t, 10)
	character := store.Character{ID: 62, AccountID: 62, PlayMode: store.StoryMode, WorldID: "mfsy", StoryTimeMs: store.StoryOpeningCompletedTime.UnixMilli(), ScriptStateRevision: 3}
	client, err := rig.hub.Register(nil, ConnectionMetadata{AccountID: 62, Character: &character})
	if err != nil {
		t.Fatal(err)
	}
	defer rig.hub.Unregister(client)
	if rig.hub.HandlePresence(client, protocol.Presence{WorldID: "dobuita", AvatarID: "ryo", Sequence: 1, Movement: "idle"}) {
		t.Fatal("stale reconnect pose accepted")
	}
	if !rig.hub.HandlePresence(client, protocol.Presence{WorldID: "mfsy", AvatarID: "ryo", Sequence: 2, Movement: "idle"}) {
		t.Fatal("saved reconnect room rejected")
	}
}
