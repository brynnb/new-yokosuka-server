package realtime

import (
	"context"
	"math"
	"sort"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/protocol"
)

const (
	cargoSimulationInterval  = 50 * time.Millisecond
	cargoGravity             = 9.81
	cargoHalfSize            = 0.60
	cargoTineBaseHeight      = 0.08
	cargoLiftEngageThreshold = 0.06
	cargoLiftReleaseHeight   = 0.04
	cargoGroundFrictionRate  = 9.5
	cargoAirDragRate         = 0.5
	cargoSleepSpeedEpsilon   = 0.015
	cargoPosChangeEpsilon    = 0.002
	cargoRotChangeEpsilon    = 0.002
)

// RunCargoSimulation steps server-authoritative crate physics at 20 Hz and
// broadcasts only active/changed crates to players in each world.
func (h *Hub) RunCargoSimulation(ctx context.Context) {
	ticker := time.NewTicker(cargoSimulationInterval)
	defer ticker.Stop()
	lastTick := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			dt := now.Sub(lastTick).Seconds()
			lastTick = now
			if dt <= 0 {
				continue
			}
			if dt > 0.1 {
				dt = 0.1
			}
			h.tickCargoPhysics(dt, now)
		}
	}
}

type cargoReplenishTrigger struct {
	id        string
	awaySince time.Time
}

func (h *Hub) tickCargoPhysics(dt float64, now time.Time) {
	h.mu.Lock()
	updatesByWorld, recipientsByWorld, replenishes := h.stepCargoPhysicsLocked(dt, now)
	h.mu.Unlock()

	for worldID, states := range updatesByWorld {
		recipients := recipientsByWorld[worldID]
		if len(recipients) == 0 {
			continue
		}
		for _, state := range states {
			h.sendMany(recipients, protocol.CargoStateEvent{
				Header: protocol.NewHeader(protocol.TypeCargoState),
				Cargo:  state,
			})
		}
	}
	for _, trigger := range replenishes {
		h.scheduleCargoReplenishment(trigger.id, trigger.awaySince)
	}
}

func forkliftForwardRight(yaw float64) (fwdX, fwdZ, rightX, rightZ float64) {
	fwdX = math.Sin(yaw)
	fwdZ = math.Cos(yaw)
	rightX = math.Cos(yaw)
	rightZ = -math.Sin(yaw)
	return
}

func clampFloat(v, minV, maxV float64) float64 {
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}

func cargoStateChanged(prev, next protocol.CargoState) bool {
	if math.Abs(prev.X-next.X) > cargoPosChangeEpsilon ||
		math.Abs(prev.Y-next.Y) > cargoPosChangeEpsilon ||
		math.Abs(prev.Z-next.Z) > cargoPosChangeEpsilon {
		return true
	}
	if math.Abs(prev.QX-next.QX) > cargoRotChangeEpsilon ||
		math.Abs(prev.QY-next.QY) > cargoRotChangeEpsilon ||
		math.Abs(prev.QZ-next.QZ) > cargoRotChangeEpsilon ||
		math.Abs(prev.QW-next.QW) > cargoRotChangeEpsilon {
		return true
	}
	return prev.Sleeping != next.Sleeping || prev.OwnerID != next.OwnerID
}

// stepCargoPhysicsLocked advances all crates in worlds with connected players.
// Crates have no client ownership locking: any forklift can immediately lift,
// carry, push, or stack free crates, while story delivery crates respond only
// to their assigned shift forklift.
func (h *Hub) stepCargoPhysicsLocked(
	dt float64,
	now time.Time,
) (map[string][]protocol.CargoState, map[string][]*Client, []cargoReplenishTrigger) {
	if len(h.cargo) == 0 {
		return nil, nil, nil
	}
	if h.cargoCarriedBy == nil {
		h.cargoCarriedBy = make(map[string]string)
	}

	// Collect worlds that currently have at least one connected player,
	// skipping worlds actively simulated by the Rapier Lightyear worker.
	recipientsByWorld := make(map[string][]*Client)
	for worldID, room := range h.rooms {
		if len(room) == 0 || h.hasActiveLightyearWorker(worldID) {
			continue
		}
		recipients := make([]*Client, 0, len(room))
		for _, client := range room {
			recipients = append(recipients, client)
		}
		recipientsByWorld[worldID] = recipients
	}
	if len(recipientsByWorld) == 0 {
		return nil, nil, nil
	}

	// Group forklifts by world for fast lookup.
	forkliftsByWorld := make(map[string][]protocol.ForkliftState)
	for _, fl := range h.forklifts {
		if _, active := recipientsByWorld[fl.WorldID]; !active {
			continue
		}
		forkliftsByWorld[fl.WorldID] = append(forkliftsByWorld[fl.WorldID], fl)
	}

	// Deterministic crate order so stacking & separation are stable.
	cargoIDs := make([]string, 0, len(h.cargo))
	for id, state := range h.cargo {
		if _, active := recipientsByWorld[state.WorldID]; active {
			cargoIDs = append(cargoIDs, id)
		}
	}
	sort.Strings(cargoIDs)

	updatesByWorld := make(map[string][]protocol.CargoState)
	var replenishes []cargoReplenishTrigger

	for _, id := range cargoIDs {
		prev := h.cargo[id]
		next := prev
		// Server-authoritative crates never lock client ownership.
		next.OwnerID = ""
		next.ClaimExpiresAtMs = 0

		job := h.deliveryForEntityLocked(id)
		worldForklifts := forkliftsByWorld[prev.WorldID]

		// Determine if a forklift is currently supporting/carrying this crate on its forks.
		carrierID := h.cargoCarriedBy[id]
		var carrier *protocol.ForkliftState
		if carrierID != "" {
			if fl, exists := h.forklifts[carrierID]; exists &&
				fl.WorldID == prev.WorldID &&
				fl.Lift > cargoLiftReleaseHeight &&
				(job == nil || job.vehicleID == fl.ID) {
				flCopy := fl
				carrier = &flCopy
			} else {
				delete(h.cargoCarriedBy, id)
				carrierID = ""
			}
		}

		// If not yet carried, check if any eligible forklift slid its tines under this crate and lifted.
		if carrier == nil {
			for i := range worldForklifts {
				fl := worldForklifts[i]
				if job != nil && job.vehicleID != fl.ID {
					continue
				}
				if fl.Lift < cargoLiftEngageThreshold {
					continue
				}
				fwdX, fwdZ, rightX, rightZ := forkliftForwardRight(fl.Yaw)
				dx := prev.X - fl.X
				dz := prev.Z - fl.Z
				localX := dx*rightX + dz*rightZ
				localZ := dx*fwdX + dz*fwdZ
				tineTopY := fl.Y + cargoTineBaseHeight + fl.Lift
				crateBaseY := prev.Y - cargoHalfSize
				if math.Abs(localX) <= 0.78 &&
					localZ >= 0.45 && localZ <= 2.05 &&
					crateBaseY >= fl.Y-0.25 && crateBaseY <= tineTopY+0.35 &&
					tineTopY <= prev.Y+cargoHalfSize*0.5 {
					flCopy := fl
					carrier = &flCopy
					h.cargoCarriedBy[id] = fl.ID
					break
				}
			}
		}

		carrying := carrier != nil
		if carrying {
			// Couple crate cleanly onto the forklift's fork carriage.
			fwdX, fwdZ, rightX, rightZ := forkliftForwardRight(carrier.Yaw)
			dx := prev.X - carrier.X
			dz := prev.Z - carrier.Z
			localX := clampFloat(dx*rightX+dz*rightZ, -0.32, 0.32)
			localZ := clampFloat(dx*fwdX+dz*fwdZ, 0.96, 1.42)
			// Gently center onto the tines for crisp feel.
			localX *= math.Exp(-6.0 * dt)
			localZ += (1.20 - localZ) * (1 - math.Exp(-5.0*dt))
			targetX := carrier.X + fwdX*localZ + rightX*localX
			targetZ := carrier.Z + fwdZ*localZ + rightZ*localX
			targetY := carrier.Y + cargoTineBaseHeight + carrier.Lift + cargoHalfSize

			next.VelocityX = clampFloat((targetX-prev.X)/dt, -12, 12)
			next.VelocityY = clampFloat((targetY-prev.Y)/dt, -6, 6)
			next.VelocityZ = clampFloat((targetZ-prev.Z)/dt, -12, 12)
			next.X = targetX
			next.Y = targetY
			next.Z = targetZ
			next.QX = 0
			next.QZ = 0
			next.QY = math.Sin(carrier.Yaw / 2)
			next.QW = math.Cos(carrier.Yaw / 2)
			next.AngularVelocityX = 0
			next.AngularVelocityY = 0
			next.AngularVelocityZ = 0
			next.Sleeping = false
			next.AutoRight = false
		} else {
			// Check forklift chassis bumping/pushing for free crates.
			pushed := false
			for i := range worldForklifts {
				fl := worldForklifts[i]
				if job != nil && job.vehicleID != fl.ID {
					continue
				}
				if prev.Y-cargoHalfSize > fl.Y+1.8 {
					continue
				}
				fwdX, fwdZ, rightX, rightZ := forkliftForwardRight(fl.Yaw)
				dx := next.X - fl.X
				dz := next.Z - fl.Z
				localX := dx*rightX + dz*rightZ
				localZ := dx*fwdX + dz*fwdZ
				// Chassis footprint with crate half-size padding: X in [-1.15, 1.15], Z in [-1.35, 0.78]
				if math.Abs(localX) < 1.15 && localZ > -1.35 && localZ < 0.78 {
					penLeft := 1.15 + localX
					penRight := 1.15 - localX
					penBack := localZ + 1.35
					penFront := 0.78 - localZ
					minPen := math.Min(math.Min(penLeft, penRight), math.Min(penBack, penFront))
					var pushLocalX, pushLocalZ float64
					switch minPen {
					case penFront:
						pushLocalZ = penFront + 0.02
					case penBack:
						pushLocalZ = -(penBack + 0.02)
					case penRight:
						pushLocalX = penRight + 0.02
					default:
						pushLocalX = -(penLeft + 0.02)
					}
					pushWorldX := fwdX*pushLocalZ + rightX*pushLocalX
					pushWorldZ := fwdZ*pushLocalZ + rightZ*pushLocalX
					next.X += pushWorldX
					next.Z += pushWorldZ
					next.VelocityX = clampFloat(pushWorldX/dt*0.5, -5, 5)
					next.VelocityZ = clampFloat(pushWorldZ/dt*0.5, -5, 5)
					next.Sleeping = false
					pushed = true
				}
			}

			// Compute vertical support surface (ground plane or top of another crate).
			spawn := h.cargoSpawnForState(prev)
			supportY := spawn.y - cargoHalfSize
			if supportY < 0 {
				supportY = 0
			}
			for _, otherID := range cargoIDs {
				if otherID == id {
					continue
				}
				other := h.cargo[otherID]
				if other.WorldID != prev.WorldID {
					continue
				}
				if math.Abs(next.X-other.X) < 0.96 &&
					math.Abs(next.Z-other.Z) < 0.96 &&
					prev.Y >= other.Y+cargoHalfSize*1.4 {
					topY := other.Y + cargoHalfSize
					if topY > supportY {
						supportY = topY
					}
				}
			}

			minCenterY := supportY + cargoHalfSize
			if !next.Sleeping || pushed || next.Y > minCenterY+0.005 {
				next.VelocityY -= cargoGravity * dt
				next.X += next.VelocityX * dt
				next.Y += next.VelocityY * dt
				next.Z += next.VelocityZ * dt

				grounded := false
				if next.Y <= minCenterY {
					next.Y = minCenterY
					if next.VelocityY < -0.5 {
						// Weighty landing cushion so dropped crates plant solidly without sliding
						next.VelocityX *= 0.72
						next.VelocityZ *= 0.72
					}
					if next.VelocityY < 0 {
						next.VelocityY = 0
					}
					grounded = true
				}

				// Horizontal separation against other crates at the same elevation.
				for _, otherID := range cargoIDs {
					if otherID == id {
						continue
					}
					other := h.cargo[otherID]
					if other.WorldID != prev.WorldID || math.Abs(next.Y-other.Y) >= cargoHalfSize*1.6 {
						continue
					}
					dx := next.X - other.X
					dz := next.Z - other.Z
					overlapX := cargoHalfSize*1.96 - math.Abs(dx)
					overlapZ := cargoHalfSize*1.96 - math.Abs(dz)
					if overlapX > 0 && overlapZ > 0 {
						if overlapX < overlapZ {
							if dx >= 0 {
								next.X += overlapX * 0.5
							} else {
								next.X -= overlapX * 0.5
							}
						} else {
							if dz >= 0 {
								next.Z += overlapZ * 0.5
							} else {
								next.Z -= overlapZ * 0.5
							}
						}
					}
				}

				drag := cargoAirDragRate
				if grounded {
					drag = cargoGroundFrictionRate
				}
				damp := math.Exp(-drag * dt)
				next.VelocityX *= damp
				next.VelocityZ *= damp

				// Keep crates smoothly upright.
				if !cargoBottomFacesDown(next) {
					next.QY, next.QW = uprightCargoOrientation(next)
					next.QX = 0
					next.QZ = 0
				}
				next.AngularVelocityX = 0
				next.AngularVelocityY = 0
				next.AngularVelocityZ = 0

				speed := math.Hypot(math.Hypot(next.VelocityX, next.VelocityY), next.VelocityZ)
				if grounded && speed < cargoSleepSpeedEpsilon {
					next.VelocityX = 0
					next.VelocityY = 0
					next.VelocityZ = 0
					next.Sleeping = true
				} else {
					next.Sleeping = false
				}
			}
		}

		// Directly evaluate story delivery state from server-simulated physics!
		if job != nil && job.cargoID == id && job.result == "" && !now.After(job.expires) && !now.After(job.deadline) {
			leg := job.activeLeg()
			job.carrying = carrying
			if carrying {
				if job.carriedAt.IsZero() {
					job.carriedAt = now
				}
				if carrier != nil && next.Y > leg.Pickup[1]+0.2 && carrier.Lift > 0.25 {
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
			next.UpdatedAtMs = now.UnixMilli()
			h.cargo[id] = next
		}
		if changed {
			h.cargoLastTouched[id] = now
			updatesByWorld[next.WorldID] = append(updatesByWorld[next.WorldID], next)
			if job == nil {
				if awaySince, started := h.updateCargoReplenishmentLocked(next, now); started {
					replenishes = append(replenishes, cargoReplenishTrigger{id: id, awaySince: awaySince})
				}
			}
		}
	}

	return updatesByWorld, recipientsByWorld, replenishes
}
