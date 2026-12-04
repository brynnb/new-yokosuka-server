package realtime

import (
	"errors"
	"math"
	"regexp"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/protocol"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

var vehicleChallengeTokenPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

// Both Story deliveries and races borrow ordinary networked forklifts. Keep
// identity, expiry and bounded movement at this shared authority boundary.
type storyVehicleLease struct {
	accountID, characterID, runID, modeRevision int64
	playerID, token, vehicleID, worldID         string
	deadline, expires, lastVehicle              time.Time
	vehicleBudget                               float64
	vehicleRecovering                           bool
}

func (s *storyVehicleLease) matches(account, character, run int64) bool {
	return s.accountID == account && s.characterID == character && s.runID == run
}

func (s *storyVehicleLease) valid(client *Client, now time.Time) bool {
	return client != nil && client.id == s.playerID && client.accountID == s.accountID &&
		client.characterID == s.characterID && client.playMode == store.StoryMode &&
		client.modeRevision == s.modeRevision && client.worldID() == s.worldID && !now.After(s.expires)
}

func (h *Hub) storyVehicleForTokenLocked(token string) *storyVehicleLease {
	if s := h.deliveries[token]; s != nil {
		return s.storyVehicleLease
	}
	if s := h.races[token]; s != nil {
		return s.storyVehicleLease
	}
	return nil
}

func (h *Hub) storyVehicleForIDLocked(id string) *storyVehicleLease {
	for _, s := range h.deliveries {
		if s.vehicleID == id {
			return s.storyVehicleLease
		}
	}
	for _, s := range h.races {
		if s.vehicleID == id {
			return s.storyVehicleLease
		}
	}
	return nil
}

const storyVehicleMinSpawnSpacing = 3.2

// Verified obstacle-free 6-slot harbor forklift bays derived from MFSY native
// collision walls (every slot has >= 2.6m wall clearance, >= 3.6m inter-slot
// spacing, and >= 3.0m clearance from the active pickup crate).
var harborStoryVehicleBays = []struct {
	anchor [2]float64
	slots  [6][4]float64
}{
	{
		// Cargo Yard / Dispatch (Days 1, 2, 5 & Forklift Training)
		anchor: [2]float64{-15.821, 118.673},
		slots: [6][4]float64{
			{-15.821, 0, 118.673, 1.302167},
			{-14.689, 0, 122.096, 1.302167},
			{-16.953, 0, 115.250, 1.302167},
			{-18.546, 0, 121.035, 1.302167},
			{-19.678, 0, 117.611, 1.302167},
			{-17.413, 0, 124.458, 1.302167},
		},
	},
	{
		// Warehouse No. 11 (Day 3)
		anchor: [2]float64{-45.207, 97.621},
		slots: [6][4]float64{
			{-45.207, 0, 97.621, 0.785398},
			{-40.257, 0, 95.500, 0.785398},
			{-43.793, 0, 90.550, 0.785398},
			{-49.450, 0, 93.379, 0.785398},
			{-48.036, 0, 100.450, 0.785398},
			{-52.278, 0, 96.207, 0.785398},
		},
	},
	{
		// Warehouse No. 15 (Day 4)
		anchor: [2]float64{-58.500, 59.500},
		slots: [6][4]float64{
			{-58.500, 0, 59.500, 0.785398},
			{-59.207, 0, 63.036, 0.785398},
			{-62.036, 0, 60.207, 0.785398},
			{-54.964, 0, 58.793, 0.785398},
			{-59.207, 0, 55.964, 0.785398},
			{-62.743, 0, 56.672, 0.785398},
		},
	},
}

func (h *Hub) isVehicleSpotClearLocked(world string, x, z float64) bool {
	for _, existing := range h.forklifts {
		if existing.WorldID != world {
			continue
		}
		if math.Hypot(existing.X-x, existing.Z-z) < storyVehicleMinSpawnSpacing {
			return false
		}
	}
	return true
}

func (h *Hub) resolveStoryVehicleSpawnLocked(world string, pose [4]float64) [4]float64 {
	if world == "mfsy" {
		for _, bay := range harborStoryVehicleBays {
			if math.Hypot(pose[0]-bay.anchor[0], pose[2]-bay.anchor[1]) < 4.0 {
				for _, slot := range bay.slots {
					if h.isVehicleSpotClearLocked(world, slot[0], slot[2]) {
						return slot
					}
				}
				return bay.slots[0]
			}
		}
	}
	if h.isVehicleSpotClearLocked(world, pose[0], pose[2]) {
		return pose
	}
	// Fallback 6-slot staggered lane grid for non-harbor worlds (e.g. race grid or tests).
	fwdX, fwdZ := math.Sin(pose[3]), math.Cos(pose[3])
	rightX, rightZ := math.Cos(pose[3]), -math.Sin(pose[3])
	offsets := [][2]float64{
		{3.6, 0},
		{-3.6, 0},
		{0, -3.6},
		{3.6, -3.6},
		{-3.6, -3.6},
	}
	for _, off := range offsets {
		cx := pose[0] + rightX*off[0] + fwdX*off[1]
		cz := pose[2] + rightZ*off[0] + fwdZ*off[1]
		if h.isVehicleSpotClearLocked(world, cx, cz) {
			return [4]float64{cx, pose[1], cz, pose[3]}
		}
	}
	return pose
}

func (h *Hub) createStoryVehicleLocked(account, character, run int64, token, world string, pose [4]float64, duration time.Duration, now time.Time) (*storyVehicleLease, protocol.ForkliftState, error) {
	client := h.clients[h.activeCharacters[character]]
	if !vehicleChallengeTokenPattern.MatchString(token) || run <= 0 || client == nil || client.accountID != account || client.playMode != store.StoryMode || client.worldID() != world {
		return nil, protocol.ForkliftState{}, errors.New("vehicle challenge requires its connected Story character and world")
	}
	if h.storyVehicleForTokenLocked(token) != nil {
		return nil, protocol.ForkliftState{}, errors.New("vehicle challenge token already in use")
	}
	for _, d := range h.deliveries {
		if d.characterID == character {
			return nil, protocol.ForkliftState{}, errors.New("vehicle challenge already active")
		}
	}
	for _, r := range h.races {
		if r.characterID == character {
			return nil, protocol.ForkliftState{}, errors.New("vehicle challenge already active")
		}
	}
	s := &storyVehicleLease{accountID: account, characterID: character, runID: run, modeRevision: client.modeRevision, playerID: client.id, token: token, worldID: world,
		vehicleID: "forklift-" + token[:12], deadline: now.Add(duration), expires: now.Add(time.Minute), lastVehicle: now, vehicleBudget: 1}
	if _, exists := h.forklifts[s.vehicleID]; exists {
		return nil, protocol.ForkliftState{}, errors.New("vehicle challenge identity collision")
	}
	resolved := h.resolveStoryVehicleSpawnLocked(world, pose)
	v := initialForkliftState(s.vehicleID, world, resolved[0], resolved[2], resolved[3], now.UnixMilli())
	v.Y, v.OwnerID = resolved[1], client.id
	h.forklifts[v.ID], h.forkliftOwners[v.ID] = v, client.id
	return s, v, nil
}

// Successful observations retain only the fixed jitter allowance. After a
// rejection, accumulate only real elapsed time until the reported pose is
// reachable at the permitted speed; otherwise a lost or delayed update more
// than two metres away can never be accepted, even after minutes of driving.
// Rejected packet floods cannot create time or earn additional allowance.
func storyMovementAllowed(previous, next [3]float64, last *time.Time, budget *float64, recovering *bool, now time.Time, speed float64) bool {
	distance := math.Sqrt(math.Pow(next[0]-previous[0], 2) + math.Pow(next[1]-previous[1], 2) + math.Pow(next[2]-previous[2], 2))
	if math.IsNaN(distance) || math.IsInf(distance, 0) {
		return false
	}
	dt := max(0, now.Sub(*last).Seconds())
	*last = now
	*budget += dt * speed
	if !*recovering {
		*budget = math.Min(2, *budget)
	}
	if distance > *budget {
		*recovering = true
		return false
	}
	*budget = math.Min(2, *budget-distance)
	*recovering = false
	return true
}

func (h *Hub) allowStoryVehicleLocked(client *Client, id string, x, y, z float64, now time.Time) bool {
	s := h.storyVehicleForIDLocked(id)
	if s == nil {
		return true
	}
	if !s.valid(client, now) || now.After(s.deadline) {
		return false
	}
	p := h.forklifts[id]
	if race := h.races[s.token]; race != nil && (race.startsAt.IsZero() || now.Before(race.startsAt)) && math.Hypot(x-p.X, z-p.Z) > .25 {
		return false
	}
	return storyMovementAllowed([3]float64{p.X, p.Y, p.Z}, [3]float64{x, y, z}, &s.lastVehicle, &s.vehicleBudget, &s.vehicleRecovering, now, 12)
}

func (h *Hub) scheduleStoryVehicleExpiry(token string) {
	time.AfterFunc(time.Minute, func() {
		h.mu.RLock()
		s := h.storyVehicleForTokenLocked(token)
		if s == nil {
			h.mu.RUnlock()
			return
		}
		expired := !time.Now().Before(s.expires)
		account, character, run := s.accountID, s.characterID, s.runID
		isRace := h.races[token] != nil
		h.mu.RUnlock()
		if !expired {
			h.scheduleStoryVehicleExpiry(token)
		} else if isRace {
			h.EndRace(account, character, run, token)
		} else {
			h.EndDelivery(account, character, run, token)
		}
	})
}
