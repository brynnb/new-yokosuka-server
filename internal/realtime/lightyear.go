package realtime

import (
	"math"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/protocol"
)

func isLightyearPhysicsWorld(worldID string) bool {
	return worldID == "ma00" || worldID == "mfsy" || worldID == "ma00race"
}

// SetPhysicsWorker attaches the Node Rapier 3D physics sidecar to the Hub.
func (h *Hub) SetPhysicsWorker(worker *PhysicsWorker) {
	h.mu.Lock()
	h.physicsWorker = worker
	if h.lightyearTicks == nil {
		h.lightyearTicks = make(map[string]int)
	}
	// Sync any already-active forklift rooms into the newly attached worker.
	var activeWorlds []string
	for worldID, room := range h.rooms {
		if len(room) > 0 && isLightyearPhysicsWorld(worldID) {
			activeWorlds = append(activeWorlds, worldID)
		}
	}
	h.mu.Unlock()
	for _, worldID := range activeWorlds {
		h.syncPhysicsWorld(worldID)
	}
}

func (h *Hub) hasActiveLightyearWorker(worldID string) bool {
	return h.physicsWorker != nil && h.physicsWorker.Ready() && isLightyearPhysicsWorld(worldID)
}

func (h *Hub) collectWorldPhysicsEntitiesLocked(
	worldID string,
) (active bool, forklifts []protocol.ForkliftState, crates []protocol.CargoState) {
	active = len(h.rooms[worldID]) > 0
	for _, fl := range h.forklifts {
		if fl.WorldID == worldID {
			forklifts = append(forklifts, fl)
		}
	}
	for _, cr := range h.cargo {
		if cr.WorldID == worldID {
			crates = append(crates, cr)
		}
	}
	return active, forklifts, crates
}

func (h *Hub) syncPhysicsWorld(worldID string) {
	if !isLightyearPhysicsWorld(worldID) {
		return
	}
	h.mu.RLock()
	worker := h.physicsWorker
	if worker == nil || !worker.Ready() {
		h.mu.RUnlock()
		return
	}
	active, forklifts, crates := h.collectWorldPhysicsEntitiesLocked(worldID)
	h.mu.RUnlock()
	worker.SetWorldActive(worldID, active, forklifts, crates)
}

func (h *Hub) HandleLightyearPing(client *Client, msg protocol.LightyearPing) bool {
	receivedAt := time.Now()
	if msg.PingID <= 0 || math.IsNaN(msg.ClientSentMs) || math.IsInf(msg.ClientSentMs, 0) {
		return false
	}
	h.mu.RLock()
	worldID := ""
	if p, ok := h.presences[client.id]; ok {
		worldID = p.state.WorldID
	}
	serverTick := 0
	if h.lightyearTicks != nil && worldID != "" {
		serverTick = h.lightyearTicks[worldID]
	}
	h.mu.RUnlock()

	processMs := float64(time.Since(receivedAt).Microseconds()) / 1000.0
	h.sendOne(client, protocol.LightyearPong{
		Header:          protocol.NewHeader(protocol.TypeLightyearPong),
		PingID:          msg.PingID,
		ClientSentMs:    msg.ClientSentMs,
		ServerProcessMs: processMs,
		ServerTick:      serverTick,
	})
	return true
}

func (h *Hub) HandleLightyearInput(client *Client, msg protocol.LightyearInput) bool {
	if !isLightyearPhysicsWorld(msg.WorldID) ||
		!validForkliftID(msg.ForkliftID) ||
		len(msg.Items) == 0 ||
		len(msg.Items) > 12 {
		return false
	}
	h.mu.RLock()
	worker := h.physicsWorker
	if worker == nil || !worker.Ready() {
		h.mu.RUnlock()
		return false
	}
	presence, inWorld := h.presences[client.id]
	owner := h.forkliftOwners[msg.ForkliftID]
	fl, exists := h.forklifts[msg.ForkliftID]
	authorized := inWorld &&
		exists &&
		presence.state.WorldID == msg.WorldID &&
		fl.WorldID == msg.WorldID &&
		presence.state.VehicleID != nil &&
		*presence.state.VehicleID == msg.ForkliftID &&
		owner == client.id
	h.mu.RUnlock()
	if !authorized {
		return false
	}
	worker.SendInput(msg.WorldID, msg.ForkliftID, msg.EndTick, msg.Items)
	return true
}

// ApplyLightyearWorkerState ingests an authoritative 20 Hz state tick from the
// Rapier 3D physics worker, updates Hub forklift/cargo/delivery state, triggers
// replenishment when crates leave their spawn zone, and broadcasts `ly_state`.
func (h *Hub) ApplyLightyearWorkerState(evt PhysicsWorkerState) {
	if evt.WorldID == "" {
		return
	}
	now := time.Now()
	nowMs := now.UnixMilli()

	h.mu.Lock()
	if h.lightyearTicks == nil {
		h.lightyearTicks = make(map[string]int)
	}
	h.lightyearTicks[evt.WorldID] = evt.Tick

	room := h.rooms[evt.WorldID]
	if len(room) == 0 {
		h.mu.Unlock()
		return
	}
	recipients := make([]*Client, 0, len(room))
	for _, c := range room {
		recipients = append(recipients, c)
	}

	// Update authoritative forklift poses in Hub (skip vehicles mid-righting).
	for _, body := range evt.Forklifts {
		fl, exists := h.forklifts[body.ID]
		if !exists || fl.WorldID != evt.WorldID {
			continue
		}
		if fl.RightingUntilMs > nowMs {
			continue
		}
		fl.X = body.P[0]
		fl.Y = body.P[1]
		fl.Z = body.P[2]
		fl.QX = body.R[0]
		fl.QY = body.R[1]
		fl.QZ = body.R[2]
		fl.QW = body.R[3]
		fl.VelocityX = body.LV[0]
		fl.VelocityY = body.LV[1]
		fl.VelocityZ = body.LV[2]
		fl.AngularVelocityX = body.AV[0]
		fl.AngularVelocityY = body.AV[1]
		fl.AngularVelocityZ = body.AV[2]
		fl.Lift = body.Lift
		fl.Steering = body.Steer
		fl.WheelRoll = body.Roll
		fl.Yaw = body.Yaw
		fl.UpdatedAtMs = nowMs
		h.forklifts[body.ID] = fl
	}

	// Update authoritative crate poses, story delivery progress, and replenishment.
	var replenishes []cargoReplenishTrigger
	for _, body := range evt.Crates {
		prev, exists := h.cargo[body.ID]
		if !exists || prev.WorldID != evt.WorldID {
			continue
		}
		next := prev
		next.OwnerID = ""
		next.ClaimExpiresAtMs = 0
		next.X = body.P[0]
		next.Y = body.P[1]
		next.Z = body.P[2]
		next.QX = body.R[0]
		next.QY = body.R[1]
		next.QZ = body.R[2]
		next.QW = body.R[3]
		next.VelocityX = body.LV[0]
		next.VelocityY = body.LV[1]
		next.VelocityZ = body.LV[2]
		next.AngularVelocityX = body.AV[0]
		next.AngularVelocityY = body.AV[1]
		next.AngularVelocityZ = body.AV[2]
		next.Sleeping = body.Sleeping
		next.AutoRight = false
		next.UpdatedAtMs = nowMs

		// Evaluate Story Forklift Delivery progress from authoritative Rapier physics!
		job := h.deliveryForEntityLocked(body.ID)
		if job != nil && job.cargoID == body.ID && job.result == "" &&
			!now.After(job.expires) && !now.After(job.deadline) {
			leg := job.activeLeg()
			carrying := body.Carrier != "" && body.Carrier == job.vehicleID
			job.carrying = carrying
			if carrying {
				if job.carriedAt.IsZero() {
					job.carriedAt = now
				}
				if fl, ok := h.forklifts[job.vehicleID]; ok && next.Y > leg.Pickup[1]+0.2 && fl.Lift > 0.25 {
					job.lifted = true
				}
				job.settledAt = time.Time{}
			}
			inside := next.X >= leg.DropMin[0] && next.X <= leg.DropMax[0] &&
				next.Y >= leg.DropMin[1] && next.Y <= leg.DropMax[1] &&
				next.Z >= leg.DropMin[2] && next.Z <= leg.DropMax[2]
			job.inZone = inside
			speed := math.Hypot(math.Hypot(next.VelocityX, next.VelocityY), next.VelocityZ)
			if !carrying && inside && speed < 0.45 && cargoBottomFacesDown(next) &&
				job.lifted && !job.carriedAt.IsZero() && now.Sub(job.carriedAt) >= 3*time.Second {
				if job.settledAt.IsZero() {
					job.settledAt = now
				}
			} else if !inside || carrying || speed >= 0.45 {
				job.settledAt = time.Time{}
			}
		}

		changed := cargoStateChanged(prev, next)
		if changed || !prev.Sleeping || !next.Sleeping {
			h.cargo[body.ID] = next
		}
		if changed {
			h.cargoLastTouched[body.ID] = now
			if job == nil {
				if awaySince, started := h.updateCargoReplenishmentLocked(next, now); started {
					replenishes = append(replenishes, cargoReplenishTrigger{id: body.ID, awaySince: awaySince})
				}
			}
		}
	}
	h.mu.Unlock()

	h.sendMany(recipients, protocol.LightyearState{
		Header:    protocol.NewHeader(protocol.TypeLightyearState),
		WorldID:   evt.WorldID,
		Tick:      evt.Tick,
		Forklifts: evt.Forklifts,
		Crates:    evt.Crates,
		Inputs:    evt.Inputs,
	})
	for _, trigger := range replenishes {
		h.scheduleCargoReplenishment(trigger.id, trigger.awaySince)
	}
}
