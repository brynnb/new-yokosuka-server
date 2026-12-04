package realtime

import (
	"math"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/protocol"
	"github.com/brynnb/new-yokosuka-server/internal/scriptevent"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestServerCargoPhysicsLiftsCarriesDropsWithoutOwnershipLock(t *testing.T) {
	h := NewHub(10, nil, nil, nil)
	c1 := &Client{id: "driver-1", accountID: 1, characterID: 1, playMode: store.FreeRoamMode, currentWorldID: "mfsy", send: make(chan []byte, 128), done: make(chan struct{})}
	c2 := &Client{id: "driver-2", accountID: 2, characterID: 2, playMode: store.FreeRoamMode, currentWorldID: "mfsy", send: make(chan []byte, 128), done: make(chan struct{})}
	h.clients[c1.id] = c1
	h.clients[c2.id] = c2
	h.rooms["mfsy"] = map[string]*Client{c1.id: c1, c2.id: c2}

	h.forklifts["fl-1"] = protocol.ForkliftState{ID: "fl-1", WorldID: "mfsy", X: 0, Y: 0, Z: -1.2, Yaw: 0, Lift: 0.4, QW: 1}
	h.forklifts["fl-2"] = protocol.ForkliftState{ID: "fl-2", WorldID: "mfsy", X: 0, Y: 0, Z: 20.0, Yaw: 0, Lift: 0.0, QW: 1}
	h.cargo["crate-1"] = protocol.CargoState{ID: "crate-1", WorldID: "mfsy", X: 0, Y: 0.6, Z: 0, QW: 1, Sleeping: true}
	h.cargoSpawns["crate-1"] = cargoSpawnPosition{x: 0, y: 0.6, z: 0}

	now := time.Now()
	// Driver 1 lifts and carries crate-1 without any cargo_claim or cargo_update!
	h.stepCargoPhysicsLocked(0.05, now)
	got := h.cargo["crate-1"]
	if got.OwnerID != "" || got.ClaimExpiresAtMs != 0 {
		t.Fatalf("expected zero ownership lock, got owner=%q exp=%d", got.OwnerID, got.ClaimExpiresAtMs)
	}
	if h.cargoCarriedBy["crate-1"] != "fl-1" {
		t.Fatalf("expected fl-1 to carry crate-1, got %q", h.cargoCarriedBy["crate-1"])
	}
	if got.Y < 0.9 {
		t.Fatalf("expected crate lifted above 0.9m, got %.2f", got.Y)
	}

	// Driver 1 drives forward to Z=5, crate follows seamlessly
	fl1 := h.forklifts["fl-1"]
	fl1.Z = 5.0
	h.forklifts["fl-1"] = fl1
	now = now.Add(50 * time.Millisecond)
	h.stepCargoPhysicsLocked(0.05, now)
	got = h.cargo["crate-1"]
	if math.Abs(got.Z-6.2) > 0.4 {
		t.Fatalf("expected crate near Z=6.2 on forks, got %.2f", got.Z)
	}

	// Driver 1 lowers forks to release, Driver 2 immediately picks it up on the next tick with zero cooldown!
	fl1.Lift = 0.0
	fl1.Z = 2.0
	h.forklifts["fl-1"] = fl1
	now = now.Add(50 * time.Millisecond)
	h.stepCargoPhysicsLocked(0.05, now)
	if h.cargoCarriedBy["crate-1"] != "" {
		t.Fatalf("expected crate released when lift lowered, still carried by %q", h.cargoCarriedBy["crate-1"])
	}
	// Let it land on ground and settle
	for i := 0; i < 30; i++ {
		now = now.Add(50 * time.Millisecond)
		h.stepCargoPhysicsLocked(0.05, now)
	}
	landed := h.cargo["crate-1"]
	if math.Abs(landed.Y-0.6) > 0.02 || !landed.Sleeping {
		t.Fatalf("expected crate landed and sleeping at Y=0.6, got Y=%.3f sleeping=%v", landed.Y, landed.Sleeping)
	}

	// Driver 2 drives right up and lifts immediately (no ownership lock, no 500ms wait!)
	fl2 := h.forklifts["fl-2"]
	fl2.X = landed.X
	fl2.Z = landed.Z - 1.2
	fl2.Lift = 0.4
	h.forklifts["fl-2"] = fl2
	now = now.Add(50 * time.Millisecond)
	h.stepCargoPhysicsLocked(0.05, now)
	if h.cargoCarriedBy["crate-1"] != "fl-2" {
		t.Fatalf("expected fl-2 to immediately lift crate without lock, got %q", h.cargoCarriedBy["crate-1"])
	}
}

func TestServerCargoPhysicsCompletesStoryDeliveryWithoutClientCargoUpdates(t *testing.T) {
	h := NewHub(10, nil, nil, nil)
	c := &Client{id: "worker", accountID: 1, characterID: 2, modeRevision: 1, playMode: store.StoryMode, currentWorldID: "mfsy", send: make(chan []byte, 256), done: make(chan struct{})}
	h.clients[c.id] = c
	h.activeCharacters[2] = c.id
	h.rooms["mfsy"] = map[string]*Client{c.id: c}
	now := time.Now()
	token := "11112222333344445555666677778888"
	def := scriptevent.DeliveryDefinition{
		WorldID:         "mfsy",
		Vehicle:         [4]float64{0, 0, -1.2, 0},
		Pickup:          [3]float64{0, 0.6, 0},
		DropMin:         [3]float64{-2, -0.2, 12},
		DropMax:         [3]float64{2, 2.2, 16},
		Count:           1,
		DurationSeconds: 300,
	}
	v, err := h.BeginDelivery(1, 2, 77, token, def, now)
	if err != nil {
		t.Fatal(err)
	}
	defer h.EndDelivery(1, 2, 77, token)

	// Drive forklift purely via forklift state updates — ZERO cargo_claim or cargo_update calls!
	for step := 0; step < 80; step++ {
		now = now.Add(50 * time.Millisecond)
		fl := h.forklifts[v.VehicleID]
		fl.Lift = 0.5
		fl.Z = -1.2 + float64(step)*0.175
		h.forklifts[v.VehicleID] = fl
		h.stepCargoPhysicsLocked(0.05, now)
	}
	// Lower forks inside the drop zone (Z ~ 14) and let crate settle for > 1s
	fl := h.forklifts[v.VehicleID]
	fl.Lift = 0.0
	h.forklifts[v.VehicleID] = fl
	for step := 0; step < 40; step++ {
		now = now.Add(50 * time.Millisecond)
		h.stepCargoPhysicsLocked(0.05, now)
	}
	view, err := h.PollDelivery(1, 2, 77, token, now)
	if err != nil {
		t.Fatal(err)
	}
	if view.Delivered != 1 || view.Result != "success" {
		t.Fatalf("expected server-authoritative delivery success without client cargo updates, got %+v", view)
	}
}


func TestSixSimultaneousStoryForkliftsSpawnWithoutOverlapping(t *testing.T) {
	h := NewHub(10, nil, nil, nil)
	h.rooms["mfsy"] = map[string]*Client{}
	now := time.Now()
	def := scriptevent.DeliveryDefinition{
		WorldID:         "mfsy",
		Vehicle:         [4]float64{-15.821, 0, 118.673, 1.302167},
		Pickup:          [3]float64{-11.964, 0.6, 119.735},
		DropMin:         [3]float64{93.5, -0.2, 55.5},
		DropMax:         [3]float64{98.5, 2.2, 60.5},
		Count:           5,
		DurationSeconds: 1800,
	}
	var spawned []protocol.ForkliftState
	for i := 0; i < 6; i++ {
		cid := int64(100 + i)
		pid := "worker-slot-" + string(rune('a'+i))
		c := &Client{id: pid, accountID: cid, characterID: cid, modeRevision: 1, playMode: store.StoryMode, currentWorldID: "mfsy", send: make(chan []byte, 64), done: make(chan struct{})}
		h.clients[pid] = c
		h.activeCharacters[cid] = pid
		h.rooms["mfsy"][pid] = c
		token := string(rune('1'+i)) + "0000000000000000000000000000000"
		v, err := h.BeginDelivery(cid, cid, cid, token, def, now)
		if err != nil {
			t.Fatalf("player %d failed to begin delivery: %v", i, err)
		}
		fl := h.forklifts[v.VehicleID]
		spawned = append(spawned, fl)
	}
	for i := 0; i < len(spawned); i++ {
		for j := i + 1; j < len(spawned); j++ {
			dist := math.Hypot(spawned[i].X-spawned[j].X, spawned[i].Z-spawned[j].Z)
			if dist < 3.4 {
				t.Fatalf("forklifts %d and %d overlapped at %.2fm apart: (%.2f,%.2f) vs (%.2f,%.2f)",
					i, j, dist, spawned[i].X, spawned[i].Z, spawned[j].X, spawned[j].Z)
			}
		}
	}
}
