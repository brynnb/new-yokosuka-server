package scriptevent

import (
	"context"
	"fmt"
	"math"
	"os"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestCombatYarnBoundaryRequiresVictoryAndRejectsLateInputs(t *testing.T) {
	path := os.Getenv("NEW_YOKOSUKA_YARN_COMPILER")
	if path == "" {
		t.Skip("Yarn compiler required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	compiler, err := scriptcontent.NewProcessCompiler(path)
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := compiler.Compile(ctx, "combat-test.yarn", `title: Start
---
<<start_combat "s1.d000.parking-lot">>
<<if combat_result("s1.d000.parking-lot") == "success">>
<<set_flag "won-fight">>
<<endif>>
<<complete>>
===
`)
	if err != nil || !compiled.Valid {
		t.Fatalf("combat compilation: %v %+v", err, compiled.Diagnostics)
	}
	for _, ending := range []string{"success", "timeout", "cancel"} {
		t.Run(ending, func(t *testing.T) {
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines}}
			bridge, err := scriptruntime.NewBridge(path)
			if err != nil {
				t.Fatal(err)
			}
			engine, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			now := time.Unix(1000, 0)
			engine.now = func() time.Time { return now }
			view, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "activity", Activity: "combat-test"}, WorldFacts{})
			if err != nil {
				t.Fatal(err)
			}
			advance := func(input scriptruntime.Input) Yield {
				t.Helper()
				next, err := engine.Advance(ctx, 1, 2, 91, input)
				if err != nil {
					t.Fatal(err)
				}
				return next
			}
			if view.Combat == nil || view.Combat.Ready {
				t.Fatal("missing preparation boundary")
			}
			if ending == "cancel" {
				advance(scriptruntime.Cancel())
				if !repo.cancelled || len(repo.completed) != 0 {
					t.Fatal("cancelled combat settled")
				}
				return
			}
			view = advance(scriptruntime.Input{Type: "combatReady", CombatToken: view.Combat.Token})
			if ending == "timeout" {
				now = now.Add(4 * time.Second)
				view = advance(scriptruntime.Continue())
			} else {
				for seq := int64(1); seq < 1700 && view.Combat != nil; seq++ {
					now = now.Add(100 * time.Millisecond)
					view = advance(scriptruntime.Input{Type: "combatInput", CombatToken: view.Combat.Token, Combat: &scriptruntime.CombatIntent{Sequence: seq, Guard: true, Action: "leg"}})
				}
			}
			if view.RuntimeEvent.Type != "complete" {
				t.Fatalf("fight did not terminate: %+v", view)
			}
			if (len(repo.completed) > 0) != (ending == "success") {
				t.Fatal("invalid result settlement")
			}
			if _, err := engine.Advance(ctx, 1, 2, 91, scriptruntime.Input{Type: "combatInput", CombatToken: "old"}); err == nil {
				t.Fatal("late input reentered completed fight")
			}
		})
	}
}

func TestCombatControlsHealthWithoutClientOutcome(t *testing.T) {
	a, err := newCombat("s1.d000.parking-lot")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1000, 0)
	if result, err := a.respond(scriptruntime.Continue(), now.Add(time.Minute)); result != "" || err != nil || a.ready {
		t.Fatal("Continue awarded combat readiness/result")
	}
	a.respond(scriptruntime.Input{Type: "combatReady", CombatToken: a.token}, now)
	if result, err := a.respond(scriptruntime.Input{Type: "combatInput", CombatToken: a.token, Combat: &scriptruntime.CombatIntent{Sequence: 1, MoveX: math.NaN()}}, now); result != "" || err != ErrInvalidCombatInput {
		t.Fatal("invalid movement was accepted")
	}
	// A real intent policy defends/kicks and moves out of crowded strike range.
	// No health values, hit claims or fabricated victory enter the simulation.
	var result string
	for sequence := int64(1); sequence < 1700 && result == ""; sequence++ {
		now = now.Add(100 * time.Millisecond)
		p := a.fighters[0]
		target := a.nearest(p)
		if target == nil {
			break
		}
		intent := &scriptruntime.CombatIntent{Sequence: sequence, Guard: true, Action: "leg"}
		d := distance(p, target)
		if d < .9 {
			intent.MoveX = (p.X - target.X) / math.Max(.01, d)
			intent.MoveZ = (p.Z - target.Z) / math.Max(.01, d)
		}
		result, err = a.respond(scriptruntime.Input{Type: "combatInput", CombatToken: a.token, Combat: intent}, now)
		if err != nil {
			t.Fatal(err)
		}
		if sequence == 1 {
			health := a.fighters[1].Health
			a.respond(scriptruntime.Input{Type: "combatInput", CombatToken: a.token, Combat: intent}, now)
			if a.fighters[1].Health != health {
				t.Fatal("duplicate intent dealt damage")
			}
		}
	}
	if result != "success" {
		t.Fatalf("defensive policy could not win: %s player=%d elapsed=%.1f", result, a.fighters[0].Health, a.elapsed)
	}
	for _, f := range a.fighters[1:] {
		if f.Health != 0 {
			t.Fatal("victory with an undefeated opponent")
		}
	}
}

func TestCombatTimeoutAndStaleTokenCannotWin(t *testing.T) {
	a, _ := newCombat("s1.d000.parking-lot")
	now := time.Unix(1000, 0)
	a.respond(scriptruntime.Input{Type: "combatReady", CombatToken: a.token}, now)
	old := a.token
	b, _ := newCombat("s1.d000.parking-lot")
	b.respond(scriptruntime.Input{Type: "combatReady", CombatToken: old}, now)
	if b.ready {
		t.Fatal("old attempt authorized new readiness")
	}
	result, _ := a.respond(scriptruntime.Input{Type: "combatInput", CombatToken: a.token, Combat: &scriptruntime.CombatIntent{Sequence: 1}}, now.Add(4*time.Second))
	if result != "failure" {
		t.Fatal("stalled fight did not fail")
	}
}

func TestFriendlyPracticeUsesServerTimeNotDefeatOrMovieCompletion(t *testing.T) {
	a, err := newCombat("s1.jhd0.fuku-practice")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1000, 0)
	if !a.view(now).Practice || a.view(now).RemainingMs != 30000 {
		t.Fatal("missing practice policy")
	}
	if a.fighters[0].Yaw != facing(a.fighters[0], a.fighters[1]) || a.fighters[1].Yaw != facing(a.fighters[1], a.fighters[0]) {
		t.Fatal("prepared practice partners do not face each other")
	}
	a.respond(scriptruntime.Input{Type: "combatReady", CombatToken: a.token}, now)
	// Continue is a movie/dialogue acknowledgement, never practice input.
	if result, _ := a.respond(scriptruntime.Continue(), now.Add(time.Second)); result != "" || a.elapsed != 0 {
		t.Fatal("movie acknowledgement advanced practice")
	}
	a.fighters[1].Health = 1
	var result string
	for seq := int64(1); seq <= 305 && result == ""; seq++ {
		now = now.Add(100 * time.Millisecond)
		result, err = a.respond(scriptruntime.Input{Type: "combatInput", CombatToken: a.token, Combat: &scriptruntime.CombatIntent{Sequence: seq, Action: "leg"}}, now)
		if err != nil {
			t.Fatal(err)
		}
		if seq < 300 && result != "" {
			t.Fatal("practice ended early", result)
		}
	}
	if result != "practiced" {
		t.Fatal("wrong practice ending", result)
	}
	for _, fighter := range a.fighters {
		if fighter.Health < 1 {
			t.Fatal("friendly spar defeated an actor")
		}
	}
	b, _ := newCombat("s1.jhd0.fuku-practice")
	b.respond(scriptruntime.Input{Type: "combatReady", CombatToken: b.token}, now)
	if result, _ = b.respond(scriptruntime.Continue(), now.Add(4*time.Second)); result != "failure" {
		t.Fatal("missing heartbeat completed practice")
	}
}

func TestWaitingFightersKeepSpaceUntilAnEngagementSlotOpens(t *testing.T) {
	a, err := newCombat("s1.d000.parking-lot")
	if err != nil {
		t.Fatal(err)
	}
	a.definition.MaxAttackers = 3
	a.definition.Bounds.MinX, a.definition.Bounds.MaxX, a.definition.Bounds.MinZ, a.definition.Bounds.MaxZ = -10, 10, -10, 10
	positions := [][2]float64{{0, 0}, {1.1, 0}, {0, 1.1}, {-1.1, 0}, {0, -1.8}, {0, -3}}
	for i, f := range a.fighters {
		f.X, f.Z = positions[i][0], positions[i][1]
	}
	a.step(.02)
	p, waiting, far := a.fighters[0], a.fighters[4], a.fighters[5]
	if waiting.action != nil || distance(p, waiting) < 1.8 || distance(p, far) < 3 {
		t.Fatal("waiting fighters crowded the player")
	}
	before := distance(p, waiting)
	a.fighters[1].Health = 0
	a.step(.02)
	if distance(p, waiting) >= before {
		t.Fatal("waiting fighter did not acquire the freed turn")
	}
}

func TestCombatHumanAttackCadence(t *testing.T) {
	for _, cadence := range []time.Duration{100, 250, 500, 800} {
		t.Run(fmt.Sprintf("%dms", cadence), func(t *testing.T) {
			a, err := newCombat("s1.d000.parking-lot")
			if err != nil {
				t.Fatal(err)
			}
			now := time.Unix(1000, 0)
			a.respond(scriptruntime.Input{Type: "combatReady", CombatToken: a.token}, now)
			lastAction := now.Add(-time.Second)
			var result string
			for seq := int64(1); seq < 1700 && result == ""; seq++ {
				now = now.Add(100 * time.Millisecond)
				intent := &scriptruntime.CombatIntent{Sequence: seq, Guard: true}
				if now.Sub(lastAction) >= cadence*time.Millisecond {
					intent.Action = "leg"
					lastAction = now
				}
				result, err = a.respond(scriptruntime.Input{Type: "combatInput", CombatToken: a.token, Combat: intent}, now)
				if err != nil {
					t.Fatal(err)
				}
			}
			if result != "success" {
				t.Fatalf("guard/kick policy at %dms failed: %s HP=%d elapsed=%.1f", cadence, result, a.fighters[0].Health, a.elapsed)
			}
		})
	}
}
