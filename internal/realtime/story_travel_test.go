package realtime

import (
	"github.com/brynnb/new-yokosuka-server/internal/protocol"
	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptevent"
	"github.com/brynnb/new-yokosuka-server/internal/store"
	"testing"
)

func TestStoryDestinationFencesSourcePacketsAndFirstArrival(t *testing.T) {
	for _, trip := range []struct{ source, destination string }{
		{"dobuita", "s1.harbor.bus-arrival"},
		{"exterior", "s1.home.basement-entry"},
		{"ydb1", "s1.home.dojo-from-basement"},
		{"mfsy", "s1.work.biker-alley"},
		{"mend", "s1.departure.ship-deck"},
	} {
		t.Run(trip.destination, func(t *testing.T) {
			rig := newTestRig(t, 10)
			character := store.Character{ID: 61, AccountID: 61, PlayMode: store.StoryMode, ModeRevision: 7, WorldID: trip.source, StoryTimeMs: store.StoryOpeningCompletedTime.UnixMilli()}
			client, err := rig.hub.Register(nil, ConnectionMetadata{AccountID: 61, Character: &character})
			if err != nil {
				t.Fatal(err)
			}
			defer rig.hub.Unregister(client)
			if !rig.hub.HandlePresence(client, protocol.Presence{WorldID: trip.source, AvatarID: "ryo", Sequence: 1, Movement: "idle"}) {
				t.Fatal("initial presence")
			}
			drainModeEvents(client)
			destination, err := scriptcontent.ResolveStoryDestination(trip.destination)
			if err != nil {
				t.Fatal(err)
			}
			receipt := scriptevent.Settlement{AccountID: 61, CharacterID: 61, ModeRevision: 7, RunID: 91, State: store.CharacterScriptState{Revision: 1, Destination: &destination}}
			rig.hub.PublishScriptSettlement(receipt)
			if client.worldID() != destination.WorldID || client.lastLocation.X != destination.Position[0] {
				t.Fatal("live arrival missing")
			}
			if rig.hub.HandlePresence(client, protocol.Presence{WorldID: trip.source, AvatarID: "ryo", Sequence: 2, Movement: "idle"}) {
				t.Fatal("late source packet accepted")
			}
			if rig.hub.HandlePresence(client, protocol.Presence{WorldID: "cinema", AvatarID: "ryo", Sequence: 3, Movement: "idle"}) {
				t.Fatal("foreign world consumed reserved arrival")
			}
			for _, revision := range []int64{0, 2, 0} {
				if rig.hub.HandlePresence(client, protocol.Presence{WorldID: destination.WorldID, AvatarID: "ryo", Sequence: 4, StoryArrivalRevision: revision, X: 999, Y: 999, Z: 999, Movement: "idle"}) {
					t.Fatal("unapplied/wrong receipt consumed arrival", revision)
				}
				if client.lastLocation.X != destination.Position[0] || client.lastLocation.Z != destination.Position[2] {
					t.Fatal("queued presence rewound committed arrival")
				}
			}
			if !rig.hub.HandlePresence(client, protocol.Presence{WorldID: destination.WorldID, AvatarID: "ryo", Sequence: 5, StoryArrivalRevision: 1, X: 999, Y: 999, Z: 999, Movement: "idle"}) {
				t.Fatal("reserved arrival rejected")
			}
			if client.lastLocation.X != destination.Position[0] || client.lastLocation.Y != destination.Position[1] || client.lastLocation.Z != destination.Position[2] {
				t.Fatal("browser overwrote first arrival")
			}
			rig.hub.mu.RLock()
			presence := rig.hub.presences[client.id]
			rig.hub.mu.RUnlock()
			if presence.state.X != destination.Position[0] || presence.state.Y != destination.Position[1] || presence.state.Z != destination.Position[2] {
				t.Fatal("shared presence differs from saved arrival")
			}
			rig.hub.PublishScriptSettlement(receipt)
			if client.storyArrival != nil {
				t.Fatal("duplicate receipt restarted travel")
			}
			if !rig.hub.HandlePresence(client, protocol.Presence{WorldID: destination.WorldID, AvatarID: "ryo", Sequence: 6, StoryArrivalRevision: 1, X: destination.Position[0] + .2, Y: destination.Position[1], Z: destination.Position[2], Movement: "walk"}) {
				t.Fatal("applied arrival blocked ordinary movement")
			}
		})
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

func TestStoryRoomsWithoutAmbientNPCsHaveAuthoritativeAreaRouting(t *testing.T) {
	rig := newTestRig(t, 10)
	rig.hub.SetScriptEngine(nil, map[string]string{"JHD0": "exterior"})
	if rig.hub.nativeAreaForWorld["ydb1"] != "YDB1" {
		t.Fatal("reviewed empty Story room cannot dispatch its events")
	}
	if _, ok := rig.hub.nativeAreaForWorld["unknown"]; ok {
		t.Fatal("unreviewed world received a native-area fallback")
	}
	rig.hub.SetScriptEngine(nil, map[string]string{"WRNG": "ydb1"})
	if rig.hub.nativeAreaForWorld["ydb1"] != "" {
		t.Fatal("conflicting native area was silently guessed")
	}
}
