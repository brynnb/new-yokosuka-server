package scriptevent

import (
	"context"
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
				now = now.Add(5 * time.Minute)
				view = advance(scriptruntime.Input{Type: "combatResult", CombatToken: view.Combat.Token, Combat: &scriptruntime.CombatResult{Outcome: "failure"}})
			} else {
				view = advance(scriptruntime.Input{Type: "combatResult", CombatToken: view.Combat.Token, Combat: &scriptruntime.CombatResult{Outcome: "success"}})
			}
			if view.RuntimeEvent.Type != "complete" {
				t.Fatalf("fight did not terminate: %+v", view)
			}
			if (len(repo.completed) > 0) != (ending == "success") {
				t.Fatal("invalid result settlement")
			}
			if _, err := engine.Advance(ctx, 1, 2, 91, scriptruntime.Input{Type: "combatResult", CombatToken: "old"}); err == nil {
				t.Fatal("late input reentered completed fight")
			}
		})
	}
}
