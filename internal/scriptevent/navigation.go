package scriptevent

// Ephemeral navigation mechanics inside the existing challenge run. The client
// supplies intent, never position/detection/victory. Only enclosing Yarn settles
// story state, including the caught/retry calendar and destination.
import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
)

//go:embed navigation.json
var navigationJSON []byte
var ErrInvalidNavigationInput = errors.New("invalid navigation challenge intent")

type navPoint [2]float64
type navWall [2]navPoint
type navigationGuard struct {
	Tag, ModelCode string
	Route          []navPoint
	Speed, Phase   float64
}
type navigationDefinition struct {
	ID, Area, WorldID                                  string
	Bounds                                             [4]float64
	Player, Goal                                       [3]float64
	Radius, Speed, SprintSpeed, UseRadius, CoverRadius float64
	TimeoutMs, DetectionMs                             int64
	ViewDistance, HideViewDistance, ViewAngle          float64
	Guards                                             []navigationGuard
	Walls                                              []navWall
}
type NavigationActorView struct {
	Tag    string  `json:"tag"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Z      float64 `json:"z"`
	Yaw    float64 `json:"yaw"`
	Moving bool    `json:"moving"`
	Hiding bool    `json:"hiding,omitempty"`
	PoseMs int64   `json:"poseMs"`
}
type NavigationView struct {
	Sequence    int64                 `json:"sequence"`
	RemainingMs int64                 `json:"remainingMs"`
	Alert       float64               `json:"alert"`
	CanHide     bool                  `json:"canHide"`
	CanUse      bool                  `json:"canUse"`
	Actors      []NavigationActorView `json:"actors"`
}
type navigationAttempt struct {
	definition                              navigationDefinition
	ready                                   bool
	started, lastStep, lastInput, lastRenew time.Time
	elapsed, exposure                       float64
	sequence                                int64
	player                                  NavigationActorView
	guards                                  []NavigationActorView
	intent                                  scriptruntime.NavigationIntent
	result                                  string
}

func newNavigation(id string) (*navigationAttempt, error) {
	var catalog struct {
		Schema     string
		Challenges []navigationDefinition
	}
	if err := json.Unmarshal(navigationJSON, &catalog); err != nil {
		return nil, err
	}
	if catalog.Schema != "new-yokosuka-story-navigation-v1" {
		return nil, errors.New("unsupported navigation catalog")
	}
	for _, d := range catalog.Challenges {
		if d.ID != id {
			continue
		}
		if d.Area == "" || d.WorldID == "" || d.Radius <= 0 || d.Speed <= 0 || d.SprintSpeed <= 0 || d.UseRadius <= 0 || d.CoverRadius < d.Radius || d.ViewDistance <= 0 || d.HideViewDistance <= 0 || d.HideViewDistance > d.ViewDistance || d.ViewAngle <= 0 || d.ViewAngle > 360 || d.TimeoutMs <= 0 || len(d.Walls) == 0 || len(d.Guards) == 0 || d.DetectionMs <= 0 || d.Bounds[0] >= d.Bounds[1] || d.Bounds[2] >= d.Bounds[3] {
			return nil, fmt.Errorf("invalid navigation definition %s", id)
		}
		for _, n := range append(d.Bounds[:], append(d.Player[:], d.Goal[:]...)...) {
			if !finite(n) {
				return nil, fmt.Errorf("invalid navigation coordinates %s", id)
			}
		}
		for _, w := range d.Walls {
			for _, p := range w {
				if !finite(p[0]) || !finite(p[1]) {
					return nil, fmt.Errorf("invalid navigation wall %s", id)
				}
			}
		}
		tags := map[string]bool{"AKIR": true}
		for _, g := range d.Guards {
			length := 0.0
			for i, p := range g.Route {
				if !finite(p[0]) || !finite(p[1]) {
					return nil, fmt.Errorf("invalid patrol coordinates %s", g.Tag)
				}
				if i > 0 {
					length += navDistance(g.Route[i-1], p)
				}
			}
			if len(g.Tag) != 4 || strings.ToUpper(g.Tag) != g.Tag || tags[g.Tag] || len(g.Route) < 2 || length <= 0 || !finite(g.Speed) || g.Speed <= 0 || !finite(g.Phase) || g.Phase < 0 {
				return nil, fmt.Errorf("invalid patrol %s", g.Tag)
			}
			tags[g.Tag] = true
		}
		a := &navigationAttempt{definition: d, player: NavigationActorView{Tag: "AKIR", X: d.Player[0], Y: d.Player[1], Z: d.Player[2]}}
		a.player.Yaw = math.Atan2(d.Goal[0]-d.Player[0], d.Goal[2]-d.Player[2])
		a.updateGuards()
		return a, nil
	}
	return nil, fmt.Errorf("unknown navigation challenge %q", id)
}
func ValidateNavigationIntent(i *scriptruntime.NavigationIntent) bool {
	return i != nil && i.Sequence > 0 && i.Sequence < 1000000000 && finite(i.MoveX) && finite(i.MoveZ) && math.Abs(i.MoveX) <= 1 && math.Abs(i.MoveZ) <= 1
}
func nearestWallPoint(p navPoint, w navWall) navPoint {
	dx, dz := w[1][0]-w[0][0], w[1][1]-w[0][1]
	length := dx*dx + dz*dz
	if length < 1e-12 {
		return w[0]
	}
	t := math.Max(0, math.Min(1, ((p[0]-w[0][0])*dx+(p[1]-w[0][1])*dz)/length))
	return navPoint{w[0][0] + t*dx, w[0][1] + t*dz}
}
func navDistance(a, b navPoint) float64 { return math.Hypot(a[0]-b[0], a[1]-b[1]) }
func navCross(a, b navPoint) float64    { return a[0]*b[1] - a[1]*b[0] }
func navSightBlocked(from, to navPoint, walls []navWall) bool {
	r := navPoint{to[0] - from[0], to[1] - from[1]}
	for _, w := range walls {
		s := navPoint{w[1][0] - w[0][0], w[1][1] - w[0][1]}
		den := navCross(r, s)
		if math.Abs(den) < 1e-9 {
			continue
		}
		delta := navPoint{w[0][0] - from[0], w[0][1] - from[1]}
		t, u := navCross(delta, s)/den, navCross(delta, r)/den
		if t > 1e-5 && t < 1-1e-5 && u >= 0 && u <= 1 {
			return true
		}
	}
	return false
}
func (a *navigationAttempt) nearCover() bool {
	p := navPoint{a.player.X, a.player.Z}
	for _, w := range a.definition.Walls {
		if navDistance(p, nearestWallPoint(p, w)) <= a.definition.CoverRadius {
			return true
		}
	}
	return false
}
func (a *navigationAttempt) nearGoal() bool {
	return math.Hypot(a.player.X-a.definition.Goal[0], a.player.Z-a.definition.Goal[2]) <= a.definition.UseRadius
}
func (a *navigationAttempt) move(dx, dz float64) {
	d := a.definition
	old := navPoint{a.player.X, a.player.Z}
	p := navPoint{old[0] + dx, old[1] + dz}
	for pass := 0; pass < 6; pass++ {
		changed := false
		for _, w := range d.Walls {
			q := nearestWallPoint(p, w)
			distance := navDistance(p, q)
			if distance >= d.Radius {
				continue
			}
			nx, nz := p[0]-q[0], p[1]-q[1]
			if distance < 1e-8 {
				nx, nz = old[0]-q[0], old[1]-q[1]
				distance = math.Hypot(nx, nz)
				if distance < 1e-8 {
					p = old
					continue
				}
			}
			p[0] += nx / distance * (d.Radius - distance + 1e-5)
			p[1] += nz / distance * (d.Radius - distance + 1e-5)
			changed = true
		}
		if !changed {
			break
		}
	}
	p[0] = math.Max(d.Bounds[0]+d.Radius, math.Min(d.Bounds[1]-d.Radius, p[0]))
	p[1] = math.Max(d.Bounds[2]+d.Radius, math.Min(d.Bounds[3]-d.Radius, p[1]))
	for _, w := range d.Walls {
		if navDistance(p, nearestWallPoint(p, w)) < d.Radius-1e-6 {
			p = old
			break
		}
	}
	a.player.Moving = navDistance(old, p) > .001
	a.player.X, a.player.Z = p[0], p[1]
	if a.player.Moving {
		a.player.Yaw = math.Atan2(p[0]-old[0], p[1]-old[1])
	}
}
func (a *navigationAttempt) updateGuards() {
	a.guards = a.guards[:0]
	for _, g := range a.definition.Guards {
		length := 0.0
		for i := 1; i < len(g.Route); i++ {
			length += navDistance(g.Route[i-1], g.Route[i])
		}
		if length <= 0 {
			continue
		}
		travel := math.Mod((a.elapsed+g.Phase)*g.Speed, 2*length)
		reverse := travel >= length
		if reverse {
			travel = 2*length - travel
		}
		for i := 1; i < len(g.Route); i++ {
			from, to := g.Route[i-1], g.Route[i]
			segment := navDistance(from, to)
			if segment <= 0 {
				continue
			}
			if travel > segment && i < len(g.Route)-1 {
				travel -= segment
				continue
			}
			t := math.Min(1, travel/segment)
			dx, dz := to[0]-from[0], to[1]-from[1]
			yaw := math.Atan2(dx, dz)
			if reverse {
				yaw = math.Atan2(-dx, -dz)
			}
			a.guards = append(a.guards, NavigationActorView{Tag: g.Tag, X: from[0] + dx*t, Y: a.player.Y, Z: from[1] + dz*t, Yaw: yaw, Moving: true})
			break
		}
	}
}
func (a *navigationAttempt) detected() bool {
	p := navPoint{a.player.X, a.player.Z}
	distanceLimit := a.definition.ViewDistance
	if a.player.Hiding {
		distanceLimit = a.definition.HideViewDistance
	}
	for _, g := range a.guards {
		distance := math.Hypot(p[0]-g.X, p[1]-g.Z)
		if distance > distanceLimit {
			continue
		}
		angle := math.Atan2(p[0]-g.X, p[1]-g.Z) - g.Yaw
		if math.Abs(math.Atan2(math.Sin(angle), math.Cos(angle))) > a.definition.ViewAngle*math.Pi/360 {
			continue
		}
		if !navSightBlocked(navPoint{g.X, g.Z}, p, a.definition.Walls) {
			return true
		}
	}
	return false
}
func (a *navigationAttempt) advance(now time.Time) {
	if !a.ready || a.result != "" {
		return
	}
	if now.Sub(a.started).Milliseconds() > a.definition.TimeoutMs || now.Sub(a.lastInput) > 3*time.Second {
		a.result = "interrupted"
		return
	}
	dt := now.Sub(a.lastStep).Seconds()
	a.lastStep = now
	// Bound a stalled server's catch-up; never apply a large move across a wall.
	dt = math.Max(0, math.Min(.5, dt))
	for dt > 1e-8 {
		step := math.Min(.025, dt)
		dt -= step
		a.elapsed += step
		a.player.Hiding = a.intent.Hide && a.nearCover()
		speed := a.definition.Speed
		if a.intent.Sprint {
			speed = a.definition.SprintSpeed
		}
		if a.player.Hiding {
			speed = 0 // Original-style cover is stationary; do not slide a held crouch pose.
		}
		magnitude := math.Max(1, math.Hypot(a.intent.MoveX, a.intent.MoveZ))
		a.move(a.intent.MoveX/magnitude*speed*step, a.intent.MoveZ/magnitude*speed*step)
		a.updateGuards()
		if a.detected() {
			a.exposure += step
		} else {
			a.exposure = math.Max(0, a.exposure-2*step)
		}
		if a.exposure*1000 >= float64(a.definition.DetectionMs) {
			a.result = "failure"
			return
		}
	}
}
func (a *navigationAttempt) respond(input scriptruntime.Input, now time.Time) (string, error) {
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
	if input.Type != "challengeMove" {
		return "", nil
	}
	if !ValidateNavigationIntent(input.Navigation) {
		return "", ErrInvalidNavigationInput
	}
	if input.Navigation.Sequence <= a.sequence {
		return "", nil
	}
	a.sequence = input.Navigation.Sequence
	a.lastInput = now
	a.intent = *input.Navigation
	if a.intent.Use && a.nearGoal() {
		a.result = "success"
		return a.result, nil
	}
	return "", nil
}
func (a *navigationAttempt) view(now time.Time) *NavigationView {
	actors := append([]NavigationActorView{a.player}, a.guards...)
	for i := range actors {
		actors[i].PoseMs = int64(a.elapsed * 1000)
	}
	remaining := a.definition.TimeoutMs
	if a.ready {
		remaining = max(0, remaining-now.Sub(a.started).Milliseconds())
	}
	return &NavigationView{Sequence: a.sequence, RemainingMs: remaining, Alert: math.Min(1, a.exposure*1000/float64(a.definition.DetectionMs)), CanHide: a.nearCover(), CanUse: a.nearGoal(), Actors: actors}
}
