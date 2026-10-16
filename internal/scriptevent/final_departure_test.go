package scriptevent

import (
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestSwallowFlipRequiresActualPunchInputAndAcknowledgedExit(t *testing.T) {
	ctx, compiled, compiler := compileHarborStory(t, "swallow-flip")
	for _, scenario := range []string{"missing-arrival", "free-roam", "not-opened", "wrong-bounds", "completed", "decline", "cancel-intro", "cancel-demo", "cancel-ready", "wrong-retry", "expired-retry", "stop", "cancel-flip", "cancel-praise", "cancel-exit", "practice-again", "success"} {
		t.Run(scenario, func(t *testing.T) {
			mode := store.StoryMode
			if scenario == "free-roam" {
				mode = store.FreeRoamMode
			}
			done := "story.s1.swallow-flip.completed"
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines,
				State: store.CharacterScriptState{PlayMode: mode, OpeningCompleted: scenario != "not-opened", Yen: 22836, Flags: map[string]bool{"story.s1.departure-harbor.completed": scenario != "missing-arrival", done: scenario == "completed"}}}}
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
			hour := 23.5 // No missed-morning or late-date lockout.
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "MEND"}, WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1987, Month: 1, Day: 1}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.mend.swallow-flip": scenario != "wrong-bounds"}}})
			if err != nil {
				t.Fatal(err)
			}
			pending := func() {
				t.Helper()
				if len(repo.completed) != 0 {
					t.Fatal("premature mastery/future outcome", repo.completed)
				}
			}
			advance := func(in scriptruntime.Input) {
				t.Helper()
				y, err = engine.Advance(ctx, 1, 2, 91, in)
				if err != nil {
					t.Fatal(err)
				}
			}
			choose := func(index int) {
				t.Helper()
				if y.RuntimeEvent.Type != "options" || len(y.Options) != 2 {
					t.Fatal("missing choice", y)
				}
				advance(scriptruntime.Select(y.Options[index].ID))
			}
			ack := func(name, id string) {
				t.Helper()
				if y.RuntimeEvent.Name != name || *y.RuntimeEvent.Arguments[0].Value != id {
					t.Fatal("wrong branch", name, id, y)
				}
				pending()
				advance(scriptruntime.Continue())
			}
			activity := func(part string) bool {
				t.Helper()
				if scenario == "cancel-"+part {
					advance(scriptruntime.Cancel())
					pending()
					return false
				}
				ack("start_activity", "s1.mend.swallow-"+part+".scene")
				return true
			}
			switch scenario {
			case "missing-arrival", "free-roam", "not-opened", "wrong-bounds", "completed":
				if y.RuntimeEvent.Type != "declined" {
					t.Fatal("unearned admission", y)
				}
				pending()
				return
			}
			if scenario == "decline" {
				choose(1)
				pending()
				return
			}
			choose(0)
			if !activity("intro") || !activity("demo") {
				return
			}
			start := func() {
				t.Helper()
				ack("play_sequence", "s1.mend.swallow-ready.start")
				if y.Challenge == nil || y.Challenge.Ready {
					t.Fatal("missing readiness", y)
				}
				advance(scriptruntime.Continue())
				pending()
				if y.Challenge.Ready {
					t.Fatal("continue bypassed input")
				}
			}
			start()
			if scenario == "cancel-ready" {
				advance(scriptruntime.Cancel())
				pending()
				return
			}
			token := y.Challenge.Token
			advance(scriptruntime.Input{Type: "challengeReady", ChallengeToken: token})
			if scenario == "wrong-retry" || scenario == "expired-retry" || scenario == "stop" {
				if scenario == "expired-retry" {
					now = now.Add(3 * time.Second)
					advance(scriptruntime.Input{Type: "challengePoll", ChallengeToken: token})
				} else {
					advance(scriptruntime.Input{Type: "challengeInput", ChallengeToken: token, Button: "B"})
				}
				ack("play_sequence", "s1.mend.swallow-ready.finish")
				if scenario == "stop" {
					choose(1)
					pending()
					return
				}
				choose(0)
				start()
				if y.Challenge.Token == token {
					t.Fatal("retry reused token")
				}
				advance(scriptruntime.Input{Type: "challengeReady", ChallengeToken: y.Challenge.Token})
			}
			win := func() {
				t.Helper()
				for i, button := range []string{"Down", "X", "A"} {
					if y.Challenge == nil || y.Challenge.Index != i || y.Challenge.Button != button {
						t.Fatal("incorrect winning order", y)
					}
					old := y.Challenge.Token
					advance(scriptruntime.Input{Type: "challengeInput", ChallengeToken: old, Button: button})
					pending()
					if i == 0 {
						advance(scriptruntime.Input{Type: "challengeInput", ChallengeToken: old, Button: "X"})
						if y.Challenge.Index != 1 {
							t.Fatal("stale input advanced")
						}
					}
				}
				ack("play_sequence", "s1.mend.swallow-ready.finish")
			}
			win()
			if !activity("flip") || !activity("praise") {
				return
			}
			if scenario == "practice-again" {
				choose(0)
				start()
				advance(scriptruntime.Input{Type: "challengeReady", ChallengeToken: y.Challenge.Token})
				win()
				if !activity("flip") || !activity("praise") {
					return
				}
			}
			choose(1)
			if !activity("exit") {
				return
			}
			want := map[string]bool{done: true, "story.s1.swallow-flip.learned": true, "notebook.s1.swallow-flip": true}
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != len(want) {
				t.Fatal("missing independent outcome", y, repo.completed)
			}
			for _, effect := range repo.completed {
				if effect.Name != "set_flag" || !want[*effect.Arguments[0].Value] {
					t.Fatal("future outcome/reward/time change", effect)
				}
			}
		})
	}
}

func TestDepartureHarborTransferNeverGrantsLessonOrFinale(t *testing.T) {
	ctx, compiled, compiler := compileHarborStory(t, "departure-harbor")
	for _, scenario := range []string{"missing-farewell", "decline", "cancel", "success"} {
		t.Run(scenario, func(t *testing.T) {
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Flags: map[string]bool{"story.s1.family-departure.completed": scenario != "missing-farewell"}}}}
			bridge, err := scriptruntime.NewBridge(compiler)
			if err != nil {
				t.Fatal(err)
			}
			engine, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "MFSY"}, WorldFacts{ActorBounds: map[string]map[string]bool{"AKIR": {"s1.mfsy.departure-harbor": true}}})
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "missing-farewell" {
				if y.RuntimeEvent.Type != "declined" {
					t.Fatal(y)
				}
			} else {
				in := scriptruntime.Cancel()
				if scenario == "decline" {
					in = scriptruntime.Select(y.Options[1].ID)
				}
				if scenario == "success" {
					in = scriptruntime.Select(y.Options[0].ID)
				}
				y, err = engine.Advance(ctx, 1, 2, 91, in)
				if err != nil {
					t.Fatal(err)
				}
			}
			if scenario != "success" {
				if len(repo.completed) != 0 {
					t.Fatal(repo.completed)
				}
				return
			}
			want := map[string]string{"set_flag": "story.s1.departure-harbor.completed", "travel_story": "s1.departure.chen-approach"}
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 2 {
				t.Fatal(y, repo.completed)
			}
			for _, effect := range repo.completed {
				if want[effect.Name] != *effect.Arguments[0].Value {
					t.Fatal("unearned outcome", effect)
				}
			}
		})
	}
}
