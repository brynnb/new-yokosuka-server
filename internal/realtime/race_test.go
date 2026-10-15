package realtime

import (
	"math"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/protocol"
	"github.com/brynnb/new-yokosuka-server/internal/scriptevent"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestRaceGridTemplatesDoNotSpawnParkedObstacles(t *testing.T) {
	if len(vehicleSpawnManifest.Worlds["ma00race"].RaceGrid) != 5 {
		t.Fatal("original race grid templates missing")
	}
	for _, vehicle := range initialForkliftStates() {
		if vehicle.WorldID == "ma00race" {
			t.Fatal("unused racer blocks the course", vehicle)
		}
	}
	if len(vehicleSpawnManifest.Worlds["ma00"].Forklifts) != 5 {
		t.Fatal("practice fleet was changed")
	}
}

func TestStoryRaceRequiresFreshDrivenOrderedGatesForAllThreeLaps(t *testing.T) {
	h := NewHub(10, nil, nil, nil)
	c := &Client{id: "racer", accountID: 1, characterID: 2, modeRevision: 3, playMode: store.StoryMode, currentWorldID: "ma00race", send: make(chan []byte, 512), done: make(chan struct{})}
	h.clients[c.id] = c
	h.activeCharacters[2] = c.id
	h.rooms[c.currentWorldID] = map[string]*Client{c.id: c}
	now := time.Now()
	token := "0123456789abcdef0123456789abcdef"
	d := scriptevent.RaceDefinition{WorldID: "ma00race", Vehicle: [4]float64{63, 0, 102, math.Pi / 2}, DurationSeconds: 1800}
	v, err := h.BeginRace(1, 2, 91, token, d, now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.EndRace(1, 2, 91, token) })
	// Slow model preparation cannot consume the countdown or finish the race.
	now = now.Add(10 * time.Second)
	v, err = h.PollRace(1, 2, 91, token, now)
	if err != nil || v.CountdownMs != 3000 || v.Passed != 0 {
		t.Fatal("preparation spent race time", v, err)
	}
	other := &Client{id: "other", accountID: 4, characterID: 5, playMode: store.StoryMode, currentWorldID: "ma00race"}
	if h.allowStoryVehicleLocked(other, v.VehicleID, 63, 0, 102, now) {
		t.Fatal("another player drove the assigned vehicle")
	}
	if _, err = h.PollRace(4, 5, 91, token, now); err == nil {
		t.Fatal("another player polled the race")
	}
	h.presences[c.id] = storedPresence{state: protocol.PlayerState{ID: c.id, WorldID: "ma00race", VehicleID: &v.VehicleID}}
	v, err = h.PollRace(1, 2, 91, token, now)
	if err != nil || v.CountdownMs != 3000 {
		t.Fatal(v, err)
	}
	if h.allowStoryVehicleLocked(c, v.VehicleID, 65, 0, 102, now) {
		t.Fatal("vehicle moved during countdown")
	}
	now = now.Add(3 * time.Second)
	if h.allowStoryVehicleLocked(c, v.VehicleID, 96, 0, 107, now) {
		t.Fatal("race accepted a checkpoint teleport")
	}
	course := scriptevent.ForkliftRaceCourse()
	move := func(x, z float64) {
		t.Helper()
		start := h.forklifts[v.VehicleID]
		distance := math.Hypot(x-start.X, z-start.Z)
		steps := max(1, int(math.Ceil(distance)))
		for step := 1; step <= steps; step++ {
			now = now.Add(125 * time.Millisecond)
			p := h.forklifts[v.VehicleID]
			p.X = start.X + (x-start.X)*float64(step)/float64(steps)
			p.Z = start.Z + (z-start.Z)*float64(step)/float64(steps)
			if !h.allowStoryVehicleLocked(c, v.VehicleID, p.X, p.Y, p.Z, now) {
				t.Fatalf("continuous driving rejected at %d/%d", step, steps)
			}
			p.UpdatedAtMs = now.UnixMilli()
			h.forklifts[v.VehicleID] = p
			v, err = h.PollRace(1, 2, 91, token, now)
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	// Standing at a later gate cannot shortcut the ordered route.
	move(35, 105)
	if v.Passed != 0 {
		t.Fatal("unordered gate counted", v)
	}
	for lap := 0; lap < course.Laps; lap++ {
		for _, gate := range course.Checkpoints {
			move(gate.X, gate.Z)
			before := v.Passed
			v, err = h.PollRace(1, 2, 91, token, now.Add(time.Millisecond))
			if err != nil || v.Passed != before {
				t.Fatal("polling manufactured a new observation", v, err)
			}
		}
		if v.Passed != (lap+1)*len(course.Checkpoints) || (lap < 2 && v.Result != "") {
			t.Fatal("incorrect lap/result", v)
		}
	}
	if v.Result != "success" {
		t.Fatal("complete driven course did not finish", v)
	}
	h.EndRace(1, 2, 91, "ffffffffffffffffffffffffffffffff")
	if h.races[token] == nil {
		t.Fatal("stale cleanup ended the live race")
	}
	h.EndRace(1, 2, 91, token)
	if _, exists := h.forklifts[v.VehicleID]; exists || len(h.races) != 0 {
		t.Fatal("race vehicle or lease leaked")
	}
}

func TestRaceModeWorldAndExpiryFencesDoNotAffectOrdinaryVehicles(t *testing.T) {
	for _, kind := range []string{"free-roam", "wrong-world", "expired", "old-mode"} {
		t.Run(kind, func(t *testing.T) {
			h := NewHub(10, nil, nil, nil)
			c := &Client{id: "racer", accountID: 1, characterID: 2, modeRevision: 3, playMode: store.StoryMode, currentWorldID: "ma00race", send: make(chan []byte, 512), done: make(chan struct{})}
			h.clients[c.id] = c
			h.activeCharacters[2] = c.id
			now := time.Now()
			token := "0123456789abcdef0123456789abcdef"
			d := scriptevent.RaceDefinition{WorldID: "ma00race", Vehicle: [4]float64{63, 0, 102, math.Pi / 2}, DurationSeconds: 60}
			v, err := h.BeginRace(1, 2, 91, token, d, now)
			if err != nil {
				t.Fatal(err)
			}
			defer h.EndRace(1, 2, 91, token)
			switch kind {
			case "free-roam":
				c.playMode = store.FreeRoamMode
			case "wrong-world":
				c.currentWorldID = "ma00"
			case "expired":
				now = now.Add(2 * time.Minute)
			case "old-mode":
				c.modeRevision++
			}
			if _, err = h.PollRace(1, 2, 91, token, now); err == nil {
				t.Fatal("superseded race still valid")
			}
			if h.allowStoryVehicleLocked(c, v.VehicleID, 63, 0, 102, now) {
				t.Fatal("superseded racer still controlled its vehicle")
			}
			if !h.allowStoryVehicleLocked(c, "forklift-1", 0, 0, 0, now) {
				t.Fatal("Story lease affected an ordinary vehicle")
			}
		})
	}
}
