package scriptevent

import (
	"strings"
	"testing"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestKittenMissingReportKeepsNameAndCancelsAtomically(t *testing.T) {
	ctx, compiled, compiler := compileHarborStory(t, "kitten-missing")
	for _, scenario := range []string{"mimi", "chibi", "tama", "unnamed", "cancel", "missing-healing", "missing-chen", "after-roof", "already-reported", "outside", "free-roam"} {
		t.Run(scenario, func(t *testing.T) {
			flags := map[string]bool{"story.s1.first-kitten.completed": true, "story.s1.kitten-healed.completed": scenario != "missing-healing", "story.s1.master-chen-mirror.completed": scenario != "missing-chen", "story.s1.kitten-roof.completed": scenario == "after-roof", "story.s1.kitten-missing.completed": scenario == "already-reported"}
			if scenario == "mimi" || scenario == "chibi" || scenario == "tama" {
				flags["story.s1.kitten-name."+scenario] = true
			}
			mode := store.StoryMode
			if scenario == "free-roam" {
				mode = store.FreeRoamMode
			}
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: store.CharacterScriptState{PlayMode: mode, OpeningCompleted: true, Flags: flags}}}
			bridge, err := scriptruntime.NewBridge(compiler)
			if err != nil {
				t.Fatal(err)
			}
			engine, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			hour := 12.0
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "talk", Area: "JU00", Actor: "MEGM"}, WorldFacts{GameHour: &hour, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.ju00.first-kitten.shrine": scenario != "outside"}}})
			if err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "missing-healing", "missing-chen", "after-roof", "already-reported", "outside", "free-roam":
				if y.RuntimeEvent.Type != "declined" || len(repo.completed) != 0 {
					t.Fatal("ineligible report", y)
				}
				return
			}
			want := scenario
			if want != "mimi" && want != "chibi" {
				want = "tama"
			}
			heard := false
			for i := 0; i < 30 && y.RuntimeEvent.Type != "complete"; i++ {
				if y.Line != nil && y.Line.Text != nil && strings.Contains(strings.ToLower(*y.Line.Text), want) {
					heard = true
				}
				input := scriptruntime.Continue()
				if scenario == "cancel" && heard {
					input = scriptruntime.Cancel()
				}
				y, err = engine.Advance(ctx, 1, 2, 91, input)
				if err != nil {
					t.Fatal(err)
				}
				if scenario == "cancel" && heard {
					if len(repo.completed) != 0 {
						t.Fatal("cancel settled report", repo.completed)
					}
					return
				}
			}
			if !heard || y.RuntimeEvent.Type != "complete" {
				t.Fatal("missing report or name", want, y)
			}
			effects := map[string]bool{}
			for _, effect := range repo.completed {
				if effect.Name != "set_flag" {
					t.Fatal("unexpected effect", effect)
				}
				effects[*effect.Arguments[0].Value] = true
			}
			if !effects["story.s1.kitten-missing.completed"] || !effects["notebook.s1.kitten-missing"] {
				t.Fatal("missing report receipt", effects)
			}
			if !flags["story.s1.kitten-name.mimi"] && !flags["story.s1.kitten-name.chibi"] && !flags["story.s1.kitten-name.tama"] && (!effects["story.s1.kitten-name.tama"] || !effects["story.s1.kitten-name.completed"]) {
				t.Fatal("missing default name", effects)
			}
		})
	}
}

func TestKittenFoundCompletesOnlyAfterReunion(t *testing.T) {
	ctx, compiled, compiler := compileHarborStory(t, "kitten-found")
	for _, scenario := range []string{"complete", "cancel-found", "cancel-reunion", "missing-report", "outside", "free-roam", "already-found"} {
		t.Run(scenario, func(t *testing.T) {
			mode := store.StoryMode
			if scenario == "free-roam" {
				mode = store.FreeRoamMode
			}
			flags := map[string]bool{"story.s1.kitten-missing.completed": scenario != "missing-report", "story.s1.kitten-found.completed": scenario == "already-found", "story.s1.kitten-name.mimi": true}
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: store.CharacterScriptState{PlayMode: mode, OpeningCompleted: true, Flags: flags}}}
			bridge, err := scriptruntime.NewBridge(compiler)
			if err != nil {
				t.Fatal(err)
			}
			engine, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "use", Area: "JU00", Object: "CATM"}, WorldFacts{ActorBounds: map[string]map[string]bool{"AKIR": {"s1.ju00.kitten-search": scenario != "outside"}}})
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "missing-report" || scenario == "outside" || scenario == "free-roam" || scenario == "already-found" {
				if y.RuntimeEvent.Type != "declined" || len(repo.completed) != 0 {
					t.Fatal("ineligible search", y)
				}
				return
			}
			commands := []string{}
			for i := 0; i < 70 && y.RuntimeEvent.Type != "complete"; i++ {
				if y.RuntimeEvent.Type == "command" {
					commands = append(commands, y.RuntimeEvent.Name+":"+*y.RuntimeEvent.Arguments[0].Value)
					if len(repo.completed) != 0 {
						t.Fatal("early settlement", repo.completed)
					}
					if (scenario == "cancel-found" && *y.RuntimeEvent.Arguments[0].Value == "s1.ju00.kitten-found.start") || (scenario == "cancel-reunion" && *y.RuntimeEvent.Arguments[0].Value == "s1.ju00.kitten-reunion.start") {
						_, err = engine.Advance(ctx, 1, 2, 91, scriptruntime.Cancel())
						if err != nil || len(repo.completed) != 0 {
							t.Fatal("cancel settled", err, repo.completed)
						}
						return
					}
				}
				y, err = engine.Advance(ctx, 1, 2, 91, scriptruntime.Continue())
				if err != nil {
					t.Fatal(err)
				}
			}
			if y.RuntimeEvent.Type != "complete" || len(commands) != 4 {
				t.Fatal("incorrect reunion commands", commands, y)
			}
			effects := map[string]bool{}
			travel := false
			for _, effect := range repo.completed {
				if effect.Name == "set_flag" {
					effects[*effect.Arguments[0].Value] = true
				}
				if effect.Name == "travel_story" && *effect.Arguments[0].Value == "s1.yamanose.kitten-reunion" {
					travel = true
				}
			}
			if !travel || !effects["story.s1.kitten-found.completed"] || !effects["notebook.s1.kitten-found"] {
				t.Fatal("missing completed reunion effects", effects)
			}
		})
	}
}
