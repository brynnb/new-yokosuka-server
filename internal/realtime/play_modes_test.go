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
	"github.com/brynnb/new-yokosuka-server/internal/scriptevent"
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

func TestPersonalTimeReceiptIsPrivateAndRejectsStaleRewind(t *testing.T) {
	rig := newTestRig(t, 5)
	register := func(id int64) *Client {
		character := store.Character{ID: id, AccountID: id, PlayMode: store.StoryMode, ModeRevision: 7, StoryTimeMs: store.StoryOpeningCompletedTime.UnixMilli(), WorldID: "dobuita"}
		client, err := rig.hub.Register(nil, ConnectionMetadata{AccountID: id, Character: &character})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { rig.hub.Unregister(client) })
		drainModeEvents(client)
		return client
	}
	one, other := register(21), register(22)
	one.setScriptRun(31)
	target := time.Date(1986, 12, 3, 19, 0, 0, 0, time.UTC).UnixMilli()
	receipt := scriptevent.Settlement{AccountID: 21, CharacterID: 21, ModeRevision: 7, RunID: 31, State: store.CharacterScriptState{Revision: 1, StoryTimeMs: &target}}
	rig.hub.PublishScriptSettlement(receipt)
	if delta := one.worldState().GameTimeMs - target; delta < -25 || delta > 100 {
		t.Fatalf("bad live clock receipt delta=%d", delta)
	}
	if other.worldState().GameTimeMs >= target || len(drainModeEvents(other)) != 0 {
		t.Fatal("time jump leaked to another viewer")
	}
	before := one.worldState().GameTimeMs
	if one.applyStoryTime(target, 1) || one.applyStoryTime(store.StoryStartTime.UnixMilli(), 2) {
		t.Fatal("duplicate/stale time receipt was accepted")
	}
	// A reviewed 23:45 rest must reach this viewer's live clock as well as the
	// database. The old waking-day clock rejected it and restored +9 hours on
	// reconnect, despite the rest milestone already being committed.
	nightTarget := time.Date(1986, 12, 3, 23, 45, 0, 0, time.UTC).UnixMilli()
	receipt.State.StoryTimeMs = &nightTarget
	receipt.State.Revision = 3
	rig.hub.PublishScriptSettlement(receipt)
	if delta := one.worldState().GameTimeMs - nightTarget; delta < -25 || delta > 100 {
		t.Fatalf("overnight receipt was rejected or normalized delta=%d", delta)
	}
	if other.worldState().GameTimeMs >= nightTarget || len(drainModeEvents(other)) != 0 {
		t.Fatal("overnight personal time leaked to another viewer")
	}
	before = one.worldState().GameTimeMs
	receipt.ModeRevision = 6
	wrongTarget := time.Date(1986, 12, 4, 8, 30, 0, 0, time.UTC).UnixMilli()
	receipt.State.StoryTimeMs = &wrongTarget
	receipt.State.Revision = 3
	rig.hub.PublishScriptSettlement(receipt)
	if one.worldState().GameTimeMs != before {
		t.Fatal("superseded-mode receipt changed current time")
	}
	one.setScriptRun(0)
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

func TestScriptSettlementRefreshesOnlyItsPersonalNPCSchedule(t *testing.T) {
	rig := newTestRig(t, 5)
	var manifest npcdata.Manifest
	// A flag-gated actor changes position during the same game day. The fixture
	// uses the real schedule compiler, interpreter and per-viewer engine fork.
	if err := json.Unmarshal([]byte(`{"areaWorlds":{"D000":"dobuita"},"actors":[{
		"instanceId":"TEST:story","actorCode":"TEST","defaultArea":"D000",
		"defaultScheduleVariantId":"before",
		"scheduleSelector":{"conditions":[{"requiredBaseSelector":-1,"requiredSetFlags":[832],"targetSelectorIndex":4}]},
		"scheduleVariants":[
			{"scheduleVariantId":"before","selectorIndices":[1],"journeys":[{"operations":[{"operation":3,"worldPosition":[1,0,1]}]}]},
			{"scheduleVariantId":"after","selectorIndices":[4],"journeys":[{"operations":[{"operation":3,"worldPosition":[2,0,2]}]}]}
		]}]}`), &manifest); err != nil {
		t.Fatal(err)
	}
	engine, err := npc.NewEngine(&manifest)
	if err != nil {
		t.Fatal(err)
	}
	rig.hub.SetNPCEngine(engine)
	baseline := dialoguestate.NewStory()
	register := func(id int64, mode string) *Client {
		client, err := rig.hub.Register(nil, ConnectionMetadata{AccountID: id, DialogueState: &baseline,
			Character: &store.Character{ID: id, AccountID: id, ModeRevision: 7, PlayMode: mode, WorldID: "dobuita", StoryTimeMs: store.StoryStartTime.UnixMilli()}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { rig.hub.Unregister(client) })
		return client
	}
	story, other, free := register(1, store.StoryMode), register(2, store.StoryMode), register(3, store.FreeRoamMode)
	assertPosition := func(engine *npc.Engine, x float64) {
		t.Helper()
		if _, err := engine.Tick(npc.TickTime{ServerTime: time.Now(), GameTime: store.StoryStartTime, DayNumber: 0}, nil); err != nil {
			t.Fatal(err)
		}
		actors := engine.Snapshot("dobuita")
		if len(actors) != 1 || actors[0].Position.X != x {
			t.Fatalf("actors=%#v, want x=%v", actors, x)
		}
	}
	assertPosition(story.storyNPCs, 1)
	for _, client := range []*Client{story, other, free} {
		drainModeEvents(client)
	}
	saved := baseline.Clone()
	saved.Revision = 1
	saved.State.Banks.Bank2[104] = 1
	receipt := scriptevent.Settlement{AccountID: 1, CharacterID: 1, ModeRevision: 7, RunID: 91,
		State: store.CharacterScriptState{NativeDialogue: &saved}}
	rig.hub.PublishScriptSettlement(receipt)
	messages := drainModeEvents(story)
	var event protocol.ScriptEventCommitted
	if len(messages) != 1 || json.Unmarshal(messages[0], &event) != nil || event.Type != protocol.TypeScriptEventCommitted ||
		event.CharacterID != 1 || event.ModeRevision != 7 || event.RunID != 91 || event.State.NativeDialogue.Revision != 1 {
		t.Fatalf("settlement message=%s", messages)
	}
	assertPosition(story.storyNPCs, 2)
	assertPosition(other.storyNPCs, 1)
	assertPosition(engine, 1)
	if len(drainModeEvents(other))+len(drainModeEvents(free)) != 0 {
		t.Fatal("private settlement leaked to another player")
	}
	// A delayed old revision cannot undo the selected schedule.
	receipt.State.NativeDialogue = &baseline
	rig.hub.PublishScriptSettlement(receipt)
	drainModeEvents(story)
	assertPosition(story.storyNPCs, 2)
	for _, invalid := range []scriptevent.Settlement{
		{AccountID: 2, CharacterID: 1, ModeRevision: 7},
		{AccountID: 1, CharacterID: 1, ModeRevision: 6},
		{AccountID: 1, CharacterID: 999, ModeRevision: 7},
	} {
		rig.hub.PublishScriptSettlement(invalid)
	}
	if len(drainModeEvents(story)) != 0 {
		t.Fatal("mismatched account, mode or character received a settlement")
	}
}
