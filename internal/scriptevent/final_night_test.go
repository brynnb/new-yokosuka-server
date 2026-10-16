package scriptevent

import (
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

// Exercise actual compiled events and the shared practice/QTE boundary. Films
// cannot settle practice, the Right counter, or the still separate70-man battle.
func TestFinalNightStepsRequireIndependentAcknowledgedOutcomes(t *testing.T) {
	for _, stage := range []struct{ slug, area, prerequisite, destination string }{
		{"tom-plane", "MFSY", "tom-farewell", "confrontation-approach"},
		{"final-spar", "MFBT", "tom-plane", "counter-approach"},
		{"final-pipe", "MFBT", "final-spar", "battle-floor"},
	} {
		t.Run(stage.slug, func(t *testing.T) {
			ctx, compiled, compiler := compileHarborStory(t, stage.slug)
			for _, scenario := range []string{"missing-prerequisite", "free-roam", "cancel", "cancel-ending", "retry", "success"} {
				t.Run(scenario, func(t *testing.T) {
					done := "story.s1." + stage.slug + ".completed"
					mode := store.StoryMode
					if scenario == "free-roam" {
						mode = store.FreeRoamMode
					}
					repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines,
						State: store.CharacterScriptState{PlayMode: mode, OpeningCompleted: true, Yen: 22836, Flags: map[string]bool{"story.s1." + stage.prerequisite + ".completed": scenario != "missing-prerequisite"}}}}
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
					hour := 22.0
					bounds := "s1."
					if stage.area == "MFSY" {
						bounds += "mfsy."
					} else {
						bounds += "mfbt."
					}
					bounds += stage.slug
					y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: stage.area}, WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: 31}, ActorBounds: map[string]map[string]bool{"AKIR": {bounds: true}}})
					if err != nil {
						t.Fatal(err)
					}
					if scenario == "missing-prerequisite" || scenario == "free-roam" {
						if y.RuntimeEvent.Type != "declined" || len(repo.completed) != 0 {
							t.Fatal("unearned chapter", y)
						}
						return
					}
					advance := func(in scriptruntime.Input) {
						t.Helper()
						y, err = engine.Advance(ctx, 1, 2, 91, in)
						if err != nil {
							t.Fatal(err)
						}
					}
					pending := func() {
						t.Helper()
						if len(repo.completed) != 0 {
							t.Fatal("premature/future outcome", repo.completed)
						}
					}
					command := func(name, id string) {
						t.Helper()
						if y.RuntimeEvent.Name != name || len(y.RuntimeEvent.Arguments) == 0 || *y.RuntimeEvent.Arguments[0].Value != id {
							t.Fatal("wrong presentation", name, id, y)
						}
						pending()
					}
					ack := func(name, id string) { t.Helper(); command(name, id); advance(scriptruntime.Continue()) }
					choose := func(index int) {
						t.Helper()
						if y.RuntimeEvent.Type != "options" || len(y.Options) != 2 {
							t.Fatal("missing choice", y)
						}
						advance(scriptruntime.Select(y.Options[index].ID))
					}
					choose(0)
					switch stage.slug {
					case "tom-plane":
						command("start_activity", "s1.mfsy.tom-plane.scene")
						if scenario == "cancel" || scenario == "cancel-ending" {
							advance(scriptruntime.Cancel())
							pending()
							return
						}
						advance(scriptruntime.Continue())
					case "final-spar":
						ack("start_activity", "s1.mfbt.final-confrontation.scene")
						if y.Combat == nil || !y.Combat.Practice || len(y.Combat.Actors) != 2 {
							t.Fatal("not original nonlethal spar", y)
						}
						token := y.Combat.Token
						advance(scriptruntime.Continue())
						pending()
						if y.Combat == nil {
							t.Fatal("movie acknowledgement won practice")
						}
						if scenario == "cancel" {
							advance(scriptruntime.Cancel())
							pending()
							return
						}
						advance(scriptruntime.Input{Type: "combatReady", CombatToken: token})
						if scenario == "retry" {
							now = now.Add(4 * time.Second)
							advance(scriptruntime.Continue())
							pending()
							choose(0)
							if y.Combat == nil || y.Combat.Token == token {
								t.Fatal("practice did not get fresh retry")
							}
							token = y.Combat.Token
							advance(scriptruntime.Input{Type: "combatReady", CombatToken: token})
						}
						for seq := int64(1); seq < 350 && y.Combat != nil; seq++ {
							now = now.Add(100 * time.Millisecond)
							advance(scriptruntime.Input{Type: "combatInput", CombatToken: token, Combat: &scriptruntime.CombatIntent{Sequence: seq, Guard: true, Action: "hand"}})
							pending()
						}
						command("play_sequence", "s1.mfbt.mutual-collapse.start")
						if scenario == "cancel-ending" {
							advance(scriptruntime.Cancel())
							pending()
							return
						}
						advance(scriptruntime.Continue())
						ack("play_sequence", "s1.mfbt.mutual-collapse.finish")
					case "final-pipe":
						ack("play_sequence", "s1.mfbt.pipe-ready.start")
						if y.Challenge == nil || y.Challenge.ID != "s1.mfbt.terry-pipe" || y.Challenge.Ready {
							t.Fatal("missing real Right challenge", y)
						}
						token := y.Challenge.Token
						if scenario == "cancel" {
							advance(scriptruntime.Cancel())
							pending()
							return
						}
						advance(scriptruntime.Input{Type: "challengeReady", ChallengeToken: token})
						if y.Challenge.Button != "Right" {
							t.Fatal("ready challenge does not require Right", y.Challenge)
						}
						if scenario == "retry" {
							advance(scriptruntime.Input{Type: "challengeInput", ChallengeToken: token, Button: "Left"})
							ack("play_sequence", "s1.mfbt.pipe-ready.finish")
							choose(0)
							ack("play_sequence", "s1.mfbt.pipe-ready.start")
							if y.Challenge.Token == token {
								t.Fatal("reused QTE token")
							}
							token = y.Challenge.Token
							advance(scriptruntime.Input{Type: "challengeReady", ChallengeToken: token})
							now = now.Add(3 * time.Second)
							advance(scriptruntime.Input{Type: "challengePoll", ChallengeToken: token})
							ack("play_sequence", "s1.mfbt.pipe-ready.finish")
							choose(0)
							ack("play_sequence", "s1.mfbt.pipe-ready.start")
							token = y.Challenge.Token
							advance(scriptruntime.Input{Type: "challengeReady", ChallengeToken: token})
						}
						advance(scriptruntime.Input{Type: "challengeInput", ChallengeToken: token, Button: "Right"})
						ack("play_sequence", "s1.mfbt.pipe-ready.finish")
						ack("play_sequence", "s1.mfbt.pipe-counter.start")
						ack("play_sequence", "s1.mfbt.pipe-counter.finish")
						ack("start_activity", "s1.mfbt.terry-retreat.scene")
						command("start_activity", "s1.mfbt.final-encirclement.scene")
						if scenario == "cancel-ending" {
							advance(scriptruntime.Cancel())
							pending()
							return
						}
						advance(scriptruntime.Continue())
					}
					if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 2 {
						t.Fatal("missing independent outcome", y, repo.completed)
					}
					for _, effect := range repo.completed {
						key := *effect.Arguments[0].Value
						if effect.Name == "set_flag" && key == done {
							continue
						}
						if effect.Name == "travel_story" && key == "s1.final."+stage.destination {
							continue
						}
						t.Fatal("future battle, reward or time change", effect)
					}
				})
			}
		})
	}
}
