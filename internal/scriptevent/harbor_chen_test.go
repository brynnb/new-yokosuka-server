package scriptevent

import (
	"strconv"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestPostLetterChenTravelAndMeetingSettleIndependently(t *testing.T) {
	for _, stage := range []string{"visit", "meeting"} {
		t.Run(stage, func(t *testing.T) {
			slug, area, bounds := "chen-warning", "MS08", "s1.ms08.chen-warning"
			scenarios := []string{"missing-letter", "free-roam", "opening-incomplete", "wrong-bounds", "already-complete", "cancel", "success"}
			if stage == "visit" {
				slug, area, bounds = "chen-warning-visit", "MFSY", "s1.mfsy.chen-warning-visit"
				scenarios = append(scenarios, "leave", "before-evening", "repeat-visit", "after-meeting")
			}
			ctx, compiled, compiler := compileHarborStory(t, slug)
			for _, scenario := range scenarios {
				t.Run(scenario, func(t *testing.T) {
					flags := map[string]bool{"story.s1.warning-letter.completed": scenario != "missing-letter", "story.s1." + slug + ".completed": scenario == "already-complete" || scenario == "repeat-visit"}
					if scenario == "after-meeting" {
						flags["story.s1.chen-warning.completed"] = true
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
					hour := 17.0
					if scenario == "before-evening" {
						hour = 16.99
					}
					y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: area}, WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: 30}, ActorBounds: map[string]map[string]bool{"AKIR": {bounds: scenario != "wrong-bounds"}}})
					if err != nil {
						t.Fatal(err)
					}
					declined := scenario == "missing-letter" || scenario == "free-roam" || scenario == "opening-incomplete" || scenario == "wrong-bounds" || scenario == "before-evening" || scenario == "after-meeting" || stage == "meeting" && scenario == "already-complete"
					if declined {
						if y.RuntimeEvent.Type != "declined" || len(repo.completed) != 0 {
							t.Fatal("unearned/repeated Chen outcome", y, repo.completed)
						}
						return
					}
					input := scriptruntime.Continue()
					if stage == "visit" {
						if y.RuntimeEvent.Type != "options" || len(y.Options) != 2 {
							t.Fatal("missing explicit visit/leave choice", y)
						}
						choice := 0
						if scenario == "leave" {
							choice = 1
						}
						input = scriptruntime.Select(y.Options[choice].ID)
					} else if y.RuntimeEvent.Name != "start_activity" || *y.RuntimeEvent.Arguments[0].Value != "s1.ms08.chen-warning.scene" {
						t.Fatal("missing original Chen film", y)
					}
					if len(repo.completed) != 0 {
						t.Fatal("effects before acknowledgement", repo.completed)
					}
					if scenario == "cancel" {
						input = scriptruntime.Cancel()
					}
					y, err = engine.Advance(ctx, 1, 2, 91, input)
					if err != nil {
						t.Fatal(err)
					}
					if scenario == "cancel" || scenario == "leave" {
						if len(repo.completed) != 0 {
							t.Fatal("cancelled/declined visit completed story", repo.completed)
						}
						return
					}
					want := map[string]string{"travel_story": "s1.harbor.old-eight-interior", "set_flag": "story.s1.chen-warning-visit.completed"}
					if stage == "meeting" {
						want = map[string]string{"story.s1.chen-warning.completed": "set_flag", "notebook.s1.chen-warning": "set_flag", "story.s1.workday-five.completed": "set_flag", "story.s1.workday-five.finished": "set_progress"}
					}
					if y.RuntimeEvent.Type != "complete" || len(repo.completed) != len(want) {
						t.Fatal("wrong Chen settlement", y, repo.completed)
					}
					for _, effect := range repo.completed {
						key := *effect.Arguments[0].Value
						if stage == "visit" {
							if want[effect.Name] != key {
								t.Fatal("travel completed meeting or awarded a reward", effect)
							}
							delete(want, effect.Name)
						} else {
							if want[key] != effect.Name {
								t.Fatal("film awarded wages/calendar/items or omitted a milestone", effect)
							}
							if effect.Name == "set_progress" && *effect.Arguments[1].Value != strconv.FormatInt(time.Date(1986, 12, 30, 0, 0, 0, 0, time.UTC).Unix()/86400, 10) {
								t.Fatal("wrong personal finish date", effect, time.Date(1986, 12, 30, 0, 0, 0, 0, time.UTC).Unix()/86400)
							}
							delete(want, key)
						}
					}
					if len(want) != 0 {
						t.Fatal("missing Chen effects", want)
					}
				})
			}
		})
	}
}
