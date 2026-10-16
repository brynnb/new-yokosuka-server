package scriptevent

import (
	"math"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
)

func TestSeventyOpponentsRequireSeventySimulatedKnockoutsAndAllThreeBosses(t *testing.T) {
	a, err := newCombat("s1.mfbt.seventy-man")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1000, 0)
	token := a.token
	if len(a.fighters) != 13 || a.totalOpponents != 70 || len(a.definition.Waves) != 10 {
		t.Fatal("wrong bounded roster", len(a.fighters), a.totalOpponents)
	}
	if a.view(now).Actors[1].Team != "ally" {
		t.Fatal("Gui Zhang is not an ally")
	}
	a.respond(scriptruntime.Input{Type: "combatReady", CombatToken: token}, now)
	bosses := map[string]bool{}
	waves := map[int]bool{}
	lastDefeated := 0
	var result string
	for seq := int64(1); seq < 9000 && result == ""; seq++ {
		now = now.Add(100 * time.Millisecond)
		// Observe the public positions and issue ordinary movement/guard/kick
		// intents. Do not edit health, hit results or reinforcement state.
		intent := seventyCombatIntent(a.view(now), seq)
		result, err = a.respond(scriptruntime.Input{Type: "combatInput", CombatToken: token, Combat: intent}, now)
		if err != nil {
			t.Fatal(err)
		}
		v := a.view(now)
		waves[v.Wave] = true
		if v.BossTag != "" {
			bosses[v.BossTag] = true
		}
		if v.Defeated < lastDefeated || v.Defeated > 70 {
			t.Fatal("invalid count", v.Defeated)
		}
		lastDefeated = v.Defeated
		if a.token != token {
			t.Fatal("wave replaced the encounter token")
		}
		if v.Defeated < 70 && result == "success" {
			t.Fatal("partial cohort became victory", v.Defeated)
		}
	}
	if result != "success" || a.defeated != 70 || len(waves) != 10 || len(bosses) != 3 {
		t.Fatalf("battle not won: result=%s defeated=%d wave=%d player=%d bosses=%v elapsed=%.1f", result, a.defeated, a.wave, a.fighters[0].Health, bosses, a.elapsed)
	}
	t.Logf("Actual70-opponent win at %.1f seconds, player health %d", a.elapsed, a.fighters[0].Health)
}

func seventyCombatIntent(v *CombatView, seq int64) *scriptruntime.CombatIntent {
	intent := &scriptruntime.CombatIntent{Sequence: seq, Guard: true}
	p := v.Actors[0]
	var target *CombatActorView
	d := math.Inf(1)
	for i := range v.Actors {
		f := &v.Actors[i]
		distance := math.Hypot(f.X-p.X, f.Z-p.Z)
		if f.Tag != "AKIR" && f.Team != "ally" && !f.Inactive && f.Health > 0 && distance < d {
			target = f
			d = distance
		}
	}
	if target != nil {
		if d <= 1.5 {
			intent.Action = "leg"
		}
		if d > 1.45 || d < .9 {
			sign := 1.0
			if d < .9 {
				sign = -1
			}
			intent.MoveX = sign * (target.X - p.X) / math.Max(.01, d)
			intent.MoveZ = sign * (target.Z - p.Z) / math.Max(.01, d)
		}
	}
	return intent
}

func TestWaveActivationRetainsFriendlyHealthAndResetsSlotsWithoutClientAuthority(t *testing.T) {
	a, err := newCombat("s1.mfbt.seventy-man")
	if err != nil {
		t.Fatal(err)
	}
	a.fighters[0].Health = 63
	a.fighters[1].Health = 42
	token := a.token
	for _, f := range a.fighters {
		if !combatFriendly(f) {
			f.Health = 0
		}
	}
	a.advanceWaves()
	if a.result == "success" {
		t.Fatal("zeroing a pool won70 fights")
	}
	a.elapsed = 2
	a.advanceWaves()
	if a.wave != 1 || a.defeated != 0 || a.token != token || a.fighters[0].Health != 63 || a.fighters[1].Health != 42 {
		t.Fatal("reinforcement reset progress, health or token")
	}
	for _, f := range a.fighters {
		if f.Tag == "R001" && (f.Health != 18 || f.Inactive || f.SpawnRevision != 2 || f.action != nil) {
			t.Fatal("slot did not become a fresh fighter", f)
		}
	}
	for _, f := range a.view(time.Unix(1000, 0)).Actors {
		if f.Tag == "R001" && f.PoseMs != 0 {
			t.Fatal("new lifetime inherited preceding animation age", f.PoseMs)
		}
	}
	if a.nearest(a.fighters[1]) == a.fighters[0] {
		t.Fatal("ally targets Ryo")
	}
}

func TestCombatTeamsPreventFriendlyFireAndMalformedWaves(t *testing.T) {
	a, err := newCombat("s1.mfbt.seventy-man")
	if err != nil {
		t.Fatal(err)
	}
	p, ally := a.fighters[0], a.fighters[1]
	enemy := a.fighters[2]
	if combatOpponents(p, ally) || !combatOpponents(ally, enemy) || combatOpponents(enemy, a.fighters[3]) {
		t.Fatal("incorrect team relationship")
	}
	// Put Gui Zhang directly inside Ryo's strike, with the hostile cast out
	// of range. Exercise damage resolution, not just the relationship helper.
	ally.X = p.X
	ally.Z = p.Z + 0.8
	p.Yaw = 0
	for _, f := range a.fighters[2:] {
		f.X = p.X + 5
		f.Z = p.Z + 5
	}
	a.startAction(p, &a.definition.Actions[0])
	a.elapsed = .2
	a.step(.02)
	if ally.Health != 100 || p.Health != 100 {
		t.Fatal("friendly strike changed health", p.Health, ally.Health)
	}
	for _, change := range []func(*combatAttempt){
		func(a *combatAttempt) { a.definition.Waves[0].Actors[0].Tag = "KISY" },
		func(a *combatAttempt) { a.definition.Waves[0].Actors[1].Tag = a.definition.Waves[0].Actors[0].Tag },
		func(a *combatAttempt) { a.definition.Waves[0].BossTag = "FAKE" },
		func(a *combatAttempt) { a.definition.Waves[0].Actors[0].Health = 0 },
	} {
		b, err := newCombat("s1.mfbt.seventy-man")
		if err != nil {
			t.Fatal(err)
		}
		change(b)
		b.fighters = nil
		if b.initializeRoster() == nil {
			t.Fatal("invalid reinforcement accepted")
		}
	}
}
