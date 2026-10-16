package scriptevent

import (
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestFinalMorningKeepsConsequentialOutcomesIndependent(t *testing.T) {
	for _, stage := range []struct{ slug, area, bounds, prerequisite, notebook, destination string }{
		{"final-meditation", "JHD0", "s1.jhd0.final-meditation", "story.s1.final-morning.completed", "", "s1.final.tom-invitation"},
		{"tom-lunch-invitation", "MFSY", "s1.mfsy.tom-lunch-invitation", "story.s1.final-meditation.completed", "notebook.s1.tom-lunch-promise", "s1.final.alpha-entrance"},
		{"yada-dismissal", "MFSY", "s1.mfsy.yada-dismissal", "story.s1.tom-lunch-invitation.completed", "notebook.s1.yada-dismissal", ""},
	} {
		t.Run(stage.slug, func(t *testing.T) {
			ctx, compiled, compiler := compileHarborStory(t, stage.slug)
			for _, scenario := range []string{"missing-prerequisite", "free-roam", "opening-incomplete", "wrong-bounds", "already-complete", "leave", "cancel-choice", "cancel-film", "success", "exact-time", "late"} {
				t.Run(scenario, func(t *testing.T) {
					done := "story.s1." + stage.slug + ".completed"
					flags := map[string]bool{stage.prerequisite: scenario != "missing-prerequisite", done: scenario == "already-complete"}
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
					hour := 7.5
					if scenario == "exact-time" {
						hour = 10.25
					}
					if scenario == "late" {
						hour = 20
					}
					y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: stage.area}, WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: 31}, ActorBounds: map[string]map[string]bool{"AKIR": {stage.bounds: scenario != "wrong-bounds"}}})
					if err != nil {
						t.Fatal(err)
					}
					if scenario == "missing-prerequisite" || scenario == "free-roam" || scenario == "opening-incomplete" || scenario == "wrong-bounds" || scenario == "already-complete" {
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
					if y.RuntimeEvent.Type != "options" || len(y.Options) != 2 {
						t.Fatal("missing confirmation", y)
					}
					if scenario == "cancel-choice" {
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
					activity := "s1." + map[string]string{"JHD0": "jhd0", "MFSY": "mfsy"}[stage.area] + "." + stage.slug + ".scene"
					if y.RuntimeEvent.Name != "start_activity" || *y.RuntimeEvent.Arguments[0].Value != activity || len(repo.completed) != 0 {
						t.Fatal("missing original film or premature progress", y, repo.completed)
					}
					if scenario == "cancel-film" {
						advance(scriptruntime.Cancel())
						if len(repo.completed) != 0 {
							t.Fatal("cancelled film saved")
						}
						return
					}
					advance(scriptruntime.Continue())
					want := 1
					if stage.notebook != "" {
						want++
					}
					if stage.destination != "" {
						want++
					}
					clock := stage.slug == "final-meditation" && hour < 10.25
					if clock {
						want++
					}
					if y.RuntimeEvent.Type != "complete" || len(repo.completed) != want {
						t.Fatal("wrong settlement", y, repo.completed)
					}
					seen := map[string]bool{}
					for _, effect := range repo.completed {
						key := *effect.Arguments[0].Value
						seen[effect.Name+":"+key] = true
						switch effect.Name {
						case "set_flag":
							if key != done && key != stage.notebook {
								t.Fatal("future outcome", effect)
							}
						case "travel_story":
							if key != stage.destination {
								t.Fatal("wrong arrival", effect)
							}
						case "set_story_clock":
							target, err := time.Parse(time.RFC3339, key)
							if err != nil || !clock || target != time.Date(1986, 12, 31, 10, 15, 0, 0, time.UTC) {
								t.Fatal("clock rewound/jumped day or unrelated event changed time", effect, err)
							}
						default:
							t.Fatal("unexpected reward/outcome", effect)
						}
					}
					if !seen["set_flag:"+done] || stage.notebook != "" && !seen["set_flag:"+stage.notebook] || stage.destination != "" && !seen["travel_story:"+stage.destination] {
						t.Fatal("missing own outcome", repo.completed)
					}
				})
			}
		})
	}
}
