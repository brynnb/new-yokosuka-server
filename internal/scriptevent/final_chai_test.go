package scriptevent

import (
	"math"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestFinalChaiRequiresRealVictoryAndIndependentQuestioning(t *testing.T) {
	ctx, compiled, compiler := compileHarborStory(t, "final-chai")
	for _, scenario := range []string{"missing-lesson", "free-roam", "not-opened", "wrong-bounds", "completed", "decline", "cancel-intro", "cancel-fight", "defeat", "timeout-retry", "cancel-win", "success"} {
		t.Run(scenario, func(t *testing.T) {
			mode := store.StoryMode
			if scenario == "free-roam" {
				mode = store.FreeRoamMode
			}
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines,
				State: store.CharacterScriptState{PlayMode: mode, OpeningCompleted: scenario != "not-opened", Yen: 22836, Flags: map[string]bool{"story.s1.swallow-flip.completed": scenario != "missing-lesson", "story.s1.final-chai.completed": scenario == "completed"}}}}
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
			hour := 23.5
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "MEND"}, WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1987, Month: 1, Day: 1}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.mend.final-chai": scenario != "wrong-bounds"}}})
			if err != nil {
				t.Fatal(err)
			}
			pending := func() {
				t.Helper()
				if len(repo.completed) != 0 {
					t.Fatal("premature/future outcome", repo.completed)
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
			command := func(name, id string) {
				t.Helper()
				if y.RuntimeEvent.Name != name || len(y.RuntimeEvent.Arguments) == 0 || *y.RuntimeEvent.Arguments[0].Value != id {
					t.Fatal("wrong presentation", name, id, y)
				}
				pending()
			}
			switch scenario {
			case "missing-lesson", "free-roam", "not-opened", "wrong-bounds", "completed":
				if y.RuntimeEvent.Type != "declined" {
					t.Fatal("unearned battle", y)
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
			command("start_activity", "s1.mend.final-chai-intro.scene")
			if scenario == "cancel-intro" {
				advance(scriptruntime.Cancel())
				pending()
				return
			}
			advance(scriptruntime.Continue())
			if y.Combat == nil || y.Combat.Ready {
				t.Fatal("missing combat readiness", y)
			}
			token := y.Combat.Token
			advance(scriptruntime.Continue())
			pending()
			if y.Combat.Ready {
				t.Fatal("continue bypassed battle")
			}
			advance(scriptruntime.Input{Type: "combatReady", CombatToken: token})
			if scenario == "cancel-fight" {
				advance(scriptruntime.Cancel())
				pending()
				return
			}
			if scenario == "timeout-retry" {
				now = now.Add(241 * time.Second)
				advance(scriptruntime.Continue())
				pending()
				choose(0)
				if y.Combat == nil || y.Combat.Token == token || y.Combat.Ready {
					t.Fatal("retry reused battle", y)
				}
				advance(scriptruntime.Input{Type: "combatReady", CombatToken: token})
				if y.Combat.Ready {
					t.Fatal("stale readiness acquired retry")
				}
				advance(scriptruntime.Cancel())
				pending()
				return
			}
			// Real health, AI and hit simulation. No direct outcome or health writes.
			for sequence := int64(1); sequence < 2200 && y.Combat != nil; sequence++ {
				now = now.Add(100 * time.Millisecond)
				intent := &scriptruntime.CombatIntent{Sequence: sequence}
				if scenario != "defeat" {
					intent.Guard = true
					intent.Action = "leg"
					p, e := y.Combat.Actors[0], y.Combat.Actors[1]
					d := math.Hypot(p.X-e.X, p.Z-e.Z)
					if d < .9 {
						intent.MoveX = (p.X - e.X) / math.Max(.01, d)
						intent.MoveZ = (p.Z - e.Z) / math.Max(.01, d)
					}
				}
				advance(scriptruntime.Input{Type: "combatInput", CombatToken: token, Combat: intent})
			}
			pending()
			if scenario == "defeat" {
				if y.RuntimeEvent.Type != "options" {
					t.Fatal("defeat advanced story", y)
				}
				choose(1)
				pending()
				return
			}
			command("start_activity", "s1.mend.final-chai-interrogation.scene")
			if scenario == "cancel-win" {
				advance(scriptruntime.Cancel())
				pending()
				return
			}
			advance(scriptruntime.Continue())
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 3 {
				t.Fatal("wrong independent outcome", y, repo.completed)
			}
			want := map[string]bool{"story.s1.final-chai.completed": true, "notebook.s1.final-chai": true}
			travel := false
			for _, effect := range repo.completed {
				value := *effect.Arguments[0].Value
				if effect.Name == "set_flag" && want[value] {
					continue
				}
				if effect.Name == "travel_story" && value == "s1.departure.chai-waterfront" && !travel {
					travel = true
					continue
				}
				t.Fatal("future reward/counter/letter", effect)
			}
			if !travel {
				t.Fatal("missing acknowledged waterfront arrival")
			}
		})
	}
}

func TestFinalChaiCounterRequiresFourInputsAndAcknowledgedWaterEnding(t *testing.T) {
	ctx, compiled, compiler := compileHarborStory(t, "final-chai-counter")
	for _, scenario := range []string{"missing-victory", "free-roam", "wrong-bounds", "completed", "decline", "cancel-intro", "cancel-ready", "wrong-retry", "expiry-retry", "leave", "cancel-win", "success"} {
		t.Run(scenario, func(t *testing.T) {
			mode := store.StoryMode
			if scenario == "free-roam" {
				mode = store.FreeRoamMode
			}
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines,
				State: store.CharacterScriptState{PlayMode: mode, OpeningCompleted: true, Yen: 22836, Flags: map[string]bool{"story.s1.final-chai.completed": scenario != "missing-victory", "story.s1.final-chai-counter.completed": scenario == "completed"}}}}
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
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "MEND"}, WorldFacts{ActorBounds: map[string]map[string]bool{"AKIR": {"s1.mend.final-chai-counter": scenario != "wrong-bounds"}}})
			if err != nil {
				t.Fatal(err)
			}
			pending := func() {
				t.Helper()
				if len(repo.completed) != 0 {
					t.Fatal("premature/future outcome", repo.completed)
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
				if y.RuntimeEvent.Name != name || len(y.RuntimeEvent.Arguments) == 0 || *y.RuntimeEvent.Arguments[0].Value != id {
					t.Fatal("wrong branch", name, id, y)
				}
				pending()
				advance(scriptruntime.Continue())
			}
			switch scenario {
			case "missing-victory", "free-roam", "wrong-bounds", "completed":
				if y.RuntimeEvent.Type != "declined" {
					t.Fatal("unearned counter", y)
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
			if scenario == "cancel-intro" {
				advance(scriptruntime.Cancel())
				pending()
				return
			}
			ack("start_activity", "s1.mend.chai-counter-ready.scene")
			start := func() {
				t.Helper()
				ack("play_sequence", "s1.mend.chai-counter-ready.start")
				if y.Challenge == nil || y.Challenge.Ready {
					t.Fatal("missing readiness", y)
				}
				advance(scriptruntime.Continue())
				pending()
				if y.Challenge.Ready {
					t.Fatal("continue bypassed counter")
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
			if scenario == "wrong-retry" || scenario == "expiry-retry" || scenario == "leave" {
				if scenario == "expiry-retry" {
					now = now.Add(3 * time.Second)
					advance(scriptruntime.Input{Type: "challengePoll", ChallengeToken: token})
				} else {
					advance(scriptruntime.Input{Type: "challengeInput", ChallengeToken: token, Button: "Left"})
				}
				ack("play_sequence", "s1.mend.chai-counter-ready.finish")
				if scenario == "leave" {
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
			for index, button := range []string{"Down", "A", "A", "B"} {
				if y.Challenge == nil || y.Challenge.Index != index || y.Challenge.Button != button {
					t.Fatal("wrong winning order", y)
				}
				old := y.Challenge.Token
				advance(scriptruntime.Input{Type: "challengeInput", ChallengeToken: old, Button: button})
				pending()
				if index == 1 {
					advance(scriptruntime.Input{Type: "challengeInput", ChallengeToken: old, Button: "A"})
					if y.Challenge.Index != 2 {
						t.Fatal("stale repeated A advanced")
					}
				}
			}
			ack("play_sequence", "s1.mend.chai-counter-ready.finish")
			if scenario == "cancel-win" {
				advance(scriptruntime.Cancel())
				pending()
				return
			}
			ack("start_activity", "s1.mend.chai-counter-win.scene")
			want := map[string]bool{"story.s1.final-chai-counter.completed": true, "notebook.s1.chai-last-attack": true}
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 2 {
				t.Fatal("wrong separate counter outcome", y, repo.completed)
			}
			for _, effect := range repo.completed {
				if effect.Name != "set_flag" || !want[*effect.Arguments[0].Value] {
					t.Fatal("future letter/departure/reward", effect)
				}
			}
		})
	}
}
