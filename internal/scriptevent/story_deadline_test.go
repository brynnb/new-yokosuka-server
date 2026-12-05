package scriptevent

import (
	"slices"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/dialoguestate"
	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestStoryDeadlineFilms(t *testing.T) {
	for _, spec := range []struct {
		slug  string
		night time.Time
	}{
		{"shenhua-warning", time.Date(1987, 3, 31, 0, 0, 0, 0, time.UTC)},
		{"bad-ending", time.Date(1987, 4, 14, 0, 0, 0, 0, time.UTC)},
	} {
		t.Run(spec.slug, func(t *testing.T) {
			ctx, compiled, compiler := compileHarborStory(t, spec.slug)
			bridge, err := scriptruntime.NewBridge(compiler)
			if err != nil {
				t.Fatal(err)
			}
			isWarning := spec.slug == "shenhua-warning"
			scenarios := []string{"early", "daytime", "outside", "departed", "seen", "free-roam", "decline", "cancel-film", "complete"}
			if isWarning {
				scenarios = append(scenarios, "late", "native-seen")
			} else {
				scenarios = append(scenarios, "cancel-card", "later-april", "out-of-season")
			}
			for _, scenario := range scenarios {
				t.Run(scenario, func(t *testing.T) {
					snapshot := dialoguestate.NewStory()
					if scenario == "native-seen" {
						address, err := dialoguestate.ParseValueAddress("2:181")
						if err != nil {
							t.Fatal(err)
						}
						if err = address.Write(&snapshot, 1); err != nil {
							t.Fatal(err)
						}
					}
					flag := "story.s1." + spec.slug + ".completed"
					state := store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, NativeDialogue: &snapshot,
						Flags: map[string]bool{flag: scenario == "seen", "story.s1.departure.completed": scenario == "departed"}}
					if scenario == "free-roam" {
						state.PlayMode = store.FreeRoamMode
					}
					repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: state}}
					engine, err := New(repo, bridge)
					if err != nil {
						t.Fatal(err)
					}
					date := spec.night
					switch scenario {
					case "later-april":
						date = date.AddDate(0, 0, 8)
					case "out-of-season":
						date = date.AddDate(0, 0, 16)
					case "early":
						date = date.AddDate(0, 0, -1)
					case "late":
						date = date.AddDate(0, 0, 1)
					}
					hour := 21.0
					if scenario == "daytime" {
						hour = 12
					}
					bounds := "s1.jomo." + spec.slug
					y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "JOMO"}, WorldFacts{
						GameDate: &CalendarDate{Year: date.Year(), Month: int(date.Month()), Day: date.Day()}, GameHour: &hour, ActorBounds: map[string]map[string]bool{"AKIR": {bounds: scenario != "outside"}},
					})
					if err != nil {
						t.Fatal(err)
					}
					if y.RuntimeEvent.Type == "declined" {
						switch scenario {
						case "decline", "cancel-film", "cancel-card", "later-april", "complete":
							t.Fatalf("eligible sleep was rejected")
						}
						return
					}
					switch scenario {
					case "decline", "cancel-film", "cancel-card", "later-april", "complete":
					default:
						t.Fatalf("unexpected admission for %s", scenario)
					}
					if len(y.Options) != 2 {
						t.Fatalf("missing sleep choice: %+v", y)
					}
					advance := func(input scriptruntime.Input) {
						t.Helper()
						y, err = engine.Advance(ctx, 1, 2, 91, input)
						if err != nil {
							t.Fatal(err)
						}
					}
					if scenario == "decline" {
						advance(scriptruntime.Select(y.Options[1].ID))
						if len(repo.completed) != 0 {
							t.Fatal("staying awake changed the save")
						}
						return
					}
					advance(scriptruntime.Select(y.Options[0].ID))
					if y.RuntimeEvent.Name != "start_activity" || *y.RuntimeEvent.Arguments[0].Value != bounds+".scene" || len(repo.completed) != 0 {
						t.Fatalf("unexpected presentation: %+v", y)
					}
					if scenario == "cancel-film" {
						advance(scriptruntime.Cancel())
						if len(repo.completed) != 0 {
							t.Fatal("interrupted film settled")
						}
						return
					}
					advance(scriptruntime.Continue())
					if !isWarning {
						if len(y.Options) != 1 || !slices.Contains(y.Options[0].Line.Metadata, "presentation:game-over") || len(repo.completed) != 0 {
							t.Fatalf("missing game-over recovery: %+v", y)
						}
						if scenario == "cancel-card" {
							advance(scriptruntime.Cancel())
							if len(repo.completed) != 0 {
								t.Fatal("cancelled ending settled")
							}
							return
						}
						advance(scriptruntime.Select(y.Options[0].ID))
					}
					if y.RuntimeEvent.Type != "complete" {
						t.Fatalf("unexpected final state: %+v", y)
					}
					got := map[string]string{}
					for _, effect := range repo.completed {
						got[effect.Name] = *effect.Arguments[0].Value
					}
					if got["set_flag"] != flag {
						t.Fatalf("did not record ending: %v", got)
					}
					if isWarning {
						if len(repo.completed) != 4 || got["set_native_value"] != "2:181" || got["set_story_clock"] != "1987-04-01T08:30:00Z" || got["travel_story"] != "s1.home.bedroom-morning" {
							t.Fatalf("incorrect wake: %v", got)
						}
					} else if len(repo.completed) != 1 {
						t.Fatalf("changed the pre-sleep save: %v", got)
					}
				})
			}
		})
	}
}

func TestClosingCreditsRequireSavedDepartureOnShip(t *testing.T) {
	ctx, compiled, compiler := compileHarborStory(t, "closing-credits")
	bridge, err := scriptruntime.NewBridge(compiler)
	if err != nil {
		t.Fatal(err)
	}
	const done = "story.s1.closing-credits.completed"
	for _, scenario := range []string{"dock", "unearned", "free-roam", "seen", "cancel", "finish", "finish-late-save"} {
		t.Run(scenario, func(t *testing.T) {
			state := store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Flags: map[string]bool{
				"story.s1.departure.completed": scenario != "unearned", done: scenario == "seen",
			}}
			world := "s1-voyage"
			if scenario == "dock" {
				world = "mend"
			}
			if scenario == "free-roam" {
				state.PlayMode = store.FreeRoamMode
			}
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", State: state, Program: compiled.Program, Lines: compiled.Lines}}
			engine, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			date := CalendarDate{Year: 1986, Month: 12, Day: 28}
			hour := 10.0
			wantClock := "1987-02-23T10:00:00Z"
			if scenario == "finish-late-save" {
				date = CalendarDate{Year: 1987, Month: 3, Day: 10}
				hour = 14.0
				wantClock = "1987-03-11T10:00:00Z"
			}
			facts := WorldFacts{
				GameDate:    &date,
				GameHour:    &hour,
				ActorBounds: AuthoritativeActorBounds(world, "MEND", "AKIR", .742, 6.278, 31.292, 0),
			}
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "MEND"}, facts)
			if err != nil {
				t.Fatal(err)
			}
			if scenario != "finish" && scenario != "finish-late-save" && scenario != "cancel" {
				if y.RuntimeEvent.Type != "declined" {
					t.Fatalf("unexpected admission: %+v", y)
				}
				return
			}
			if y.RuntimeEvent.Name != "start_activity" || *y.RuntimeEvent.Arguments[0].Value != "s1.voyage.closing-credits.scene" || len(repo.completed) != 0 {
				t.Fatalf("unexpected start: %+v", y)
			}
			if scenario == "cancel" {
				if _, err = engine.Advance(ctx, 1, 2, 91, scriptruntime.Cancel()); err != nil {
					t.Fatal(err)
				}
				if !repo.cancelled || len(repo.completed) != 0 {
					t.Fatal("interrupted credits settled")
				}
				return
			}
			y, err = engine.Advance(ctx, 1, 2, 91, scriptruntime.Continue())
			if err != nil {
				t.Fatal(err)
			}
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 3 {
				t.Fatalf("unexpected credits settlement: %+v", repo.completed)
			}
			got := map[string]string{}
			for _, effect := range repo.completed {
				got[effect.Name] = *effect.Arguments[0].Value
			}
			if got["set_flag"] != done || got["set_story_clock"] != wantClock || got["travel_story"] != "s2.opening.arrival-stage" {
				t.Fatalf("unexpected credits effects: %v (want clock=%s)", got, wantClock)
			}
			if y.State == nil || y.State.Destination == nil || y.State.Destination.WorldID != "s2ar01" {
				t.Fatalf("expected atomic handoff to s2ar01, got state=%+v", y.State)
			}
		})
	}
}
