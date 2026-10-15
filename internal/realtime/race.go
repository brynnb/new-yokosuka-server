package realtime

import (
	"errors"
	"math"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/protocol"
	"github.com/brynnb/new-yokosuka-server/internal/scriptevent"
)

type raceSession struct {
	*storyVehicleLease
	definition     scriptevent.RaceDefinition
	course         scriptevent.RaceCourse
	startsAt       time.Time
	lastObservedMs int64
	passed         int
	result         string
}

func (s *raceSession) view(now time.Time) scriptevent.RaceView {
	countdown, elapsed := int64(3000), int64(0)
	if !s.startsAt.IsZero() {
		countdown = max(0, s.startsAt.Sub(now).Milliseconds())
		elapsed = max(0, now.Sub(s.startsAt).Milliseconds())
	}
	return scriptevent.RaceView{VehicleID: s.vehicleID, WorldID: s.worldID, Lap: min(s.course.Laps, s.passed/len(s.course.Checkpoints)+1), Laps: s.course.Laps,
		Checkpoint: s.passed % len(s.course.Checkpoints), Passed: s.passed, CountdownMs: countdown, ElapsedMs: elapsed, RemainingMs: max(0, s.deadline.Sub(now).Milliseconds()), Result: s.result}
}
func (h *Hub) BeginRace(account, character, run int64, token string, d scriptevent.RaceDefinition, now time.Time) (scriptevent.RaceView, error) {
	if err := d.Validate(); err != nil {
		return scriptevent.RaceView{}, err
	}
	h.mu.Lock()
	lease, v, err := h.createStoryVehicleLocked(account, character, run, token, d.WorldID, d.Vehicle, time.Duration(d.DurationSeconds)*time.Second, now)
	if err != nil {
		h.mu.Unlock()
		return scriptevent.RaceView{}, err
	}
	s := &raceSession{storyVehicleLease: lease, definition: d, course: scriptevent.ForkliftRaceCourse(), lastObservedMs: now.UnixMilli()}
	if h.races == nil {
		h.races = map[string]*raceSession{}
	}
	h.races[token] = s
	view, recipients := s.view(now), h.roomRecipientsLocked(d.WorldID, "")
	h.mu.Unlock()
	h.sendMany(recipients, protocol.ForkliftStateEvent{Header: protocol.NewHeader(protocol.TypeForkliftState), Forklift: v})
	h.scheduleStoryVehicleExpiry(token)
	return view, nil
}
func (h *Hub) PollRace(account, character, run int64, token string, now time.Time) (scriptevent.RaceView, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.races[token]
	if s == nil || !s.matches(account, character, run) {
		return scriptevent.RaceView{}, errors.New("stale race lease")
	}
	client := h.clients[s.playerID]
	if !s.valid(client, now) {
		return scriptevent.RaceView{}, errors.New("racer left its session")
	}
	s.expires = now.Add(time.Minute)
	if now.After(s.deadline) && s.result == "" {
		s.result = "failure"
	}
	if s.result != "" {
		return s.view(now), nil
	}
	v, exists := h.forklifts[s.vehicleID]
	present, presentOK := h.presences[s.playerID]
	driving := exists && presentOK && present.state.VehicleID != nil && *present.state.VehicleID == s.vehicleID && h.forkliftOwners[s.vehicleID] == s.playerID
	// Asset preparation cannot spend the player's countdown or race time.
	if s.startsAt.IsZero() && driving {
		s.startsAt = now.Add(3 * time.Second)
		s.deadline = s.startsAt.Add(time.Duration(s.definition.DurationSeconds) * time.Second)
	}
	if s.startsAt.IsZero() || now.Before(s.startsAt) {
		return s.view(now), nil
	}
	// Only an accepted fresh vehicle observation from the assigned driver can
	// cross the next ordered gate. Walking, local best times and polling cannot.
	if !driving || v.UpdatedAtMs <= s.lastObservedMs {
		return s.view(now), nil
	}
	s.lastObservedMs = v.UpdatedAtMs
	gate := s.course.Checkpoints[s.passed%len(s.course.Checkpoints)]
	upright := 1-2*(v.QX*v.QX+v.QZ*v.QZ) > .7
	if upright && math.Abs(v.Y-s.definition.Vehicle[1]) < 3 && math.Hypot(v.X-gate.X, v.Z-gate.Z) <= gate.Radius {
		s.passed++
		if s.passed == len(s.course.Checkpoints)*s.course.Laps {
			s.result = "success"
		}
	}
	return s.view(now), nil
}
func (h *Hub) EndRace(account, character, run int64, token string) {
	h.mu.Lock()
	s := h.races[token]
	if s == nil || !s.matches(account, character, run) {
		h.mu.Unlock()
		return
	}
	delete(h.races, token)
	delete(h.forklifts, s.vehicleID)
	delete(h.forkliftOwners, s.vehicleID)
	recipients := h.roomRecipientsLocked(s.worldID, "")
	h.mu.Unlock()
	h.sendMany(recipients, protocol.ForkliftRemoved{Header: protocol.NewHeader(protocol.TypeForkliftRemoved), ForkliftID: s.vehicleID})
}
