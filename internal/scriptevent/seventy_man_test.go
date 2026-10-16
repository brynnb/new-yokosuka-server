package scriptevent

import (
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestSeventyManYarnOwnsOnlyIndependentAcknowledgedVictory(t *testing.T) {
	ctx, compiled, compiler := compileHarborStory(t, "seventy-man")
	for _, scenario := range []string{"missing-prerequisite", "free-roam", "decline", "cancel-partial", "timeout-retry", "cancel-ending", "success"} {
		t.Run(scenario, func(t *testing.T) {
			mode := store.StoryMode
			if scenario == "free-roam" {
				mode = store.FreeRoamMode
			}
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines,
				State: store.CharacterScriptState{PlayMode: mode, OpeningCompleted: true, Yen: 22836, Flags: map[string]bool{"story.s1.final-pipe.completed": scenario != "missing-prerequisite"}}}}
			bridge, err := scriptruntime.NewBridge(compiler)
			if err != nil {
				t.Fatal(err)
			}
			engine, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			now := time.Unix(1000, 0)
			engine.now = func() time.Time { return now }
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "MFBT"}, WorldFacts{ActorBounds: map[string]map[string]bool{"AKIR": {"s1.mfbt.seventy-man": true}}})
			if err != nil {
				t.Fatal(err)
			}
			pending := func() {
				t.Helper()
				if len(repo.completed) != 0 {
					t.Fatal("premature or future outcome", repo.completed)
				}
			}
			advance := func(in scriptruntime.Input) {
				t.Helper()
				y, err = engine.Advance(ctx, 1, 2, 91, in)
				if err != nil {
					t.Fatal(err)
				}
			}
			choose := func(index int) {
				t.Helper()
				if y.RuntimeEvent.Type != "options" || len(y.Options) != 2 {
					t.Fatal("missing choices", y)
				}
				advance(scriptruntime.Select(y.Options[index].ID))
			}
			if scenario == "missing-prerequisite" || scenario == "free-roam" {
				if y.RuntimeEvent.Type != "declined" {
					t.Fatal("unearned fight", y)
				}
				pending()
				return
			}
			if scenario == "decline" {
				choose(1)
				pending()
				return
			}
			choose(0)
			if y.Combat == nil || y.Combat.TotalOpponents != 70 {
				t.Fatal("missing actual battle", y)
			}
			token := y.Combat.Token
			advance(scriptruntime.Continue())
			if y.Combat == nil || y.Combat.Ready {
				t.Fatal("acknowledgement started/won battle")
			}
			pending()
			advance(scriptruntime.Input{Type: "combatReady", CombatToken: token})
			if scenario == "timeout-retry" {
				now = now.Add(4 * time.Second)
				advance(scriptruntime.Continue())
				pending()
				choose(0)
				if y.Combat == nil || y.Combat.Token == token {
					t.Fatal("retry did not receive fresh combat token")
				}
				next := y.Combat.Token
				advance(scriptruntime.Input{Type: "combatReady", CombatToken: token})
				if y.Combat.Ready {
					t.Fatal("stale token readied new attempt")
				}
				token = next
				advance(scriptruntime.Input{Type: "combatReady", CombatToken: token})
			}
			for seq := int64(1); seq < 9000 && y.Combat != nil; seq++ {
				v := y.Combat
				pending()
				if scenario == "cancel-partial" && v.Defeated >= 8 {
					advance(scriptruntime.Cancel())
					pending()
					return
				}
				now = now.Add(100 * time.Millisecond)
				advance(scriptruntime.Input{Type: "combatInput", CombatToken: token, Combat: seventyCombatIntent(v, seq)})
			}
			if y.RuntimeEvent.Name != "play_sequence" || *y.RuntimeEvent.Arguments[0].Value != "s1.mfbt.seventy-man-victory.start" {
				t.Fatal("fight did not reach independent ending", y)
			}
			pending()
			advance(scriptruntime.Continue())
			if y.RuntimeEvent.Type != "line" {
				t.Fatal("missing authored victory acknowledgement", y)
			}
			if scenario == "cancel-ending" {
				advance(scriptruntime.Cancel())
				pending()
				return
			}
			advance(scriptruntime.Continue())
			pending()
			if y.RuntimeEvent.Name != "play_sequence" || *y.RuntimeEvent.Arguments[0].Value != "s1.mfbt.seventy-man-victory.finish" {
				t.Fatal("ending not cleaned up", y)
			}
			advance(scriptruntime.Continue())
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 1 || repo.completed[0].Name != "set_flag" || *repo.completed[0].Arguments[0].Value != "story.s1.seventy-man.completed" {
				t.Fatal("wrong or future outcome", y, repo.completed)
			}
			if _, err = engine.Advance(ctx, 1, 2, 91, scriptruntime.Input{Type: "combatInput", CombatToken: token, Combat: seventyCombatIntent(&CombatView{Actors: []CombatActorView{{Tag: "AKIR"}}}, 9001)}); err == nil {
				t.Fatal("late input reentered settled event")
			}
		})
	}
}
