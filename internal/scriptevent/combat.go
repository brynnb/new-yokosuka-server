package scriptevent

// Ephemeral fight mechanics. Only the enclosing Yarn event can settle story
// progress. Clients send intent, never position, damage, health or victory.
import (
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
)

//go:embed combats.json
var combatJSON []byte
var ErrInvalidCombatInput = errors.New("invalid combat intent")
var ErrStaleCombatInput = errors.New("combat input has no active fight")

const combatBodySpacing = .7

type combatAction struct {
	Input, ID, PlayerAnimation, EnemyAnimation string
	DurationMs, StartupMs                      int64
	Range, ArcDegrees                          float64
	Damage, GuardDamage                        int
	HitStunMs                                  int64
}
type combatSpawn struct {
	Tag         string
	X, Y, Z     float64
	Health      int
	Team        string
	DamageScale float64
}
type combatWave struct {
	Label, BossTag string
	Actors         []combatSpawn
	IntroMs        int64
}
type combatDefinition struct {
	ID, Label               string
	Actors                  []combatSpawn
	Actions                 []combatAction
	Bounds                  struct{ MinX, MaxX, MinZ, MaxZ float64 }
	PlayerSpeed, EnemySpeed float64
	MaxAttackers            int
	TimeoutMs               int64
	InputBufferMs           int64
	PracticeDurationMs      int64
	Waves                   []combatWave
	WaveDelayMs             int64
}
type CombatActorView struct {
	Tag           string  `json:"tag"`
	X             float64 `json:"x"`
	Y             float64 `json:"y"`
	Z             float64 `json:"z"`
	Yaw           float64 `json:"yaw"`
	Health        int     `json:"health"`
	MaxHealth     int     `json:"maxHealth"`
	Pose          string  `json:"pose"`
	PoseMs        int64   `json:"poseMs"`
	Moving        bool    `json:"moving"`
	Guard         bool    `json:"guard"`
	Team          string  `json:"team,omitempty"`
	Inactive      bool    `json:"inactive,omitempty"`
	SpawnRevision int     `json:"spawnRevision,omitempty"`
}
type CombatView struct {
	ID             string            `json:"id"`
	Label          string            `json:"label"`
	Token          string            `json:"token"`
	Ready          bool              `json:"ready"`
	Sequence       int64             `json:"sequence"`
	RemainingMs    int64             `json:"remainingMs"`
	Practice       bool              `json:"practice,omitempty"`
	Actors         []CombatActorView `json:"actors"`
	Wave           int               `json:"wave,omitempty"`
	WaveCount      int               `json:"waveCount,omitempty"`
	WaveLabel      string            `json:"waveLabel,omitempty"`
	BossTag        string            `json:"bossTag,omitempty"`
	Defeated       int               `json:"defeated,omitempty"`
	TotalOpponents int               `json:"totalOpponents,omitempty"`
	Intro          bool              `json:"intro,omitempty"`
}
type combatFighter struct {
	CombatActorView
	action            *combatAction
	started, until    float64
	struck            bool
	stunnedUntil      float64
	invulnerableUntil float64
	nextAttack        float64
	damagedAt         float64
	damageScale       float64
}
type combatAttempt struct {
	definition                              combatDefinition
	token                                   string
	ready                                   bool
	sequence                                int64
	started, lastStep, lastInput, lastRenew time.Time
	elapsed                                 float64
	fighters                                []*combatFighter
	intent                                  scriptruntime.CombatIntent
	result                                  string
	queuedAction                            *combatAction
	queuedUntil                             float64
	wave, defeated, totalOpponents          int
	waveReadyAt, introUntil                 float64
	waveCleared                             bool
}

func newCombat(id string) (*combatAttempt, error) {
	var catalog struct{ Encounters []combatDefinition }
	if err := json.Unmarshal(combatJSON, &catalog); err != nil {
		return nil, err
	}
	for _, def := range catalog.Encounters {
		if def.ID != id {
			continue
		}
		if len(def.Actors) < 2 || def.Actors[0].Tag != "AKIR" || len(def.Actions) == 0 || def.MaxAttackers < 1 {
			return nil, fmt.Errorf("invalid combat definition %s", id)
		}
		if def.PracticeDurationMs < 0 || def.PracticeDurationMs >= def.TimeoutMs {
			return nil, fmt.Errorf("invalid practice duration %s", id)
		}
		var nonce [16]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			return nil, err
		}
		a := &combatAttempt{definition: def, token: hex.EncodeToString(nonce[:])}
		if err := a.initializeRoster(); err != nil {
			return nil, err
		}
		a.separate()
		// Publish a useful initial stance before the first intent advances AI.
		// Otherwise every prepared fighter briefly faces world +Z together.
		player := a.fighters[0]
		if target := a.nearest(player); target != nil {
			player.Yaw = facing(player, target)
		}
		for _, opponent := range a.fighters[1:] {
			if target := a.nearest(opponent); target != nil {
				opponent.Yaw = facing(opponent, target)
			}
		}
		return a, nil
	}
	return nil, fmt.Errorf("unknown combat %q", id)
}

func ValidateCombatIntent(intent *scriptruntime.CombatIntent) bool {
	return intent != nil && intent.Sequence > 0 && intent.Sequence < 1000000000 && !math.IsNaN(intent.MoveX) && !math.IsInf(intent.MoveX, 0) && !math.IsNaN(intent.MoveZ) && !math.IsInf(intent.MoveZ, 0) && math.Abs(intent.MoveX) <= 1 && math.Abs(intent.MoveZ) <= 1 && (intent.Action == "" || intent.Action == "hand" || intent.Action == "leg" || intent.Action == "throw")
}

func (a *combatAttempt) respond(input scriptruntime.Input, now time.Time) (string, error) {
	if a.ready && (now.Sub(a.started).Milliseconds() > a.definition.TimeoutMs || now.Sub(a.lastInput) > 3*time.Second) {
		return "failure", nil
	}
	if input.CombatToken != a.token {
		return "", nil
	}
	if !a.ready {
		if input.Type == "combatReady" {
			a.ready = true
			a.started = now
			a.lastStep = now
			a.lastInput = now
			a.lastRenew = now
		}
		return "", nil
	}
	if input.Type != "combatInput" {
		return "", nil
	} // Continue/skip cannot win or postpone timeout.
	if !ValidateCombatIntent(input.Combat) {
		return "", ErrInvalidCombatInput
	}
	a.advance(now)
	if a.result != "" {
		return a.result, nil
	}
	if input.Combat.Sequence <= a.sequence {
		return "", nil
	}
	a.sequence = input.Combat.Sequence
	a.lastInput = now
	a.intent = *input.Combat
	if input.Combat.Action != "" {
		for i := range a.definition.Actions {
			move := &a.definition.Actions[i]
			if move.Input == input.Combat.Action {
				// Match practice's short input buffer. A press during recovery must
				// not disappear because it fell between network snapshots. Only a
				// new accepted sequence can refresh it; replay cannot queue attacks.
				a.queuedAction = move
				a.queuedUntil = a.elapsed + float64(a.definition.InputBufferMs)/1000
				break
			}
		}
	}
	a.startQueuedAction()
	return "", nil
}

func (a *combatAttempt) startQueuedAction() {
	if a.queuedAction == nil {
		return
	}
	if a.elapsed < a.introUntil {
		return
	}
	if a.elapsed > a.queuedUntil {
		a.queuedAction = nil
		return
	}
	p := a.fighters[0]
	if p.Health > 0 && p.action == nil && a.elapsed >= p.stunnedUntil {
		a.startAction(p, a.queuedAction)
		a.queuedAction = nil
	}
}

func (a *combatAttempt) advance(now time.Time) {
	delta := now.Sub(a.lastStep).Seconds()
	if delta <= 0 {
		return
	}
	a.lastStep = now
	// A missing client heartbeat fails above rather than granting paused AI or
	// a large catch-up teleport. Bound each integration step while preserving
	// elapsed time; player input still arrives at its actual network cadence.
	for delta > 0 && a.result == "" {
		dt := math.Min(.02, delta)
		delta -= dt
		a.elapsed += dt
		a.step(dt)
	}
}
func distance(a, b *combatFighter) float64 { return math.Hypot(a.X-b.X, a.Z-b.Z) }
func facing(a, b *combatFighter) float64   { return math.Atan2(b.X-a.X, b.Z-a.Z) }
func (a *combatAttempt) nearest(p *combatFighter) *combatFighter {
	var target *combatFighter
	best := math.Inf(1)
	for _, f := range a.fighters {
		if f.Health > 0 && !f.Inactive && combatOpponents(p, f) && distance(p, f) < best {
			target = f
			best = distance(p, f)
		}
	}
	return target
}
func (a *combatAttempt) step(dt float64) {
	// Friendly practice ends on the server's elapsed active time, not defeat
	// or a cinematic acknowledgement. Missed heartbeats still fail in respond.
	if a.definition.PracticeDurationMs > 0 && a.elapsed*1000 >= float64(a.definition.PracticeDurationMs) {
		a.result = "practiced"
		return
	}
	p := a.fighters[0]
	if p.Health <= 0 {
		// A real knockout may have a story consequence. A missed heartbeat or
		// timeout is only failure and must never impersonate an earned defeat.
		a.result = "defeated"
		return
	}
	if a.advanceWaves() {
		return
	}
	target := a.nearest(p)
	if target == nil {
		a.result = "success"
		return
	}
	a.startQueuedAction()
	p.Yaw = facing(p, target)
	p.Guard = a.intent.Guard && p.action == nil
	p.Moving = false
	if p.action == nil && a.elapsed >= p.stunnedUntil {
		magnitude := math.Hypot(a.intent.MoveX, a.intent.MoveZ)
		if magnitude > 0 {
			scale := a.definition.PlayerSpeed * dt / math.Max(1, magnitude)
			if a.intent.Sprint {
				scale *= 1.5
			}
			p.X += a.intent.MoveX * scale
			p.Z += a.intent.MoveZ * scale
			p.Moving = true
		}
		if a.elapsed-p.damagedAt > 3 && p.Health < p.MaxHealth { // Authored slow recovery between exchanges.
			// Fractional recovery is deliberately not accumulated through polling.
			if int((a.elapsed-dt)*4) != int(a.elapsed*4) {
				p.Health++
			}
		}
	}
	a.updateFighterAI(dt)
	a.separate()
	for _, f := range a.fighters {
		if f.Health <= 0 || f.Inactive {
			f.Pose = "defeated"
			f.Moving = false
			f.action = nil
			continue
		}
		if f.action == nil {
			if a.elapsed < f.stunnedUntil {
				f.Pose = "hit"
			} else if f.Guard {
				f.Pose = "guard"
			} else if f.Moving {
				f.Pose = "walk"
			} else {
				f.Pose = "stance"
			}
			continue
		}
		if !f.struck && a.elapsed >= f.started+float64(f.action.StartupMs)/1000 {
			f.struck = true
			for _, v := range a.fighters {
				if v.Health <= 0 || v.Inactive || !combatOpponents(f, v) || a.elapsed < v.invulnerableUntil || distance(f, v) > f.action.Range {
					continue
				}
				angle := math.Abs(math.Atan2(math.Sin(facing(f, v)-f.Yaw), math.Cos(facing(f, v)-f.Yaw)))
				if angle > f.action.ArcDegrees*math.Pi/360 {
					continue
				}
				damage := f.action.Damage
				if f.damageScale > 0 {
					damage = int(math.Round(float64(damage) * f.damageScale))
				}
				if v.Guard && f.action.Input != "throw" {
					damage = f.action.GuardDamage
				}
				v.invulnerableUntil = a.elapsed + 4.0/30 // Same brief post-hit grace as the existing practice core.
				minimumHealth := 0
				if a.definition.PracticeDurationMs > 0 || v.Team == "ally" {
					minimumHealth = 1
				}
				v.Health = max(minimumHealth, v.Health-damage)
				v.damagedAt = a.elapsed
				if damage > 0 {
					v.Guard = false
					v.stunnedUntil = a.elapsed + float64(f.action.HitStunMs)/1000
					v.nextAttack = v.stunnedUntil + .6
					v.Pose = "hit"
					v.started = a.elapsed
				}
				if v.Health == 0 {
					if !combatFriendly(v) {
						a.defeated++
					}
					v.Pose = "defeated"
					v.action = nil
				} else if damage > 0 {
					v.action = nil
				}
				// Basic grapples affect one target. Sweeping strike arcs can hit more
				// than one, without inventing a multi-enemy throw choreography.
				if f.action.Input == "throw" {
					break
				}
			}
		}
		if f.action != nil && a.elapsed >= f.until {
			f.action = nil
			f.nextAttack = a.elapsed + .6
		}
	}
	a.startQueuedAction()
	if p.Health <= 0 {
		a.result = "defeated"
	} else if len(a.definition.Waves) > 0 {
		a.advanceWaves()
	} else if a.nearest(p) == nil {
		a.result = "success"
	}
}
func (a *combatAttempt) startAction(f *combatFighter, move *combatAction) {
	f.action = move
	f.started = a.elapsed
	f.until = a.elapsed + float64(move.DurationMs)/1000
	f.struck = false
	f.Pose = move.Input
	f.Guard = false
	f.Moving = false
}
func (a *combatAttempt) separate() {
	for pass := 0; pass < 2; pass++ {
		for i, f := range a.fighters {
			if f.Health <= 0 {
				continue
			}
			for _, other := range a.fighters[i+1:] {
				if other.Health <= 0 {
					continue
				}
				dx, dz := other.X-f.X, other.Z-f.Z
				d := math.Hypot(dx, dz)
				if d >= combatBodySpacing {
					continue
				}
				if d < .0001 {
					dx = .0001
					dz = 0
					d = .0001
				}
				amount := (combatBodySpacing - math.Min(d, combatBodySpacing)) * .5
				f.X -= dx / d * amount
				f.Z -= dz / d * amount
				other.X += dx / d * amount
				other.Z += dz / d * amount
			}
		}
	}
	for _, f := range a.fighters {
		f.X = math.Max(a.definition.Bounds.MinX, math.Min(a.definition.Bounds.MaxX, f.X))
		f.Z = math.Max(a.definition.Bounds.MinZ, math.Min(a.definition.Bounds.MaxZ, f.Z))
	}
}
func (a *combatAttempt) view(now time.Time) *CombatView {
	v := &CombatView{ID: a.definition.ID, Label: a.definition.Label, Token: a.token, Ready: a.ready, Sequence: a.sequence, RemainingMs: a.definition.TimeoutMs}
	if len(a.definition.Waves) > 0 {
		v.Wave = a.wave + 1
		v.WaveCount = len(a.definition.Waves)
		v.WaveLabel = a.definition.Waves[a.wave].Label
		v.BossTag = a.definition.Waves[a.wave].BossTag
		v.Defeated = a.defeated
		v.TotalOpponents = a.totalOpponents
		v.Intro = a.elapsed < a.introUntil
	}
	if a.definition.PracticeDurationMs > 0 {
		v.Practice = true
		v.RemainingMs = a.definition.PracticeDurationMs
	}
	if a.ready {
		v.RemainingMs = max(0, v.RemainingMs-now.Sub(a.started).Milliseconds())
	}
	for _, f := range a.fighters {
		view := f.CombatActorView
		view.PoseMs = max(0, int64((a.elapsed-f.started)*1000))
		v.Actors = append(v.Actors, view)
	}
	return v
}
func (active *activeEvent) combatYield(now time.Time) Yield {
	y := active.yield(scriptruntime.Event{Type: "combat", Sequence: active.lastRuntimeSequence, Name: "start_combat"})
	y.Combat = active.combat.view(now)
	return y
}
