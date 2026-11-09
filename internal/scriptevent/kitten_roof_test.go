package scriptevent

import (
	"testing"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestKittenRoofRequiresPrerequisitesAndCompletesBothScenes(t *testing.T) {
	ctx, compiled, compiler := compileHarborStory(t, "kitten-roof")
	for _, scenario := range []string{"missing-kitten", "missing-healing", "missing-jimmy", "search-pending", "search-finished", "outside", "free-roam", "already-complete", "decline", "cancel-first", "cancel-second", "complete"} {
		t.Run(scenario, func(t *testing.T) {
			flag := "story.s1.kitten-roof.completed"
			flags := map[string]bool{"story.s1.first-kitten.completed": scenario != "missing-kitten", "story.s1.kitten-healed.completed": scenario != "missing-healing", "story.s1.jimmy-interrogation.completed": scenario != "missing-jimmy", flag: scenario == "already-complete"}
			flags["story.s1.kitten-missing.completed"] = scenario == "search-pending" || scenario == "search-finished"
			flags["story.s1.kitten-found.completed"] = scenario == "search-finished"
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
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "talk", Area: "JU00", Actor: "MEGM"}, WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: 10}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.ju00.first-kitten.shrine": scenario != "outside"}}})
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "missing-kitten" || scenario == "missing-healing" || scenario == "missing-jimmy" || scenario == "search-pending" || scenario == "outside" || scenario == "free-roam" || scenario == "already-complete" {
				if y.RuntimeEvent.Type != "declined" || len(repo.completed) != 0 {
					t.Fatal("ineligible scene", y)
				}
				return
			}
			if scenario == "decline" {
				_, err = engine.Advance(ctx, 1, 2, 91, scriptruntime.Select(y.Options[1].ID))
				if err != nil || len(repo.completed) != 0 {
					t.Fatal("decline settled", err, repo.completed)
				}
				return
			}
			y, err = engine.Advance(ctx, 1, 2, 91, scriptruntime.Select(y.Options[0].ID))
			if err != nil {
				t.Fatal(err)
			}
			for i, id := range []string{"s1.ju00.kitten-roof.scene", "s1.ju00.kitten-medicine.scene"} {
				if y.RuntimeEvent.Name != "start_activity" || *y.RuntimeEvent.Arguments[0].Value != id || len(repo.completed) != 0 {
					t.Fatal("wrong film or premature settlement", y, repo.completed)
				}
				if scenario == "cancel-first" && i == 0 || scenario == "cancel-second" && i == 1 {
					_, err = engine.Advance(ctx, 1, 2, 91, scriptruntime.Cancel())
					if err != nil || len(repo.completed) != 0 {
						t.Fatal("cancel settled", err, repo.completed)
					}
					return
				}
				y, err = engine.Advance(ctx, 1, 2, 91, scriptruntime.Continue())
				if err != nil {
					t.Fatal(err)
				}
			}
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 2 || repo.completed[0].Name != "set_progress" || *repo.completed[0].Arguments[0].Value != "story.s1.kitten-roof.day" || repo.completed[1].Name != "set_flag" || *repo.completed[1].Arguments[0].Value != flag {
				t.Fatal("wrong settled effects", y, repo.completed)
			}
		})
	}
}
