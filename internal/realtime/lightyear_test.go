package realtime

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/protocol"
	"github.com/brynnb/new-yokosuka-server/internal/worldstate"
)

func TestLightyearPingPongAndWorkerIntegration(t *testing.T) {
	workerPath := DiscoverPhysicsWorkerPath()
	if workerPath == "" {
		t.Skip("physics worker script not found")
	}

	logger := log.New(io.Discard, "", 0)
	clock, err := worldstate.NewClock(time.Now(), "summer")
	if err != nil {
		t.Fatalf("world clock: %v", err)
	}
	world := worldstate.NewManager(clock)
	hub := NewHub(10, world, logger, nil)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	worker, err := StartPhysicsWorker(ctx, workerPath, logger, hub.ApplyLightyearWorkerState)
	if err != nil {
		t.Fatalf("failed to start physics worker: %v", err)
	}
	defer worker.Close()
	hub.SetPhysicsWorker(worker)

	c1 := &Client{
		hub:           hub,
		id:            "p_ly_1",
		name:          "Player1",
		selfName:      "Player1",
		send:          make(chan []byte, 256),
		replace:       make(chan []byte, 1),
		done:          make(chan struct{}),
		lyInputTokens: 20,
		lyInputLast:   time.Now(),
		lyPingTokens:  5,
		lyPingLast:    time.Now(),
	}
	c2 := &Client{
		hub:           hub,
		id:            "p_ly_2",
		name:          "Player2",
		selfName:      "Player2",
		send:          make(chan []byte, 256),
		replace:       make(chan []byte, 1),
		done:          make(chan struct{}),
		lyInputTokens: 20,
		lyInputLast:   time.Now(),
		lyPingTokens:  5,
		lyPingLast:    time.Now(),
	}
	hub.mu.Lock()
	hub.clients[c1.id] = c1
	hub.clients[c2.id] = c2
	hub.mu.Unlock()

	fl1 := "forklift-1"
	fl2 := "forklift-2"
	if !hub.HandlePresence(c1, protocol.Presence{
		Header:    protocol.NewHeader(protocol.TypePresence),
		WorldID:   "ma00",
		AvatarID:  "ryo",
		X:         -0.8,
		Y:         0,
		Z:         33,
		Yaw:       3.14159,
		Movement:  "idle",
		Sequence:  1,
		VehicleID: &fl1,
	}) {
		t.Fatalf("HandlePresence c1 failed")
	}
	if !hub.HandlePresence(c2, protocol.Presence{
		Header:    protocol.NewHeader(protocol.TypePresence),
		WorldID:   "ma00",
		AvatarID:  "ryo",
		X:         1.6,
		Y:         0,
		Z:         33,
		Yaw:       3.14159,
		Movement:  "idle",
		Sequence:  1,
		VehicleID: &fl2,
	}) {
		t.Fatalf("HandlePresence c2 failed")
	}

	// Verify unauthorized input (c1 trying to drive c2's forklift-2) is rejected.
	if hub.HandleLightyearInput(c1, protocol.LightyearInput{
		Header:     protocol.NewHeader(protocol.TypeLightyearInput),
		WorldID:    "ma00",
		ForkliftID: fl2,
		EndTick:    5,
		Items:      []json.RawMessage{json.RawMessage(`{"v":{"t":1,"s":0,"l":0}}`)},
	}) {
		t.Fatalf("expected unauthorized forklift input to be rejected")
	}

	// Send Lightyear ping and verify immediate ly_pong response.
	if !hub.HandleLightyearPing(c1, protocol.LightyearPing{
		Header:       protocol.NewHeader(protocol.TypeLightyearPing),
		PingID:       7,
		ClientSentMs: 1234.5,
	}) {
		t.Fatalf("HandleLightyearPing failed")
	}

	// Send authorized Lightyear 5-tick redundant drive + lift input for forklift-1!
	items := []json.RawMessage{
		json.RawMessage(`{"v":{"t":0.9,"s":0,"l":0.8}}`),
		json.RawMessage(`"s"`),
		json.RawMessage(`"s"`),
		json.RawMessage(`"s"`),
		json.RawMessage(`"s"`),
	}
	if !hub.HandleLightyearInput(c1, protocol.LightyearInput{
		Header:     protocol.NewHeader(protocol.TypeLightyearInput),
		WorldID:    "ma00",
		ForkliftID: fl1,
		EndTick:    10,
		Items:      items,
	}) {
		t.Fatalf("authorized HandleLightyearInput failed")
	}

	// Wait for pong + authoritative ly_state broadcasts showing forklift-1 moving & lifting!
	deadline := time.After(3 * time.Second)
	gotPong := false
	gotMovedState := false
	gotRebroadcast := false

	for !(gotPong && gotMovedState && gotRebroadcast) {
		select {
		case raw := <-c1.send:
			var hdr protocol.Header
			if err := json.Unmarshal(raw, &hdr); err != nil {
				continue
			}
			switch hdr.Type {
			case protocol.TypeLightyearPong:
				var pong protocol.LightyearPong
				if err := json.Unmarshal(raw, &pong); err != nil {
					t.Fatalf("decode pong: %v", err)
				}
				if pong.PingID == 7 && pong.ClientSentMs == 1234.5 && pong.ServerProcessMs >= 0 {
					gotPong = true
				}
			case protocol.TypeLightyearState:
				var st protocol.LightyearState
				if err := json.Unmarshal(raw, &st); err != nil {
					t.Fatalf("decode state: %v", err)
				}
				if st.WorldID != "ma00" || len(st.Crates) < 3 {
					continue
				}
				if inp, ok := st.Inputs[fl1]; ok && len(inp.Items) > 0 {
					gotRebroadcast = true
				}
				for _, b := range st.Forklifts {
					if b.ID == fl1 && b.Lift > 0.08 && b.P[2] < 32.9 {
						gotMovedState = true
					}
				}
			}
		case <-deadline:
			t.Fatalf("timed out waiting for Lightyear messages: gotPong=%v gotMovedState=%v gotRebroadcast=%v",
				gotPong, gotMovedState, gotRebroadcast)
		}
	}

	// Confirm Hub state reflects the worker's authoritative pose.
	hub.mu.RLock()
	updatedFL := hub.forklifts[fl1]
	hub.mu.RUnlock()
	if updatedFL.Lift <= 0.08 || updatedFL.Z >= 32.9 {
		t.Fatalf("expected Hub forklift-1 state synced from Rapier worker, got Z=%v Lift=%v", updatedFL.Z, updatedFL.Lift)
	}
}
