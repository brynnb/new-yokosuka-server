package scriptevent

import (
	"strconv"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestNozomiRestAndCallHaveIndependentEarnedOutcomes(t *testing.T) {
	for _, stage := range []string{"rest", "call"} {
		t.Run(stage, func(t *testing.T) {
			slug := "nozomi-night-" + stage
			ctx, compiled, compiler := compileHarborStory(t, slug)
			cases := []string{"success", "cancel", "missing-chen", "missing-workday", "free-roam", "opening-incomplete", "wrong-bounds", "before-hours", "after-hours", "already-complete"}
			if stage == "rest" {
				cases = append(cases, "stay-awake", "call-already-complete")
			} else {
				cases = append(cases, "after-midnight")
			}
			for _, scenario := range cases {
				t.Run(scenario, func(t *testing.T) {
					flags := map[string]bool{"story.s1.chen-warning.completed": scenario != "missing-chen", "story.s1.workday-five.completed": scenario != "missing-workday", "story.s1." + slug + ".completed": scenario == "already-complete"}
					if scenario == "call-already-complete" {
						flags["story.s1.nozomi-night-call.completed"] = true
					}
					mode := store.StoryMode
					if scenario == "free-roam" {
						mode = store.FreeRoamMode
					}
					repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: store.CharacterScriptState{PlayMode: mode, OpeningCompleted: scenario != "opening-incomplete", Yen: 22836, Flags: flags}}}
					bridge, err := scriptruntime.NewBridge(compiler)
					if err != nil {
						t.Fatal(err)
					}
					engine, err := New(repo, bridge)
					if err != nil {
						t.Fatal(err)
					}
					hour := 23.75
					if stage == "rest" {
						hour = 20
					}
					if scenario == "before-hours" {
						hour -= .01
					}
					if scenario == "after-hours" {
						hour = 6
						if stage == "rest" {
							hour = 23.75
						}
					}
					if scenario == "after-midnight" {
						hour = .5
					}
					y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "JOMO"}, WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: 30}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.jomo." + slug: scenario != "wrong-bounds"}}})
					if err != nil {
						t.Fatal(err)
					}
					declined := scenario == "missing-chen" || scenario == "missing-workday" || scenario == "free-roam" || scenario == "opening-incomplete" || scenario == "wrong-bounds" || scenario == "before-hours" || scenario == "after-hours" || scenario == "already-complete" || scenario == "call-already-complete"
					if declined {
						if y.RuntimeEvent.Type != "declined" || len(repo.completed) != 0 {
							t.Fatal("unearned/repeated call or rest", y, repo.completed)
						}
						return
					}
					input := scriptruntime.Continue()
					if stage == "rest" {
						if y.RuntimeEvent.Type != "options" || len(y.Options) != 2 {
							t.Fatal("missing ordinary rest/stay choice", y)
						}
						choice := 0
						if scenario == "stay-awake" {
							choice = 1
						}
						input = scriptruntime.Select(y.Options[choice].ID)
					} else if y.RuntimeEvent.Name != "start_activity" || *y.RuntimeEvent.Arguments[0].Value != "s1.jomo.nozomi-night-call.scene" {
						t.Fatal("missing original call presentation", y)
					}
					if len(repo.completed) != 0 {
						t.Fatal("outcome before acknowledgement", repo.completed)
					}
					if scenario == "cancel" {
						input = scriptruntime.Cancel()
					}
					y, err = engine.Advance(ctx, 1, 2, 91, input)
					if err != nil {
						t.Fatal(err)
					}
					if scenario == "cancel" || scenario == "stay-awake" {
						if len(repo.completed) != 0 {
							t.Fatal("cancel/decline changed the clock or story", repo.completed)
						}
						return
					}
					want := map[string]string{"set_story_clock": "1986-12-30T23:45:00Z", "travel_story": "s1.home.bedroom-morning", "set_flag": "story.s1.nozomi-night-rest.completed"}
					if stage == "call" {
						want = map[string]string{"story.s1.nozomi-night-call.completed": "set_flag", "notebook.s1.nozomi-kidnapped": "set_flag", "story.s1.nozomi-night-call.minute": "set_progress"}
					}
					if y.RuntimeEvent.Type != "complete" || len(repo.completed) != len(want) {
						t.Fatal("wrong settlement", y, repo.completed)
					}
					for _, effect := range repo.completed {
						key := *effect.Arguments[0].Value
						if stage == "rest" {
							if want[effect.Name] != key {
								t.Fatal("rest awarded a call/rescue or changed the wrong date", effect)
							}
							delete(want, effect.Name)
						} else {
							if want[key] != effect.Name {
								t.Fatal("call awarded rescue/reward/time/travel or wrong outcome", effect)
							}
							if effect.Name == "set_progress" {
								stamp := time.Date(1986, 12, 30, 0, 0, 0, 0, time.UTC).Add(time.Duration(hour * float64(time.Hour)))
								if *effect.Arguments[1].Value != strconv.FormatFloat(float64(stamp.Unix()/60), 'g', -1, 64) {
									t.Fatal("wrong authoritative call minute", *effect.Arguments[1].Value, stamp.Unix()/60)
								}
							}
							delete(want, key)
						}
					}
					if len(want) != 0 {
						t.Fatal("missing effects", want)
					}
				})
			}
		})
	}
}
