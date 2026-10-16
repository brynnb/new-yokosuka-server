package scriptevent

import (
	"math"
	"sort"
)

func combatFriendly(f *combatFighter) bool { return f.Tag == "AKIR" || f.Team == "ally" }
func combatOpponents(a, b *combatFighter) bool {
	return a != b && combatFriendly(a) != combatFriendly(b)
}

// Both sides use the same movement/attack rules. Allies select enemies, never
// the player; enemy engagement is bounded across both friendly targets.
func (a *combatAttempt) updateFighterAI(dt float64) {
	ordered := append([]*combatFighter(nil), a.fighters[1:]...)
	distanceToTarget := func(f *combatFighter) float64 {
		if t := a.nearest(f); t != nil {
			return distance(f, t)
		}
		return math.Inf(1)
	}
	sort.SliceStable(ordered, func(i, j int) bool { return distanceToTarget(ordered[i]) < distanceToTarget(ordered[j]) })
	attackers := 0
	engaged := make(map[*combatFighter]bool, a.definition.MaxAttackers)
	for _, f := range ordered {
		f.Moving = false
		f.Guard = false
		if f.Health <= 0 || f.Inactive {
			continue
		}
		if t := a.nearest(f); t != nil {
			f.Yaw = facing(f, t)
		}
		if f.action != nil && !combatFriendly(f) {
			attackers++
			engaged[f] = true
		}
	}
	for _, f := range ordered {
		if f.Health > 0 && !f.Inactive && !combatFriendly(f) && !engaged[f] && len(engaged) < a.definition.MaxAttackers {
			engaged[f] = true
		}
	}
	waitingDistance := 0.0
	for _, move := range a.definition.Actions {
		waitingDistance = math.Max(waitingDistance, move.Range+combatBodySpacing)
	}
	for _, f := range ordered {
		if f.Health <= 0 || f.Inactive || f.action != nil || a.elapsed < f.stunnedUntil {
			continue
		}
		target := a.nearest(f)
		if target == nil {
			continue
		}
		d := distance(f, target)
		if !combatFriendly(f) && !engaged[f] {
			// Waiting opponents must not crowd either target and block the active
			// attacker. This preserves the original shared engagement boundary.
			if d < waitingDistance {
				step := math.Min(waitingDistance-d, a.definition.EnemySpeed*dt)
				f.X -= math.Sin(f.Yaw) * step
				f.Z -= math.Cos(f.Yaw) * step
				f.Moving = true
			}
			continue
		}
		if d > 1.1 {
			speed := a.definition.EnemySpeed * dt
			f.X += math.Sin(f.Yaw) * speed
			f.Z += math.Cos(f.Yaw) * speed
			f.Moving = true
		}
		if d <= 1.25 && a.elapsed >= f.nextAttack && (combatFriendly(f) || attackers < a.definition.MaxAttackers) {
			a.startAction(f, &a.definition.Actions[0])
			if !combatFriendly(f) {
				attackers++
			}
		}
	}
}
