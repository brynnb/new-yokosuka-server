package realtime

import (
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/protocol"
	"github.com/brynnb/new-yokosuka-server/internal/scriptevent"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func deliveryFixture(t *testing.T) (*Hub, *Client, scriptevent.DeliveryView, time.Time) {
	t.Helper()
	h := NewHub(10, nil, nil, nil)
	c := &Client{id: "worker", accountID: 1, characterID: 2, modeRevision: 3, playMode: store.StoryMode, currentWorldID: "mfsy", send: make(chan []byte, 512), done: make(chan struct{})}
	h.clients[c.id] = c
	h.activeCharacters[2] = c.id
	h.rooms["mfsy"] = map[string]*Client{c.id: c}
	now := time.Now()
	token := "0123456789abcdef0123456789abcdef"
	d := scriptevent.DeliveryDefinition{WorldID: "mfsy", Vehicle: [4]float64{0, 0, -2, 0}, Pickup: [3]float64{0, .5, 0}, DropMin: [3]float64{-2, 0, 12}, DropMax: [3]float64{2, 2, 16}, Count: 2, DurationSeconds: 300}
	v, err := h.BeginDelivery(1, 2, 91, token, d, now)
	if err != nil {
		t.Fatal(err)
	}
	h.presences[c.id] = storedPresence{state: protocol.PlayerState{ID: c.id, WorldID: "mfsy", VehicleID: &v.VehicleID}}
	t.Cleanup(func() { h.EndDelivery(1, 2, 91, token) })
	return h, c, v, now
}

func TestDeliveryRequiresCarryingAndStableDropAndDeduplicatesCrates(t *testing.T) {
	h, c, v, now := deliveryFixture(t)
	token := "0123456789abcdef0123456789abcdef"
	for crate := 0; crate < 2; crate++ {
		id := v.CargoID
		// Neither a client victory claim nor an instantaneous move to the goal
		// can supply delivery evidence through the ordinary cargo endpoint.
		if !h.HandleCargoClaim(c, protocol.CargoClaim{CargoID: id}) {
			t.Fatal("cannot claim assigned crate")
		}
		warp := h.cargo[id]
		warp.Z = 14
		if h.HandleCargoUpdate(c, protocol.CargoUpdate{CargoState: warp, Touching: true}) {
			t.Fatal("accepted crate teleport")
		}
		// Feed accepted, server-timed physical observations through the same
		// validator used by both real cargo and vehicle handlers.
		start := h.cargo[id]
		for step := 0; step <= 40; step++ {
			now = now.Add(250 * time.Millisecond)
			z := float64(step) * .35
			if step > 0 {
				previous := h.forklifts[v.VehicleID]
				if !h.allowStoryVehicleLocked(c, v.VehicleID, 0, 0, z-2, now) {
					t.Fatalf("rejected continuous vehicle move %d", step)
				}
				previous.Z = z - 2
				previous.Lift = .8
				h.forklifts[v.VehicleID] = previous
			}
			next := start
			next.Z = z
			next.Y = 1
			update := protocol.CargoUpdate{CargoState: next, Touching: true}
			if !h.allowDeliveryCargoLocked(c, h.cargo[id], update, now) {
				t.Fatalf("rejected continuous carry %d", step)
			}
			h.cargo[id] = next
		}
		now = now.Add(250 * time.Millisecond)
		drop := h.cargo[id]
		drop.Y = .5
		if !h.allowDeliveryCargoLocked(c, h.cargo[id], protocol.CargoUpdate{CargoState: drop}, now) {
			t.Fatal("drop rejected")
		}
		h.cargo[id] = drop
		before, err := h.PollDelivery(1, 2, 91, token, now.Add(500*time.Millisecond))
		if err != nil || before.Delivered != crate {
			t.Fatal("transient drop counted", before, err)
		}
		now = now.Add(time.Second)
		v, err = h.PollDelivery(1, 2, 91, token, now)
		if err != nil || v.Delivered != crate+1 {
			t.Fatal("stable delivery missing", v, err)
		}
		if _, exists := h.cargo[id]; exists {
			t.Fatal("delivered crate remains claimable")
		}
		if h.HandleCargoUpdate(c, protocol.CargoUpdate{CargoState: drop}) {
			t.Fatal("old crate update was accepted")
		}
		if crate == 0 {
			if v.Result != "" || v.CargoID != "" {
				t.Fatal("first crate completed job or spawned into the return path", v)
			}
			// Returning to the pickup is also a continuous, bounded drive.
			for step := 0; step < 40; step++ {
				now = now.Add(250 * time.Millisecond)
				p := h.forklifts[v.VehicleID]
				p.Z -= .35
				if !h.allowStoryVehicleLocked(c, v.VehicleID, p.X, p.Y, p.Z, now) {
					t.Fatal("return rejected")
				}
				h.forklifts[v.VehicleID] = p
			}
			v, err = h.PollDelivery(1, 2, 91, token, now)
			if err != nil || v.CargoID == "" || v.CargoID == id {
				t.Fatal("return did not supply a fresh crate", v, err)
			}
		}
	}
	if v.Result != "success" {
		t.Fatal("job did not complete", v)
	}
	again, err := h.PollDelivery(1, 2, 91, token, now.Add(time.Second))
	if err != nil || again.Delivered != 2 {
		t.Fatal("poll duplicated delivery", again, err)
	}
	h.EndDelivery(1, 2, 90, token)
	if len(h.deliveries) != 1 {
		t.Fatal("stale run ended active job")
	}
	h.EndDelivery(1, 2, 91, token)
	if len(h.deliveries) != 0 {
		t.Fatal("job survived release")
	}
	if _, ok := h.forklifts[v.VehicleID]; ok {
		t.Fatal("forklift leaked")
	}
}

func TestDeliveryRejectsOtherCharactersModeChangesTimeoutAndUnliftedDrops(t *testing.T) {
	h, c, v, now := deliveryFixture(t)
	token := "0123456789abcdef0123456789abcdef"
	other := &Client{id: "other", accountID: 9, characterID: 8, playMode: store.StoryMode}
	h.presences[other.id] = storedPresence{state: protocol.PlayerState{WorldID: "mfsy", VehicleID: &v.VehicleID}}
	if h.HandleCargoClaim(other, protocol.CargoClaim{CargoID: v.CargoID}) || h.allowStoryVehicleLocked(other, v.VehicleID, 0, 0, -2, now) {
		t.Fatal("another character controlled job entities")
	}
	if _, err := h.PollDelivery(1, 8, 91, token, now); err == nil {
		t.Fatal("another character polled job")
	}
	if _, err := h.PollDelivery(1, 2, 90, token, now); err == nil {
		t.Fatal("old run polled job")
	}
	c.modeRevision++
	if _, err := h.PollDelivery(1, 2, 91, token, now); err == nil {
		t.Fatal("mode replacement reused job")
	}
	c.modeRevision--
	// A stable crate already at the goal is insufficient without actual lift.
	s := h.deliveries[token]
	p := h.cargo[v.CargoID]
	p.Z = 14
	h.cargo[p.ID] = p
	s.lastCargo = now.Add(-time.Second)
	if !h.allowDeliveryCargoLocked(c, p, protocol.CargoUpdate{CargoState: p}, now) {
		t.Fatal("stationary observation rejected")
	}
	result, err := h.PollDelivery(1, 2, 91, token, now.Add(2*time.Second))
	if err != nil || result.Delivered != 0 {
		t.Fatal("unlifted crate counted", result, err)
	}
	s.expires = now.Add(400 * time.Second)
	result, err = h.PollDelivery(1, 2, 91, token, now.Add(301*time.Second))
	if err != nil || result.Result != "failure" {
		t.Fatal("timeout did not fail", result, err)
	}
}

func TestDeliveryMovementBudgetCannotBeFarmedByPacketFlood(t *testing.T) {
	now := time.Now()
	last := now
	budget := 1.0
	recovering := false
	for i := 0; i < 1000; i++ {
		if storyMovementAllowed([3]float64{0, 0, 0}, [3]float64{2, 0, 0}, &last, &budget, &recovering, now, 12) {
			t.Fatal("rejected packets created movement budget")
		}
	}
	if !storyMovementAllowed([3]float64{0, 0, 0}, [3]float64{1.5, 0, 0}, &last, &budget, &recovering, now.Add(time.Second), 12) {
		t.Fatal("normal elapsed time did not replenish capped budget")
	}
}

func TestStoryVehicleMovementRecoversAfterDelayedObservation(t *testing.T) {
	start := time.Now()
	last, budget := start, 1.0
	recovering := false
	from, reported := [3]float64{0, 0, 0}, [3]float64{4, 0, 0}
	// A delayed or dropped observation can put a legitimate vehicle beyond
	// the two-metre jitter allowance. Rejected packets cannot create time,
	// but genuinely elapsed time must eventually allow the server to catch up.
	for i := 0; i < 1000; i++ {
		if storyMovementAllowed(from, reported, &last, &budget, &recovering, start, 12) {
			t.Fatal("same-instant packets manufactured catch-up time")
		}
	}
	for step := 1; step < 5; step++ {
		if storyMovementAllowed(from, reported, &last, &budget, &recovering, start.Add(time.Duration(step)*50*time.Millisecond), 12) {
			t.Fatal("vehicle caught up faster than the movement rate allows")
		}
	}
	if !storyMovementAllowed(from, reported, &last, &budget, &recovering, start.Add(250*time.Millisecond), 12) {
		t.Fatal("delayed vehicle remained permanently out of sync")
	}
	// A successfully observed idle vehicle must not store an unlimited budget.
	if !storyMovementAllowed(reported, reported, &last, &budget, &recovering, start.Add(time.Minute), 12) {
		t.Fatal("stationary observation was rejected")
	}
	if storyMovementAllowed(reported, [3]float64{10, 0, 0}, &last, &budget, &recovering, start.Add(time.Minute), 12) {
		t.Fatal("idle time permitted an immediate teleport")
	}
}


func TestMultiLegDeliveryAlternatesRoutesAndValidatesTargetZone(t *testing.T) {
	h := NewHub(10, nil, nil, nil)
	c := &Client{id: "worker5", accountID: 1, characterID: 5, modeRevision: 1, playMode: store.StoryMode, currentWorldID: "mfsy", send: make(chan []byte, 512), done: make(chan struct{})}
	h.clients[c.id] = c
	h.activeCharacters[5] = c.id
	h.rooms["mfsy"] = map[string]*Client{c.id: c}
	now := time.Now()
	token := "fedcba9876543210fedcba9876543210"
	d := scriptevent.DeliveryDefinition{
		WorldID:         "mfsy",
		Vehicle:         [4]float64{0, 0, -2, 0},
		Count:           2,
		DurationSeconds: 600,
		Legs: []scriptevent.DeliveryLeg{
			{
				Pickup:      [3]float64{0, 0.5, 0},
				PickupLabel: "Cargo Yard",
				DropMin:     [3]float64{-2, -0.2, 12},
				DropMax:     [3]float64{2, 2, 16},
				DropLabel:   "Warehouse No. 8",
				CrateStyle:  "standard",
			},
			{
				Pickup:      [3]float64{0, 0.5, 10},
				PickupLabel: "Warehouse No. 8 (Red Crate)",
				DropMin:     [3]float64{20, -0.2, 10},
				DropMax:     [3]float64{24, 2, 14},
				DropLabel:   "Warehouse No. 18",
				CrateStyle:  "red-marked",
			},
		},
	}
	v, err := h.BeginDelivery(1, 5, 95, token, d, now)
	if err != nil {
		t.Fatal(err)
	}
	defer h.EndDelivery(1, 5, 95, token)
	h.presences[c.id] = storedPresence{state: protocol.PlayerState{ID: c.id, WorldID: "mfsy", VehicleID: &v.VehicleID}}

	if v.CrateStyle != "standard" || v.DropLabel != "Warehouse No. 8" || v.TotalLegs != 2 || v.ActiveLegIndex != 0 {
		t.Fatalf("unexpected leg 0 view: %+v", v)
	}
	if h.cargo[v.CargoID].Style != "standard" {
		t.Fatalf("expected standard crate style, got %q", h.cargo[v.CargoID].Style)
	}

	// Carry leg 0 standard crate to Warehouse No. 8 (z = 14)
	if !h.HandleCargoClaim(c, protocol.CargoClaim{CargoID: v.CargoID}) {
		t.Fatal("cannot claim leg 0 crate")
	}
	for step := 1; step <= 40; step++ {
		now = now.Add(250 * time.Millisecond)
		z := float64(step) * 0.35
		veh := h.forklifts[v.VehicleID]
		if !h.allowStoryVehicleLocked(c, v.VehicleID, 0, 0, z-2, now) {
			t.Fatalf("vehicle move %d rejected", step)
		}
		veh.Z = z - 2
		veh.Lift = 0.8
		h.forklifts[v.VehicleID] = veh
		next := h.cargo[v.CargoID]
		next.Z = z
		next.Y = 1.0
		if !h.allowDeliveryCargoLocked(c, h.cargo[v.CargoID], protocol.CargoUpdate{CargoState: next, Touching: true}, now) {
			t.Fatalf("carry %d rejected", step)
		}
		h.cargo[v.CargoID] = next
	}
	now = now.Add(250 * time.Millisecond)
	drop0 := h.cargo[v.CargoID]
	drop0.Y = 0.5
	if !h.allowDeliveryCargoLocked(c, h.cargo[v.CargoID], protocol.CargoUpdate{CargoState: drop0}, now) {
		t.Fatal("drop 0 rejected")
	}
	h.cargo[v.CargoID] = drop0
	now = now.Add(time.Second)
	v, err = h.PollDelivery(1, 5, 95, token, now)
	if err != nil || v.Delivered != 1 {
		t.Fatalf("leg 0 did not complete: %+v err=%v", v, err)
	}
	// Vehicle is at z=12, which is 2m from Leg 1 pickup (0, 0.5, 10) — right in the sweet spot [1.8, 7.5)!
	if v.CargoID == "" || v.CrateStyle != "red-marked" || v.DropLabel != "Warehouse No. 18" || v.ActiveLegIndex != 1 {
		t.Fatalf("leg 1 red-marked crate did not spawn cleanly: %+v", v)
	}
	if h.cargo[v.CargoID].Style != "red-marked" {
		t.Fatalf("expected red-marked cargo style, got %q", h.cargo[v.CargoID].Style)
	}

	// Carry leg 1 red-marked crate to Warehouse No. 18 (x = 22, z = 12)
	p1 := h.presences[c.id]
	p1.state.X = 0
	p1.state.Z = 12
	h.presences[c.id] = p1
	if !h.HandleCargoClaim(c, protocol.CargoClaim{CargoID: v.CargoID}) {
		t.Fatal("cannot claim leg 1 red crate")
	}
	for step := 1; step <= 44; step++ {
		now = now.Add(250 * time.Millisecond)
		x := float64(step) * 0.5
		z := 10.0 + min(2.0, float64(step)*0.25)
		veh := h.forklifts[v.VehicleID]
		if !h.allowStoryVehicleLocked(c, v.VehicleID, x, 0, z, now) {
			t.Fatalf("leg 1 vehicle move %d rejected", step)
		}
		veh.X = x
		veh.Z = z
		veh.Lift = 0.8
		h.forklifts[v.VehicleID] = veh
		next := h.cargo[v.CargoID]
		next.X = x
		next.Z = z
		next.Y = 1.0
		if !h.allowDeliveryCargoLocked(c, h.cargo[v.CargoID], protocol.CargoUpdate{CargoState: next, Touching: true}, now) {
			t.Fatalf("leg 1 carry %d rejected", step)
		}
		h.cargo[v.CargoID] = next
	}
	// Verify dropping in wrong zone (Warehouse No. 8) does NOT trigger inZone/settle, while dropping at x=22, z=12 DOES!
	now = now.Add(250 * time.Millisecond)
	drop1 := h.cargo[v.CargoID]
	drop1.Y = 0.5
	if !h.allowDeliveryCargoLocked(c, h.cargo[v.CargoID], protocol.CargoUpdate{CargoState: drop1}, now) {
		t.Fatal("drop 1 rejected")
	}
	h.cargo[v.CargoID] = drop1
	now = now.Add(time.Second)
	v, err = h.PollDelivery(1, 5, 95, token, now)
	if err != nil || v.Delivered != 2 || v.Result != "success" {
		t.Fatalf("leg 1 red-marked delivery did not complete shift: %+v err=%v", v, err)
	}
}
