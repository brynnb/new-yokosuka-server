package scriptevent

import (
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestNozomiHomeAndRestRequireAcknowledgementAndNeverRewindTime(t *testing.T) {
	for _, stage := range []struct{ slug, area, bounds string }{
		{"nozomi-home-entry", "TERY", "s1.tery.nozomi-home-entry"},
		{"nozomi-home", "NBIK", "s1.nbik.nozomi-home"},
		{"final-morning", "JOMO", "s1.jomo.final-morning"},
	} {
		t.Run(stage.slug, func(t *testing.T) {
			ctx, compiled, compiler := compileHarborStory(t, stage.slug)
			for _, scenario := range []string{"missing-prerequisite", "free-roam", "opening-incomplete", "wrong-bounds", "already-complete", "leave", "cancel", "success", "exact-target", "late"} {
				t.Run(scenario, func(t *testing.T) {
					isEntry, isRest := stage.slug == "nozomi-home-entry", stage.slug == "final-morning"
					flags := map[string]bool{"story.s1.nozomi-ride.completed": true, "story.s1.nozomi-rescue.completed": true, "story.s1.nozomi-home.completed": isRest}
					if scenario == "missing-prerequisite" {
						if isRest {
							flags["story.s1.nozomi-home.completed"] = false
						} else {
							flags["story.s1.nozomi-rescue.completed"] = false
						}
					}
					done := "story.s1." + stage.slug + ".completed"
					flags[done] = scenario == "already-complete"
					mode := store.StoryMode
					if scenario == "free-roam" {
						mode = store.FreeRoamMode
					}
					repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines,
						State: store.CharacterScriptState{PlayMode: mode, OpeningCompleted: scenario != "opening-incomplete", Flags: flags, Yen: 22836}}}
					bridge, err := scriptruntime.NewBridge(compiler)
					if err != nil {
						t.Fatal(err)
					}
					engine, err := New(repo, bridge)
					if err != nil {
						t.Fatal(err)
					}
					current := time.Date(1986, 12, 31, 0, 30, 0, 0, time.UTC)
					targetHour, targetMinute := 5, 56
					if isRest {
						current = time.Date(1986, 12, 31, 5, 56, 0, 0, time.UTC)
						targetHour, targetMinute = 7, 30
					}
					if scenario == "exact-target" {
						current = time.Date(1986, 12, 31, targetHour, targetMinute, 0, 0, time.UTC)
					}
					if scenario == "late" {
						current = time.Date(1986, 12, 31, 20, 0, 0, 0, time.UTC)
					}
					hour := float64(current.Hour()) + float64(current.Minute())/60
					y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: stage.area}, WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: 31}, ActorBounds: map[string]map[string]bool{"AKIR": {stage.bounds: scenario != "wrong-bounds"}}})
					if err != nil {
						t.Fatal(err)
					}
					declined := scenario == "missing-prerequisite" || scenario == "free-roam" || scenario == "opening-incomplete" || scenario == "wrong-bounds" || scenario == "already-complete" && !isEntry
					if declined {
						if y.RuntimeEvent.Type != "declined" || len(repo.completed) != 0 {
							t.Fatal("unearned event", y, repo.completed)
						}
						return
					}
					advance := func(input scriptruntime.Input) {
						t.Helper()
						y, err = engine.Advance(ctx, 1, 2, 91, input)
						if err != nil {
							t.Fatal(err)
						}
					}
					if isEntry || isRest {
						if y.RuntimeEvent.Type != "options" || len(y.Options) != 2 {
							t.Fatal("missing explicit choice", y)
						}
						if scenario == "cancel" {
							advance(scriptruntime.Cancel())
							if len(repo.completed) != 0 {
								t.Fatal("cancel saved")
							}
							return
						}
						choice := 0
						if scenario == "leave" {
							choice = 1
						}
						advance(scriptruntime.Select(y.Options[choice].ID))
						if scenario == "leave" {
							if len(repo.completed) != 0 {
								t.Fatal("leave saved")
							}
							return
						}
					} else {
						if y.RuntimeEvent.Name != "start_activity" || *y.RuntimeEvent.Arguments[0].Value != "s1.nbik.nozomi-home.scene" || len(repo.completed) != 0 {
							t.Fatal("missing original film or premature arrival", y, repo.completed)
						}
						if scenario == "cancel" {
							advance(scriptruntime.Cancel())
							if len(repo.completed) != 0 {
								t.Fatal("cancelled film saved")
							}
							return
						}
						advance(scriptruntime.Continue())
					}
					want := 4
					if isEntry {
						want = 2
					}
					if isRest {
						want = 3
					}
					if y.RuntimeEvent.Type != "complete" || len(repo.completed) != want {
						t.Fatal("wrong settlement", y, repo.completed)
					}
					seen := map[string]bool{}
					for _, e := range repo.completed {
						key := *e.Arguments[0].Value
						seen[key] = true
						switch e.Name {
						case "set_flag":
							if key != done && (isEntry || isRest || key != "notebook.s1.nozomi-home") {
								t.Fatal("future flag", e)
							}
						case "travel_story":
							want := "s1.home.bedroom-morning"
							if isEntry {
								want = "s1.nozomi.ride-home-start"
							}
							if key != want {
								t.Fatal("wrong arrival", e)
							}
						case "set_story_clock":
							if isEntry {
								t.Fatal("admission advanced time")
							}
							// The engine resolves the reviewed target before settlement;
							// persistence receives an exact ISO time, not a browser time/ID.
							target, err := time.Parse(time.RFC3339, key)
							if err != nil {
								t.Fatal(err)
							}
							if !target.After(current) || target.Hour() != targetHour || target.Minute() != targetMinute {
								t.Fatal("time rewound or wrong target", current, target)
							}
							want := current
							if scenario == "late" || scenario == "exact-target" {
								want = want.AddDate(0, 0, 1)
							}
							if target.Year() != want.Year() || target.YearDay() != want.YearDay() {
								t.Fatal("wrong date/year rollover", current, target)
							}
						default:
							t.Fatal("unexpected reward/outcome", e)
						}
					}
					if !seen[done] {
						t.Fatal("missing independent receipt")
					}
				})
			}
		})
	}
}
