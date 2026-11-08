package realtime

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/protocol"
	"github.com/brynnb/new-yokosuka-server/internal/scriptevent"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

type deliverySession struct {
	*storyVehicleLease
	cargoID                         string
	definition                      scriptevent.DeliveryDefinition
	lastCargo, carriedAt, settledAt time.Time
	cargoBudget                     float64
	cargoRecovering                 bool
	delivered                       int
	lifted                          bool
	result                          string
}

func (s *deliverySession) view(now time.Time) scriptevent.DeliveryView {
	return scriptevent.DeliveryView{VehicleID: s.vehicleID, CargoID: s.cargoID, WorldID: s.definition.WorldID, Delivered: s.delivered, Required: s.definition.Count, DropMin: s.definition.DropMin, DropMax: s.definition.DropMax, RemainingMs: max(0, s.deadline.Sub(now).Milliseconds()), Result: s.result}
}

func (h *Hub) BeginDelivery(account, character, run int64, token string, d scriptevent.DeliveryDefinition, now time.Time) (scriptevent.DeliveryView, error) {
	if err := d.Validate(); err != nil {
		return scriptevent.DeliveryView{}, err
	}
	if !vehicleChallengeTokenPattern.MatchString(token) || run <= 0 {
		return scriptevent.DeliveryView{}, errors.New("invalid delivery lease")
	}
	h.mu.Lock()
	if h.deliveries == nil {
		h.deliveries = map[string]*deliverySession{}
	}
	lease, v, err := h.createStoryVehicleLocked(account, character, run, token, d.WorldID, d.Vehicle, time.Duration(d.DurationSeconds)*time.Second, now)
	if err != nil {
		h.mu.Unlock()
		return scriptevent.DeliveryView{}, err
	}
	s := &deliverySession{storyVehicleLease: lease, definition: d}
	h.deliveries[token] = s
	c := h.spawnDeliveryCargoLocked(s, now)
	recipients := h.roomRecipientsLocked(d.WorldID, "")
	view := s.view(now)
	h.mu.Unlock()
	h.sendMany(recipients, protocol.ForkliftStateEvent{Header: protocol.NewHeader(protocol.TypeForkliftState), Forklift: v})
	h.sendMany(recipients, protocol.CargoStateEvent{Header: protocol.NewHeader(protocol.TypeCargoState), Cargo: c})
	h.scheduleStoryVehicleExpiry(token)
	return view, nil
}

func (h *Hub) spawnDeliveryCargoLocked(s *deliverySession, now time.Time) protocol.CargoState {
	s.cargoID = fmt.Sprintf("cargo-story-%s-%d", s.token[:12], s.delivered)
	s.lastCargo = now
	s.cargoBudget = 1
	s.cargoRecovering = false
	s.carriedAt = time.Time{}
	s.settledAt = time.Time{}
	s.lifted = false
	p := s.definition.Pickup
	c := protocol.CargoState{ID: s.cargoID, WorldID: s.definition.WorldID, X: p[0], Y: p[1], Z: p[2], QW: 1, Sleeping: true, UpdatedAtMs: now.UnixMilli()}
	h.cargo[c.ID] = c
	return c
}

func (h *Hub) deliveryForEntityLocked(id string) *deliverySession {
	for _, s := range h.deliveries {
		if s.vehicleID == id || s.cargoID == id {
			return s
		}
	}
	return nil
}

func (h *Hub) allowDeliveryCargoLocked(client *Client, previous protocol.CargoState, message protocol.CargoUpdate, now time.Time) bool {
	s := h.deliveryForEntityLocked(previous.ID)
	if s == nil {
		return true
	}
	if s.cargoID != previous.ID || s.playerID != client.id || client.playMode != store.StoryMode || client.modeRevision != s.modeRevision || s.result != "" || now.After(s.expires) || now.After(s.deadline) {
		return false
	}
	v := h.forklifts[s.vehicleID]
	presence, ok := h.presences[client.id]
	if !ok || presence.state.VehicleID == nil || *presence.state.VehicleID != s.vehicleID || h.forkliftOwners[s.vehicleID] != client.id {
		return false
	}
	if !storyMovementAllowed([3]float64{previous.X, previous.Y, previous.Z}, [3]float64{message.X, message.Y, message.Z}, &s.lastCargo, &s.cargoBudget, &s.cargoRecovering, now, 14) {
		return false
	}
	near := math.Hypot(message.X-v.X, message.Z-v.Z) < 6 && math.Abs(message.Y-v.Y) < 5
	if message.Touching && !near {
		return false
	}
	if message.Touching && near {
		if s.carriedAt.IsZero() {
			s.carriedAt = now
		}
		if message.Y > s.definition.Pickup[1]+.2 && v.Lift > .25 {
			s.lifted = true
		}
		s.settledAt = time.Time{}
	}
	inside := message.X >= s.definition.DropMin[0] && message.X <= s.definition.DropMax[0] && message.Y >= s.definition.DropMin[1] && message.Y <= s.definition.DropMax[1] && message.Z >= s.definition.DropMin[2] && message.Z <= s.definition.DropMax[2]
	still := math.Hypot(math.Hypot(message.VelocityX, message.VelocityY), message.VelocityZ) < .3
	if !message.Touching && inside && still && cargoBottomFacesDown(message.CargoState) && s.lifted && !s.carriedAt.IsZero() && now.Sub(s.carriedAt) >= 3*time.Second {
		if s.settledAt.IsZero() {
			s.settledAt = now
		}
	} else {
		s.settledAt = time.Time{}
	}
	return true
}

func (h *Hub) PollDelivery(account, character, run int64, token string, now time.Time) (scriptevent.DeliveryView, error) {
	h.mu.Lock()
	s := h.deliveries[token]
	if s == nil || !s.matches(account, character, run) {
		h.mu.Unlock()
		return scriptevent.DeliveryView{}, errors.New("stale delivery lease")
	}
	client := h.clients[s.playerID]
	if client == nil || client.playMode != store.StoryMode || client.modeRevision != s.modeRevision || client.worldID() != s.definition.WorldID || now.After(s.expires) {
		h.mu.Unlock()
		return scriptevent.DeliveryView{}, errors.New("delivery character left its session")
	}
	s.expires = now.Add(time.Minute)
	if now.After(s.deadline) && s.result == "" {
		s.result = "failure"
	}
	var removed string
	var next *protocol.CargoState
	if s.result == "" && !s.settledAt.IsZero() && now.Sub(s.settledAt) >= time.Second {
		// The last accepted crate state must remain stationary and inside the
		// goal for a full second. A transient pass through cannot count.
		removed = s.cargoID
		h.removeDeliveryCargoLocked(removed)
		s.delivered++
		s.settledAt = time.Time{}
		if s.delivered >= s.definition.Count {
			s.result = "success"
			s.cargoID = ""
		} else {
			s.cargoID = ""
		}
	}
	if s.result == "" && s.cargoID == "" {
		// A guided single-crate exercise replenishes only once the vehicle
		// returns behind the pickup. Never spawn a crate in its reversing path.
		vehicle := h.forklifts[s.vehicleID]
		if math.Hypot(vehicle.X-s.definition.Vehicle[0], vehicle.Z-s.definition.Vehicle[2]) < 2 {
			c := h.spawnDeliveryCargoLocked(s, now)
			next = &c
		}
	}
	view := s.view(now)
	recipients := h.roomRecipientsLocked(s.definition.WorldID, "")
	h.mu.Unlock()
	if removed != "" {
		h.sendMany(recipients, protocol.CargoRemoved{Header: protocol.NewHeader(protocol.TypeCargoRemoved), CargoID: removed})
	}
	if next != nil {
		h.sendMany(recipients, protocol.CargoStateEvent{Header: protocol.NewHeader(protocol.TypeCargoState), Cargo: *next})
	}
	return view, nil
}

func (h *Hub) removeDeliveryCargoLocked(id string) {
	delete(h.cargo, id)
	delete(h.cargoSpawns, id)
	delete(h.cargoAwaySince, id)
	delete(h.cargoUntouched, id)
	delete(h.cargoLastTouched, id)
	delete(h.cargoReplaced, id)
}

func (h *Hub) EndDelivery(account, character, run int64, token string) {
	h.mu.Lock()
	s := h.deliveries[token]
	if s == nil || !s.matches(account, character, run) {
		h.mu.Unlock()
		return
	}
	delete(h.deliveries, token)
	delete(h.forklifts, s.vehicleID)
	delete(h.forkliftOwners, s.vehicleID)
	h.removeDeliveryCargoLocked(s.cargoID)
	recipients := h.roomRecipientsLocked(s.definition.WorldID, "")
	h.mu.Unlock()
	h.sendMany(recipients, protocol.ForkliftRemoved{Header: protocol.NewHeader(protocol.TypeForkliftRemoved), ForkliftID: s.vehicleID})
	if s.cargoID != "" {
		h.sendMany(recipients, protocol.CargoRemoved{Header: protocol.NewHeader(protocol.TypeCargoRemoved), CargoID: s.cargoID})
	}
}
