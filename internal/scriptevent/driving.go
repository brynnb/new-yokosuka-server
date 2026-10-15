package scriptevent

// Driving lives inside the existing leased Yarn event. The browser sends
// controls, never position, checkpoint count, elapsed time or victory.
import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"math"
	"time"
)

//go:embed driving.json
var drivingJSON []byte
var ErrInvalidDrivingInput = errors.New("invalid driving challenge intent")

type drivingCheckpoint struct {
	Position [3]float64 `json:"position"`
	Radius   float64    `json:"radius"`
}
type drivingDefinition struct {
	Centerline                                                  [][3]float64
	ID, Area, WorldID                                           string
	DurationMs                                                  int64
	Player                                                      [4]float64
	MaxSpeed, Acceleration, Braking, Drag, SteeringRate, Radius float64
	Checkpoints                                                 []drivingCheckpoint
	Triangles                                                   [][3][3]float64
}
type DrivingView struct {
	WorldID     string              `json:"worldId"`
	Sequence    int64               `json:"sequence"`
	RemainingMs int64               `json:"remainingMs"`
	Checkpoint  int                 `json:"checkpoint"`
	Count       int                 `json:"count"`
	Actor       NavigationActorView `json:"actor"`
	Speed       float64             `json:"speed"`
	Scraping    bool                `json:"scraping"`
}
type drivingAttempt struct {
	definition                              drivingDefinition
	ready                                   bool
	started, lastStep, lastInput, lastRenew time.Time
	sequence                                int64
	intent                                  scriptruntime.DrivingIntent
	actor                                   NavigationActorView
	speed                                   float64
	checkpoint                              int
	scraping                                bool
	result                                  string
	grid                                    map[[2]int][]int
}

func newDriving(id string) (*drivingAttempt, error) {
	var catalog struct {
		Schema     string
		Challenges []drivingDefinition
	}
	if err := json.Unmarshal(drivingJSON, &catalog); err != nil {
		return nil, err
	}
	if catalog.Schema != "new-yokosuka-story-driving-v1" {
		return nil, errors.New("unsupported driving catalog")
	}
	for _, d := range catalog.Challenges {
		if d.ID == id {
			return drivingFromDefinition(d)
		}
	}
	return nil, fmt.Errorf("unknown driving challenge %q", id)
}
func drivingFromDefinition(d drivingDefinition) (*drivingAttempt, error) {
	if d.ID == "" || d.Area == "" || d.WorldID == "" || d.DurationMs < 1000 || d.DurationMs > 600000 || len(d.Checkpoints) == 0 || len(d.Triangles) == 0 {
		return nil, errors.New("incomplete driving definition")
	}
	for _, v := range []float64{d.MaxSpeed, d.Acceleration, d.Braking, d.Drag, d.SteeringRate, d.Radius} {
		if !finite(v) || v <= 0 {
			return nil, errors.New("invalid driving balance")
		}
	}
	for _, v := range d.Player {
		if !finite(v) || math.Abs(v) > 10000 {
			return nil, errors.New("invalid driving spawn")
		}
	}
	a := &drivingAttempt{definition: d, actor: NavigationActorView{Tag: "AKIR", X: d.Player[0], Y: d.Player[1], Z: d.Player[2], Yaw: d.Player[3]}, grid: map[[2]int][]int{}}
	for index, t := range d.Triangles {
		minX, maxX, minZ, maxZ := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
		for _, p := range t {
			for _, v := range p {
				if !finite(v) || math.Abs(v) > 10000 {
					return nil, errors.New("invalid driving surface")
				}
			}
			minX = math.Min(minX, p[0])
			maxX = math.Max(maxX, p[0])
			minZ = math.Min(minZ, p[2])
			maxZ = math.Max(maxZ, p[2])
		}
		if maxX-minX > 1000 || maxZ-minZ > 1000 {
			return nil, errors.New("oversized driving surface")
		}
		for x := int(math.Floor(minX / 16)); x <= int(math.Floor(maxX/16)); x++ {
			for z := int(math.Floor(minZ / 16)); z <= int(math.Floor(maxZ/16)); z++ {
				key := [2]int{x, z}
				a.grid[key] = append(a.grid[key], index)
			}
		}
	}
	for _, c := range d.Checkpoints {
		if !finite(c.Radius) || c.Radius <= d.Radius {
			return nil, errors.New("invalid driving checkpoint")
		}
		for _, v := range c.Position {
			if !finite(v) {
				return nil, errors.New("invalid driving checkpoint")
			}
		}
		if _, ok := a.surface(c.Position[0], c.Position[2], c.Position[1], .1); !ok {
			return nil, errors.New("checkpoint is not on the original road")
		}
	}
	if _, ok := a.surface(a.actor.X, a.actor.Z, a.actor.Y, .1); !ok {
		return nil, errors.New("spawn is not on the original road")
	}
	return a, nil
}
func ValidateDrivingIntent(i *scriptruntime.DrivingIntent) bool {
	return i != nil && i.Sequence > 0 && i.Sequence < 1000000000 && finite(i.Throttle) && finite(i.Brake) && finite(i.Steering) && i.Throttle >= 0 && i.Throttle <= 1 && i.Brake >= 0 && i.Brake <= 1 && math.Abs(i.Steering) <= 1
}

// Choose the connected deck, not the highest surface: a bridge above an
// underpass must not teleport a bike. The index is built once per attempt.
func (a *drivingAttempt) surface(x, z, previousY, tolerance float64) (float64, bool) {
	best, delta, found := 0.0, tolerance, false
	for _, i := range a.grid[[2]int{int(math.Floor(x / 16)), int(math.Floor(z / 16))}] {
		t := a.definition.Triangles[i]
		p, q, r := t[0], t[1], t[2]
		den := (q[2]-r[2])*(p[0]-r[0]) + (r[0]-q[0])*(p[2]-r[2])
		if math.Abs(den) < 1e-9 {
			continue
		}
		u := ((q[2]-r[2])*(x-r[0]) + (r[0]-q[0])*(z-r[2])) / den
		v := ((r[2]-p[2])*(x-r[0]) + (p[0]-r[0])*(z-r[2])) / den
		if u < -1e-5 || v < -1e-5 || u+v > 1+1e-5 {
			continue
		}
		y := u*p[1] + v*q[1] + (1-u-v)*r[1]
		change := math.Abs(y - previousY)
		if change <= delta {
			best, delta, found = y, change, true
		}
	}
	return best, found
}
func (a *drivingAttempt) step(dt float64) {
	d := a.definition
	i := a.intent
	a.speed = math.Max(0, math.Min(d.MaxSpeed, a.speed+(i.Throttle*d.Acceleration-i.Brake*d.Braking-d.Drag)*dt))
	a.actor.Yaw = math.Remainder(a.actor.Yaw+i.Steering*d.SteeringRate*math.Min(1, a.speed/4)*dt, 2*math.Pi)
	x, z := a.actor.X+math.Sin(a.actor.Yaw)*a.speed*dt, a.actor.Z+math.Cos(a.actor.Yaw)*a.speed*dt
	y, ok := a.surface(x, z, a.actor.Y, 1)
	if ok {
		for _, offset := range [][2]float64{{d.Radius, 0}, {-d.Radius, 0}, {0, d.Radius}, {0, -d.Radius}} {
			if _, supported := a.surface(x+offset[0], z+offset[1], y, 1); !supported {
				ok = false
				break
			}
		}
	}
	a.scraping = a.scraping || !ok
	if !ok {
		a.speed *= math.Exp(-12 * dt)
		a.actor.Moving = false
		return
	}
	a.actor.X, a.actor.Y, a.actor.Z, a.actor.Moving = x, y, z, a.speed > .05
	if a.checkpoint < len(d.Checkpoints) {
		c := d.Checkpoints[a.checkpoint]
		if math.Hypot(x-c.Position[0], z-c.Position[2]) <= c.Radius && math.Abs(y-c.Position[1]) < 1 {
			a.checkpoint++
			if a.checkpoint == len(d.Checkpoints) {
				a.result = "success"
			}
		}
	}
}
func (a *drivingAttempt) advance(now time.Time) {
	if !a.ready || a.result != "" {
		return
	}
	if now.Sub(a.started).Milliseconds() >= a.definition.DurationMs {
		a.result = "failure"
		return
	}
	if now.Sub(a.lastInput) > 3*time.Second {
		a.result = "interrupted"
		return
	}
	// Fresh input must not retroactively apply to time before its server receipt.
	// Drop held throttle/steering while a stalled client is being interrupted.
	if now.Sub(a.lastInput) > 400*time.Millisecond {
		a.intent.Throttle = 0
		a.intent.Steering = 0
		a.intent.Brake = 1
	}
	elapsed := now.Sub(a.lastStep).Seconds()
	if elapsed <= 0 {
		return
	}
	a.lastStep = now
	a.scraping = false
	for elapsed > 1e-9 && a.result == "" {
		dt := math.Min(elapsed, 1.0/60)
		a.step(dt)
		elapsed -= dt
	}
	a.actor.PoseMs = now.Sub(a.started).Milliseconds()
}
func (a *drivingAttempt) respond(input scriptruntime.Input, now time.Time) (string, error) {
	if input.Type == "challengeMove" && !ValidateDrivingIntent(input.Driving) {
		return "", ErrInvalidDrivingInput
	}
	if !a.ready {
		if input.Type == "challengeReady" {
			a.ready = true
			a.started = now
			a.lastStep = now
			a.lastInput = now
		}
		return "", nil
	}
	a.advance(now)
	if a.result != "" {
		return a.result, nil
	}
	if input.Type == "challengeMove" && input.Driving.Sequence > a.sequence {
		a.sequence = input.Driving.Sequence
		a.intent = *input.Driving
		a.lastInput = now
	}
	return "", nil
}
func (a *drivingAttempt) view(now time.Time) *DrivingView {
	remaining := a.definition.DurationMs
	if a.ready {
		remaining = max(0, remaining-now.Sub(a.started).Milliseconds())
	}
	return &DrivingView{WorldID: a.definition.WorldID, Sequence: a.sequence, RemainingMs: remaining, Checkpoint: a.checkpoint, Count: len(a.definition.Checkpoints), Actor: a.actor, Speed: a.speed, Scraping: a.scraping}
}
