package scriptevent

import (
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestKittenNozomiFilmIsPersonalAndCancellable(t *testing.T) {
	ctx, compiled, compiler := compileHarborStory(t, "kitten-nozomi")
	for _, scenario := range []string{"missing-first", "same-day", "outside", "night", "free-roam", "after-roof", "adopted", "already-complete", "decline", "cancel", "complete", "old-save"} {
		t.Run(scenario, func(t *testing.T) {
			flag := "story.s1.kitten-nozomi.completed"
			flags := map[string]bool{"story.s1.first-kitten.completed": scenario != "missing-first", "story.s1.kitten-roof.completed": scenario == "after-roof", "story.s1.kitten-adopted.completed": scenario == "adopted", flag: scenario == "already-complete"}
			progress := map[string]float64{"story.s1.first-kitten.day": float64(time.Date(1986, 12, 3, 0, 0, 0, 0, time.UTC).Unix() / 86400)}
			if scenario == "old-save" {
				delete(progress, "story.s1.first-kitten.day")
			}
			mode := store.StoryMode
			if scenario == "free-roam" {
				mode = store.FreeRoamMode
			}
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: store.CharacterScriptState{PlayMode: mode, OpeningCompleted: true, Flags: flags, Progress: progress}}}
			bridge, err := scriptruntime.NewBridge(compiler)
			if err != nil {
				t.Fatal(err)
			}
			engine, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			hour, day := 12.0, 4
			if scenario == "night" {
				hour = 22
			}
			if scenario == "same-day" {
				day = 3
			}
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "use", Area: "JU00", Object: "CATM"}, WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: day}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.ju00.first-kitten.shrine": scenario != "outside"}}})
			if err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "missing-first", "same-day", "outside", "night", "free-roam", "after-roof", "adopted", "already-complete":
				if y.RuntimeEvent.Type != "declined" || len(repo.completed) != 0 {
					t.Fatal("ineligible film", y)
				}
				return
			case "decline":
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
			if y.RuntimeEvent.Name != "start_activity" || *y.RuntimeEvent.Arguments[0].Value != "s1.ju00.kitten-nozomi.scene" || len(repo.completed) != 0 {
				t.Fatal("wrong or prematurely settled film", y, repo.completed)
			}
			if scenario == "cancel" {
				_, err = engine.Advance(ctx, 1, 2, 91, scriptruntime.Cancel())
				if err != nil || len(repo.completed) != 0 {
					t.Fatal("cancel settled", err, repo.completed)
				}
				return
			}
			y, err = engine.Advance(ctx, 1, 2, 91, scriptruntime.Continue())
			if err != nil || y.RuntimeEvent.Type != "complete" || len(repo.completed) != 1 || repo.completed[0].Name != "set_flag" || *repo.completed[0].Arguments[0].Value != flag {
				t.Fatal("wrong film completion", err, y, repo.completed)
			}
		})
	}
}
