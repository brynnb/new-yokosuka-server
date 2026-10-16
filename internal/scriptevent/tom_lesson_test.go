package scriptevent

import (
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestTomLessonRequiresActualInputAndAnIndependentAcknowledgedDecision(t *testing.T) {
	ctx, compiled, compiler := compileHarborStory(t, "tom-lesson")
	for _, scenario := range []string{"missing-prerequisite", "wrong-hours", "wrong-bounds", "free-roam", "opening-incomplete", "already-complete", "leave", "cancel-offer", "decline", "cancel-demo", "cancel-ready", "wrong-retry", "timeout-retry", "stop", "cancel-ending", "success"} {
		t.Run(scenario, func(t *testing.T) {
			done := "story.s1.tom-lesson.completed"
			mode := store.StoryMode
			if scenario == "free-roam" {
				mode = store.FreeRoamMode
			}
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: store.CharacterScriptState{PlayMode: mode, OpeningCompleted: scenario != "opening-incomplete", Yen: 22836, Flags: map[string]bool{"story.s1.yada-dismissal.completed": scenario != "missing-prerequisite", done: scenario == "already-complete"}}}}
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
			hour := 11.5
			if scenario == "wrong-hours" {
				hour = 11
			}
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "MFSY"}, WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: 31}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.mfsy.tom-lesson": scenario != "wrong-bounds"}}})
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "missing-prerequisite" || scenario == "wrong-hours" || scenario == "wrong-bounds" || scenario == "free-roam" || scenario == "opening-incomplete" || scenario == "already-complete" {
				if y.RuntimeEvent.Type != "declined" || len(repo.completed) != 0 {
					t.Fatal("unearned lesson", y, repo.completed)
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
			unsettled := func() {
				t.Helper()
				if len(repo.completed) != 0 {
					t.Fatal("premature mastery/decision", repo.completed)
				}
			}
			activity := func(part string) {
				t.Helper()
				if y.RuntimeEvent.Name != "start_activity" || *y.RuntimeEvent.Arguments[0].Value != "s1.mfsy.tom-lesson-"+part+".scene" {
					t.Fatal("wrong original branch", part, y)
				}
			}
			sequence := func(name string) {
				t.Helper()
				if y.RuntimeEvent.Name != "play_sequence" || *y.RuntimeEvent.Arguments[0].Value != name {
					t.Fatal("wrong practice ownership", name, y)
				}
			}
			selectOption := func(index int) {
				t.Helper()
				if y.RuntimeEvent.Type != "options" || len(y.Options) != 2 {
					t.Fatal("missing choice", y)
				}
				advance(scriptruntime.Select(y.Options[index].ID))
			}
			if scenario == "leave" {
				selectOption(1)
				unsettled()
				return
			}
			selectOption(0)
			activity("offer")
			unsettled()
			if scenario == "cancel-offer" {
				advance(scriptruntime.Cancel())
				unsettled()
				return
			}
			advance(scriptruntime.Continue())
			declined := scenario == "decline" || scenario == "stop"
			if scenario == "decline" {
				selectOption(1)
				activity("decline")
				advance(scriptruntime.Continue())
			} else {
				selectOption(0)
				activity("accept")
				advance(scriptruntime.Continue())
				activity("demo")
				if scenario == "cancel-demo" {
					advance(scriptruntime.Cancel())
					unsettled()
					return
				}
				advance(scriptruntime.Continue())
				sequence("s1.mfsy.tom-practice.start")
				advance(scriptruntime.Continue())
				if y.Challenge == nil || y.Challenge.Ready {
					t.Fatal("missing challenge readiness", y)
				}
				if scenario == "cancel-ready" {
					advance(scriptruntime.Cancel())
					unsettled()
					return
				}
				token := y.Challenge.Token
				advance(scriptruntime.Input{Type: "challengeReady", ChallengeToken: token})
				if scenario == "wrong-retry" || scenario == "timeout-retry" || scenario == "stop" {
					if scenario == "timeout-retry" {
						now = now.Add(3 * time.Second)
						advance(scriptruntime.Input{Type: "challengePoll", ChallengeToken: token})
					} else {
						advance(scriptruntime.Input{Type: "challengeInput", ChallengeToken: token, Button: "B"})
					}
					sequence("s1.mfsy.tom-practice.finish")
					advance(scriptruntime.Continue())
					unsettled()
					if scenario == "stop" {
						selectOption(1)
						activity("stop")
						advance(scriptruntime.Continue())
					} else {
						selectOption(0)
						sequence("s1.mfsy.tom-practice.start")
						advance(scriptruntime.Continue())
						if y.Challenge.Token == token {
							t.Fatal("retry reused token")
						}
						advance(scriptruntime.Input{Type: "challengeReady", ChallengeToken: y.Challenge.Token})
					}
				}
				if !declined {
					for index, button := range []string{"Up", "Up", "A", "A"} {
						if y.Challenge == nil || y.Challenge.Index != index || y.Challenge.Button != button {
							t.Fatal("wrong winning input", index, y)
						}
						old := y.Challenge.Token
						advance(scriptruntime.Input{Type: "challengeInput", ChallengeToken: old, Button: button})
						unsettled()
						if index == 0 {
							advance(scriptruntime.Input{Type: "challengeInput", ChallengeToken: old, Button: "A"})
							if y.Challenge.Index != 1 {
								t.Fatal("stale input advanced")
							}
						}
					}
					for _, name := range []string{"s1.mfsy.tom-practice.finish", "s1.mfsy.tom-practice-kick.start", "s1.mfsy.tom-practice-kick.finish"} {
						sequence(name)
						advance(scriptruntime.Continue())
						unsettled()
					}
					activity("success")
					if scenario == "cancel-ending" {
						advance(scriptruntime.Cancel())
						unsettled()
						return
					}
					advance(scriptruntime.Continue())
				}
			}
			want := map[string]bool{done: true}
			if declined {
				want["story.s1.tom-lesson.declined"] = true
			} else {
				want["story.s1.tornado-kick.learned"] = true
				want["notebook.s1.tornado-kick"] = true
			}
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != len(want) {
				t.Fatal("wrong independent outcome", y, repo.completed)
			}
			for _, effect := range repo.completed {
				if effect.Name != "set_flag" || !want[*effect.Arguments[0].Value] {
					t.Fatal("future outcome/reward", effect)
				}
			}
		})
	}
}

func TestTomFarewellAllowsDeclinedLessonAndNeverGrantsMastery(t *testing.T) {
	ctx, compiled, compiler := compileHarborStory(t, "tom-farewell")
	for _, scenario := range []string{"missing-decision", "already-complete", "decline", "cancel", "learned", "declined-lesson", "late"} {
		t.Run(scenario, func(t *testing.T) {
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Yen: 22836, Flags: map[string]bool{"story.s1.tom-lesson.completed": scenario != "missing-decision", "story.s1.tom-farewell.completed": scenario == "already-complete", "story.s1.tornado-kick.learned": scenario == "learned", "story.s1.tom-lesson.declined": scenario == "declined-lesson"}}}}
			bridge, err := scriptruntime.NewBridge(compiler)
			if err != nil {
				t.Fatal(err)
			}
			engine, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			hour := 12.0
			if scenario == "late" {
				hour = 23
			}
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "MFSY"}, WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: 31}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.mfsy.tom-farewell": true}}})
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "missing-decision" || scenario == "already-complete" {
				if y.RuntimeEvent.Type != "declined" {
					t.Fatal(y)
				}
				return
			}
			index := 0
			if scenario == "decline" {
				index = 1
			}
			y, err = engine.Advance(ctx, 1, 2, 91, scriptruntime.Select(y.Options[index].ID))
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "decline" {
				if len(repo.completed) != 0 {
					t.Fatal("decline saved")
				}
				return
			}
			if y.RuntimeEvent.Name != "start_activity" || *y.RuntimeEvent.Arguments[0].Value != "s1.mfsy.tom-farewell.scene" || len(repo.completed) != 0 {
				t.Fatal("no original farewell or premature effects", y)
			}
			input := scriptruntime.Continue()
			if scenario == "cancel" {
				input = scriptruntime.Cancel()
			}
			y, err = engine.Advance(ctx, 1, 2, 91, input)
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "cancel" {
				if len(repo.completed) != 0 {
					t.Fatal("cancel saved")
				}
				return
			}
			want := 2
			if hour < 22 {
				want++
			}
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != want {
				t.Fatal(y, repo.completed)
			}
			for _, effect := range repo.completed {
				key := *effect.Arguments[0].Value
				switch effect.Name {
				case "set_flag":
					if key != "story.s1.tom-farewell.completed" && key != "notebook.s1.tom-farewell" {
						t.Fatal("invented mastery/future outcome", effect)
					}
				case "set_story_clock":
					if key != "1986-12-31T22:00:00Z" || hour >= 22 {
						t.Fatal("time rewind", effect)
					}
				default:
					t.Fatal("unexpected reward", effect)
				}
			}
		})
	}
}
