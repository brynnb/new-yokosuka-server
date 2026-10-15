package scriptevent

import (
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestBikerChaseRequiresTwelveInputsAndAtomicArrival(t *testing.T) {
	ctx, compiled, compiler := compileHarborStory(t, "biker-chase")
	for _, scenario := range []string{"missing-payday", "early", "wrong-bounds", "free-roam", "complete", "leave", "cancel-running", "cancel-finish", "wrong-last", "timeout-last", "success"} {
		t.Run(scenario, func(t *testing.T) {
			state := store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Yen: 17436,
				Flags: map[string]bool{"story.s1.workday-three-payday.completed": scenario != "missing-payday", "story.s1.biker-chase.completed": scenario == "complete"}}
			if scenario == "free-roam" {
				state.PlayMode = store.FreeRoamMode
			}
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: state}}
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
			hour := 19.0
			if scenario == "early" {
				hour = 18.99
			}
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "MFSY"}, WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: 28}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.mfsy.biker-chase": scenario != "wrong-bounds"}}})
			if err != nil {
				t.Fatal(err)
			}
			advance := func(input scriptruntime.Input) {
				t.Helper()
				y, err = engine.Advance(ctx, 1, 2, 91, input)
				if err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "missing-payday" || scenario == "early" || scenario == "wrong-bounds" || scenario == "free-roam" || scenario == "complete" {
				if y.RuntimeEvent.Type != "declined" || len(repo.completed) > 0 {
					t.Fatal("ineligible chase started", y)
				}
				return
			}
			advance(scriptruntime.Continue())
			if y.RuntimeEvent.Type != "options" {
				t.Fatal("missing chase/leave choice", y)
			}
			if scenario == "leave" {
				advance(scriptruntime.Select(y.Options[1].ID))
				if len(repo.completed) > 0 {
					t.Fatal("decline settled chase")
				}
				return
			}
			advance(scriptruntime.Select(y.Options[0].ID))
			buttons := []string{"Left", "Right", "A", "Left", "Left", "A", "Right", "Right", "Right", "Left", "Left", "Right"}
			var old string
			for i, button := range buttons {
				if y.RuntimeEvent.Name != "play_sequence" {
					t.Fatal("missing moving chase beat", i, y)
				}
				if scenario == "cancel-running" {
					advance(scriptruntime.Cancel())
					if len(repo.completed) > 0 {
						t.Fatal("cancelled movement settled")
					}
					return
				}
				advance(scriptruntime.Continue())
				if y.Challenge == nil || y.Challenge.Ready {
					t.Fatal("scene won without input", y)
				}
				token := y.Challenge.Token
				now = now.Add(time.Minute)
				advance(scriptruntime.Continue())
				if y.Challenge == nil || y.Challenge.Ready {
					t.Fatal("download/continue consumed input", y)
				}
				if old != "" {
					advance(scriptruntime.Input{Type: "challengeReady", ChallengeToken: old})
					if y.Challenge.Ready {
						t.Fatal("stale token acquired next beat")
					}
				}
				advance(scriptruntime.Input{Type: "challengeReady", ChallengeToken: token})
				if y.Challenge.Button != button {
					t.Fatal("wrong walkthrough button", i, y.Challenge)
				}
				if i == 11 && (scenario == "wrong-last" || scenario == "timeout-last") {
					if scenario == "wrong-last" {
						advance(scriptruntime.Input{Type: "challengeInput", ChallengeToken: token, Button: "Down"})
					} else {
						now = now.Add(3 * time.Second)
						advance(scriptruntime.Input{Type: "challengePoll", ChallengeToken: token})
					}
					advance(scriptruntime.Continue())
					advance(scriptruntime.Continue())
					if y.RuntimeEvent.Type != "options" || len(repo.completed) > 0 {
						t.Fatal("eleven inputs incorrectly settled chase", y)
					}
					advance(scriptruntime.Select(y.Options[0].ID))
					advance(scriptruntime.Continue())
					if y.Challenge == nil || y.Challenge.Token == token || y.Challenge.Ready {
						t.Fatal("retry did not start a fresh first beat", y)
					}
					advance(scriptruntime.Input{Type: "challengeInput", ChallengeToken: token, Button: "Left"})
					if y.Challenge.Ready {
						t.Fatal("old input answered retry")
					}
					advance(scriptruntime.Cancel())
					return
				}
				advance(scriptruntime.Input{Type: "challengeInput", ChallengeToken: token, Button: button})
				old = token
				if len(repo.completed) > 0 {
					t.Fatal("chase settled before final presentation cleanup")
				}
			}
			if scenario == "cancel-finish" {
				advance(scriptruntime.Cancel())
				if len(repo.completed) > 0 {
					t.Fatal("cancelled finish saved arrival")
				}
				return
			}
			advance(scriptruntime.Continue())
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 2 {
				t.Fatal("missing atomic chase/arrival", y, repo.completed)
			}
			for _, effect := range repo.completed {
				if effect.Name == "set_flag" && *effect.Arguments[0].Value == "story.s1.biker-chase.completed" {
					continue
				}
				if effect.Name == "travel_story" && *effect.Arguments[0].Value == "s1.work.biker-alley" {
					continue
				}
				t.Fatal("chase granted a future clue or reward", effect)
			}
		})
	}
}

func TestCharlieNeedsBothActualVictoriesBeforeOriginalInterrogation(t *testing.T) {
	ctx, compiled, compiler := compileHarborStory(t, "charlie-harbor")
	for _, scenario := range []string{"missing-chase", "free-roam", "already-complete", "leave", "first-timeout", "second-timeout", "defeat", "cancel-ending", "success"} {
		t.Run(scenario, func(t *testing.T) {
			state := store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Yen: 17436, Flags: map[string]bool{"story.s1.biker-chase.completed": scenario != "missing-chase", "story.s1.charlie-harbor.completed": scenario == "already-complete"}, Progress: map[string]float64{}}
			if scenario == "free-roam" {
				state.PlayMode = store.FreeRoamMode
			}
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: state}}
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
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "MFSY"}, WorldFacts{GameDate: &CalendarDate{Year: 1986, Month: 12, Day: 28}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.mfsy.charlie-harbor": true}}})
			if err != nil {
				t.Fatal(err)
			}
			advance := func(input scriptruntime.Input) {
				t.Helper()
				y, err = engine.Advance(ctx, 1, 2, 91, input)
				if err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "missing-chase" || scenario == "free-roam" || scenario == "already-complete" {
				if y.RuntimeEvent.Type != "declined" {
					t.Fatal("ineligible fight started", y)
				}
				return
			}
			advance(scriptruntime.Continue())
			if y.RuntimeEvent.Type != "options" {
				t.Fatal("missing fight/leave choice", y)
			}
			if scenario == "leave" {
				advance(scriptruntime.Select(y.Options[1].ID))
				if len(repo.completed) > 0 {
					t.Fatal("decline granted clue")
				}
				return
			}
			advance(scriptruntime.Select(y.Options[0].ID))
			for wave, count := range []int{6, 2} {
				if y.Combat == nil || len(y.Combat.Actors) != count || y.Combat.Ready {
					t.Fatal("wrong fight or film-completion victory", wave, y)
				}
				token := y.Combat.Token
				advance(scriptruntime.Input{Type: "combatReady", CombatToken: token})
				if (wave == 0 && scenario == "first-timeout") || (wave == 1 && scenario == "second-timeout") {
					now = now.Add(4 * time.Second)
					advance(scriptruntime.Continue())
				} else {
					for seq := int64(1); seq < 1700 && y.Combat != nil; seq++ {
						now = now.Add(100 * time.Millisecond)
						intent := &scriptruntime.CombatIntent{Sequence: seq}
						if scenario != "defeat" {
							intent.Guard = true
							intent.Action = "hand"
						}
						advance(scriptruntime.Input{Type: "combatInput", CombatToken: token, Combat: intent})
					}
				}
				if len(repo.completed) > 0 {
					t.Fatal("fight implicitly granted clue")
				}
				if scenario == "first-timeout" || (wave == 1 && scenario == "second-timeout") || scenario == "defeat" {
					if y.RuntimeEvent.Type != "options" {
						t.Fatal("failed fight missing retry", y)
					}
					advance(scriptruntime.Select(y.Options[0].ID))
					if y.Combat == nil || y.Combat.Token == token || len(y.Combat.Actors) != count {
						t.Fatal("retry skipped/reused fight", y)
					}
					advance(scriptruntime.Cancel())
					if len(repo.completed) > 0 {
						t.Fatal("cancelled retry settled")
					}
					return
				}
				if wave == 0 {
					if y.RuntimeEvent.Type != "line" {
						t.Fatal("first win skipped Charlie", y)
					}
					advance(scriptruntime.Continue())
				}
			}
			if y.RuntimeEvent.Name != "start_activity" || *y.RuntimeEvent.Arguments[0].Value != "s1.mfsy.charlie-harbor-interrogation.scene" {
				t.Fatal("wins did not reach original film", y)
			}
			if scenario == "cancel-ending" {
				advance(scriptruntime.Cancel())
				if len(repo.completed) > 0 {
					t.Fatal("cancelled film settled")
				}
				return
			}
			advance(scriptruntime.Continue())
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 4 {
				t.Fatal("missing acknowledged clue/day", y, repo.completed)
			}
			flags := map[string]bool{}
			for _, effect := range repo.completed {
				switch effect.Name {
				case "set_flag":
					flags[*effect.Arguments[0].Value] = true
				case "set_progress":
					if *effect.Arguments[0].Value != "story.s1.workday-three.finished" || *effect.Arguments[1].Value != "6205" {
						t.Fatal(effect)
					}
				default:
					t.Fatal("unexpected reward", effect)
				}
			}
			if !flags["story.s1.charlie-harbor.completed"] || !flags["story.s1.workday-three.completed"] || !flags["notebook.s1.lan-di-harbor"] {
				t.Fatal("missing final outcomes", flags)
			}
		})
	}
}
