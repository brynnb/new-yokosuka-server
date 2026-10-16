package scriptevent

import (
	"fmt"
	"math"
	"regexp"
)

var combatTag = regexp.MustCompile(`^[A-Z0-9_]{4}$`)

func validCombatSpawn(s combatSpawn) bool {
	return combatTag.MatchString(s.Tag) && s.Health > 0 && s.Health <= 10000 && !math.IsNaN(s.X) && !math.IsNaN(s.Y) && !math.IsNaN(s.Z) && !math.IsInf(s.X, 0) && !math.IsInf(s.Y, 0) && !math.IsInf(s.Z, 0) && s.DamageScale >= 0 && s.DamageScale <= 4
}

func (a *combatAttempt) initializeRoster() error {
	pool := map[string]combatSpawn{}
	for i, s := range a.definition.Actors {
		if _, found := pool[s.Tag]; found || !validCombatSpawn(s) {
			return fmt.Errorf("invalid combat roster %s/%s", a.definition.ID, s.Tag)
		}
		if s.Team == "" {
			s.Team = "enemy"
			if i == 0 {
				s.Team = "player"
			}
		}
		if s.Team != "enemy" && s.Team != "ally" && s.Team != "player" || s.Team == "player" && i != 0 || i == 0 && s.Team != "player" {
			return fmt.Errorf("invalid combat team %s/%s", a.definition.ID, s.Tag)
		}
		if s.DamageScale == 0 {
			s.DamageScale = 1
		}
		pool[s.Tag] = s
		a.fighters = append(a.fighters, &combatFighter{CombatActorView: CombatActorView{Tag: s.Tag, X: s.X, Y: s.Y, Z: s.Z, Health: s.Health, MaxHealth: s.Health, Team: s.Team, Pose: "stance"}, damageScale: s.DamageScale, nextAttack: float64(i) * .25})
	}
	if len(a.definition.Waves) == 0 {
		return nil
	}
	if len(a.definition.Waves) > 64 || len(pool) > 32 || a.definition.PracticeDurationMs > 0 || a.definition.WaveDelayMs < 0 || a.definition.WaveDelayMs > 10000 {
		return fmt.Errorf("invalid combat waves %s", a.definition.ID)
	}
	for _, w := range a.definition.Waves {
		seen := map[string]bool{}
		bossFound := w.BossTag == ""
		if len(w.Actors) == 0 || w.IntroMs < 0 || w.IntroMs > 10000 {
			return fmt.Errorf("invalid combat wave %s", a.definition.ID)
		}
		for _, s := range w.Actors {
			base, found := pool[s.Tag]
			if !found || base.Team != "enemy" || seen[s.Tag] || !validCombatSpawn(s) || s.Team != "" && s.Team != "enemy" {
				return fmt.Errorf("invalid wave spawn %s/%s", a.definition.ID, s.Tag)
			}
			seen[s.Tag] = true
			if s.Tag == w.BossTag {
				bossFound = true
			}
			a.totalOpponents++
		}
		if !bossFound {
			return fmt.Errorf("unknown wave boss %s", w.BossTag)
		}
	}
	a.activateWave(0)
	return nil
}

// Stable model slots are prepared once. Every activation is a new server-owned
// fighter: health and attack state reset, player/ally state and the run token do
// not. The revision prevents interpolation from the preceding corpse's pose.
func (a *combatAttempt) activateWave(index int) {
	a.wave = index
	a.waveCleared = false
	a.queuedAction = nil
	for _, f := range a.fighters {
		if !combatFriendly(f) {
			f.Inactive = true
			f.Health = 0
			f.Moving = false
			f.Guard = false
			f.action = nil
		}
	}
	for i, s := range a.definition.Waves[index].Actors {
		for _, f := range a.fighters {
			if f.Tag == s.Tag {
				scale := 1.0
				for _, base := range a.definition.Actors {
					if base.Tag == s.Tag && base.DamageScale > 0 {
						scale = base.DamageScale
						break
					}
				}
				if s.DamageScale > 0 {
					scale = s.DamageScale
				}
				// A new lifetime starts its animation clock now, not at fight
				// start; otherwise later arrivals inherit minutes of pose age.
				*f = combatFighter{CombatActorView: CombatActorView{Tag: s.Tag, X: s.X, Y: s.Y, Z: s.Z, Health: s.Health, MaxHealth: s.Health, Team: "enemy", Pose: "stance", SpawnRevision: index + 1}, started: a.elapsed, damageScale: scale, nextAttack: a.elapsed + float64(i)*.25}
				break
			}
		}
	}
	a.introUntil = a.elapsed + float64(a.definition.Waves[index].IntroMs)/1000
	for _, f := range a.fighters {
		if target := a.nearest(f); target != nil {
			f.Yaw = facing(f, target)
		}
	}
	a.separate()
}

// A dead current cohort is not victory while reinforcements remain. Only
// actual server-simulated knockouts increment defeated; client counts and
// cinematic acknowledgements never enter this decision.
func (a *combatAttempt) advanceWaves() bool {
	if len(a.definition.Waves) == 0 {
		return false
	}
	if a.elapsed < a.introUntil {
		return true
	}
	if a.nearest(a.fighters[0]) != nil {
		return false
	}
	if a.wave == len(a.definition.Waves)-1 {
		if a.defeated == a.totalOpponents {
			a.result = "success"
		} else {
			a.result = "failure"
		}
		return true
	}
	if !a.waveCleared {
		a.waveCleared = true
		a.waveReadyAt = a.elapsed + float64(a.definition.WaveDelayMs)/1000
	}
	if a.elapsed >= a.waveReadyAt {
		a.activateWave(a.wave + 1)
	}
	return true
}
