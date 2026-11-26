package scriptevent

import (
	"slices"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestKittenNamingUsesPersonalDayAndCommitsOnlyTheChosenResponse(t *testing.T) {
	ctx, compiled, compiler := compileHarborStory(t, "kitten-name")
	firstDay := float64(time.Date(1986, 12, 3, 0, 0, 0, 0, time.UTC).Unix() / 86400)
	for _, scenario := range []string{"mimi", "sasuke", "chibi", "tama", "cancel", "old-save", "same-day", "wrong-hours", "wrong-bounds", "missing-intro", "free-roam", "already-complete"} {
		t.Run(scenario, func(t *testing.T) {
			mode := store.StoryMode
			if scenario == "free-roam" {
				mode = store.FreeRoamMode
			}
			progress := map[string]float64{"story.s1.first-kitten.day": firstDay}
			if scenario == "old-save" {
				delete(progress, "story.s1.first-kitten.day")
			}
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: store.CharacterScriptState{PlayMode: mode, OpeningCompleted: true, Flags: map[string]bool{"story.s1.first-kitten.completed": scenario != "missing-intro", "story.s1.kitten-name.completed": scenario == "already-complete"}, Progress: progress}}}
			bridge, err := scriptruntime.NewBridge(compiler)
			if err != nil {
				t.Fatal(err)
			}
			engine, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			day, hour := 4, 12.0
			if scenario == "same-day" {
				day = 3
			}
			if scenario == "wrong-hours" {
				hour = 20
			}
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "talk", Area: "JU00", Actor: "MEGM"}, WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: day}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.ju00.first-kitten.shrine": scenario != "wrong-bounds"}}})
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "same-day" || scenario == "wrong-hours" || scenario == "wrong-bounds" || scenario == "missing-intro" || scenario == "free-roam" || scenario == "already-complete" {
				if y.RuntimeEvent.Type != "declined" {
					t.Fatal("ineligible naming", y)
				}
				return
			}
			choice := 0
			switch scenario {
			case "sasuke":
				choice = 1
			case "chibi":
				choice = 2
			case "tama":
				choice = 3
			}
			selected := false
			for step := 0; step < 80 && y.RuntimeEvent.Type != "complete"; step++ {
				input := scriptruntime.Continue()
				if y.RuntimeEvent.Type == "options" {
					if len(y.Options) != 4 {
						t.Fatal("wrong naming options", y.Options)
					}
					input = scriptruntime.Select(y.Options[choice].ID)
					selected = true
				}
				if scenario == "cancel" && selected {
					input = scriptruntime.Cancel()
				}
				y, err = engine.Advance(ctx, 1, 2, 91, input)
				if err != nil {
					t.Fatal(err)
				}
				if scenario == "cancel" && selected {
					if len(repo.completed) != 0 {
						t.Fatal("cancelled choice settled")
					}
					return
				}
			}
			if y.RuntimeEvent.Type != "complete" || !selected {
				t.Fatal("conversation did not complete", y)
			}
			want := map[string]string{"mimi": "mimi", "old-save": "mimi", "sasuke": "sasuke-rejected", "chibi": "chibi", "tama": "tama"}[scenario]
			flags := map[string]bool{}
			for _, effect := range repo.completed {
				if effect.Name != "set_flag" {
					t.Fatal("unexpected naming effect", effect)
				}
				flags[*effect.Arguments[0].Value] = true
			}
			if len(flags) != 2 || !flags["story.s1.kitten-name.completed"] || !flags["story.s1.kitten-name."+want] {
				t.Fatal("wrong saved choice", flags)
			}
		})
	}
}

func TestKittenCheckInOnlyCreditsAcknowledgedCare(t *testing.T) {
	for _, route := range []string{"kitten-check-in", "kitten-after-recovery"} {
		ctx, compiled, compiler := compileHarborStory(t, route)
		for _, scenario := range []string{"visit", "pet", "cancel", "missing", "adopted"} {
			t.Run(route+"-"+scenario, func(t *testing.T) {
				var earned float64
				for attempt := 0; attempt < 2; attempt++ {
					flags := map[string]bool{"story.s1.first-kitten.completed": true, "story.s1.kitten-name.completed": attempt == 1, "story.s1.kitten-healed.completed": route == "kitten-after-recovery", "story.s1.kitten-missing.completed": scenario == "missing", "story.s1.kitten-adopted.completed": scenario == "adopted"}
					repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Flags: flags, Progress: map[string]float64{"story.s1.kitten-care.points": earned}}}}
					bridge, err := scriptruntime.NewBridge(compiler)
					if err != nil {
						t.Fatal(err)
					}
					engine, err := New(repo, bridge)
					if err != nil {
						t.Fatal(err)
					}
					hour := 12.0
					yielded, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "talk", Area: "JU00", Actor: "MEGM"}, WorldFacts{GameHour: &hour, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.ju00.first-kitten.shrine": true}}})
					if err != nil {
						t.Fatal(err)
					}
					petted := false
					for i := 0; i < 24 && yielded.RuntimeEvent.Type != "complete"; i++ {
						input := scriptruntime.Continue()
						if yielded.RuntimeEvent.Type == "options" {
							if scenario == "adopted" || scenario == "missing" {
								t.Fatal("absent kitten offered for petting")
							}
							choice := 0
							if scenario == "pet" || scenario == "cancel" {
								choice = 1
								petted = true
							}
							input = scriptruntime.Select(yielded.Options[choice].ID)
						} else if scenario == "cancel" && petted {
							if yielded.Line == nil || !slices.Contains(yielded.Line.Metadata, "voice:E1041A140") {
								t.Fatalf("missing kitten acknowledgement: %+v", yielded.Line)
							}
							_, err = engine.Advance(ctx, 1, 2, 91, scriptruntime.Cancel())
							if err != nil {
								t.Fatal(err)
							}
							break
						}
						yielded, err = engine.Advance(ctx, 1, 2, 91, input)
						if err != nil {
							t.Fatal(err)
						}
					}
					if scenario == "pet" {
						if !petted || len(repo.completed) != 1 {
							t.Fatal("missing sole earned care effect", repo.completed)
						}
						effect := repo.completed[0]
						if effect.Name != "increment_progress" || *effect.Arguments[0].Value != "story.s1.kitten-care.points" || *effect.Arguments[1].Value != "1" {
							t.Fatal("wrong care effect", effect)
						}
						earned++
					} else if len(repo.completed) != 0 {
						t.Fatal("unearned care", repo.completed)
					}
				}
				if scenario == "pet" && earned != 2 {
					t.Fatal("visits did not accumulate from zero")
				}
			})
		}
	}
}
