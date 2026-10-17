package scriptevent

import (
	"fmt"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestFinalAftermathSavesEachAcknowledgedStepWithoutFutureOutcomes(t *testing.T) {
	for _, stage := range []struct {
		slug, area, prerequisite string
		hours                    []float64
	}{
		{"terry-interrogation", "MFBT", "seventy-man", []float64{22}},
		{"gui-after-battle", "MFBT", "terry-interrogation", []float64{4, 5.35, 22}},
		{"departure-rest", "JOMO", "gui-after-battle", []float64{5.35, 8.5, 12}},
		{"family-departure", "JOMO", "departure-rest", []float64{8.5, 23.5}},
	} {
		t.Run(stage.slug, func(t *testing.T) {
			ctx, compiled, compiler := compileHarborStory(t, stage.slug)
			scenarios := []string{"missing-prerequisite", "free-roam", "not-opened", "wrong-bounds", "completed", "decline", "cancel", "success"}
			if stage.slug != "departure-rest" {
				scenarios = append(scenarios, "cancel-ending")
			}
			if stage.slug == "terry-interrogation" {
				scenarios = append(scenarios, "retry")
			}
			for _, scenario := range scenarios {
				hours := stage.hours[:1]
				if scenario == "success" {
					hours = stage.hours
				}
				for _, hour := range hours {
					t.Run(fmt.Sprintf("%s-%.2fh", scenario, hour), func(t *testing.T) {
						mode := store.StoryMode
						if scenario == "free-roam" {
							mode = store.FreeRoamMode
						}
						done := "story.s1." + stage.slug + ".completed"
						flags := map[string]bool{"story.s1." + stage.prerequisite + ".completed": scenario != "missing-prerequisite"}
						if scenario == "completed" {
							flags[done] = true
						}
						repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines,
							State: store.CharacterScriptState{PlayMode: mode, OpeningCompleted: scenario != "not-opened", Yen: 22836, Flags: flags}}}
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
						area := "mfbt"
						if stage.area == "JOMO" {
							area = "jomo"
						}
						y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: stage.area}, WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: 31}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1." + area + "." + stage.slug: scenario != "wrong-bounds"}}})
						if err != nil {
							t.Fatal(err)
						}
						pending := func() {
							t.Helper()
							if len(repo.completed) != 0 {
								t.Fatal("premature or future outcome", repo.completed)
							}
						}
						advance := func(in scriptruntime.Input) {
							t.Helper()
							y, err = engine.Advance(ctx, 1, 2, 91, in)
							if err != nil {
								t.Fatal(err)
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
						switch scenario {
						case "missing-prerequisite", "free-roam", "not-opened", "wrong-bounds", "completed":
							if y.RuntimeEvent.Type != "declined" {
								t.Fatal("unearned chapter", y)
							}
							pending()
							return
						}
						if scenario == "decline" {
							choose(1)
							pending()
							return
						}
						if scenario == "cancel" {
							advance(scriptruntime.Cancel())
							pending()
							return
						}
						choose(0)
						switch stage.slug {
						case "terry-interrogation":
							ack("start_activity", "s1.mfbt.terry-final-intro.scene")
							ack("play_sequence", "s1.mfbt.terry-finisher-ready.start")
							if y.Challenge == nil || y.Challenge.Ready {
								t.Fatal("missing unready challenge", y.Challenge)
							}
							token := y.Challenge.Token
							advance(scriptruntime.Continue())
							pending()
							if y.Challenge == nil || y.Challenge.Ready {
								t.Fatal("film won/readied the A input")
							}
							advance(scriptruntime.Input{Type: "challengeReady", ChallengeToken: token})
							if !y.Challenge.Ready {
								t.Fatal("client attempt not ready", y.Challenge)
							}
							if scenario == "retry" {
								for _, miss := range []string{"wrong", "expired"} {
									if miss == "wrong" {
										advance(scriptruntime.Input{Type: "challengeResult", ChallengeToken: token, ChallengeOutcome: "failure"})
									} else {
										now = now.Add(3 * time.Second)
										advance(scriptruntime.Input{Type: "challengeResult", ChallengeToken: token, ChallengeOutcome: "failure"})
									}
									ack("play_sequence", "s1.mfbt.terry-finisher-ready.finish")
									ack("play_sequence", "s1.mfbt.terry-finisher-failure.start")
									ack("play_sequence", "s1.mfbt.terry-finisher-failure.finish")
									choose(0)
									ack("play_sequence", "s1.mfbt.terry-finisher-ready.start")
									if y.Challenge.Token == token {
										t.Fatal("retry reused input token")
									}
									next := y.Challenge.Token
									advance(scriptruntime.Input{Type: "challengeReady", ChallengeToken: token})
									if y.Challenge.Ready {
										t.Fatal("stale token readied retry")
									}
									token = next
									advance(scriptruntime.Input{Type: "challengeReady", ChallengeToken: token})
								}
							}
							advance(scriptruntime.Input{Type: "challengeResult", ChallengeToken: token, ChallengeOutcome: "success"})
							ack("play_sequence", "s1.mfbt.terry-finisher-ready.finish")
							ack("play_sequence", "s1.mfbt.terry-finisher-win.start")
							ack("play_sequence", "s1.mfbt.terry-finisher-win.finish")
							ack("start_activity", "s1.mfbt.terry-final-success.scene")
							command("start_activity", "s1.mfbt.terry-interrogation.scene")
							if scenario == "cancel-ending" {
								advance(scriptruntime.Cancel())
								pending()
								return
							}
							advance(scriptruntime.Continue())
						case "gui-after-battle":
							command("start_activity", "s1.mfbt.gui-after-battle.scene")
							if scenario == "cancel-ending" {
								advance(scriptruntime.Cancel())
								pending()
								return
							}
							advance(scriptruntime.Continue())
						case "family-departure":
							command("start_activity", "s1.jomo.family-departure.scene")
							if scenario == "cancel-ending" {
								advance(scriptruntime.Cancel())
								pending()
								return
							}
							advance(scriptruntime.Continue())
						}
						if y.RuntimeEvent.Type != "complete" {
							t.Fatal("missing independent ending", y)
						}
						expected := map[string]string{"set_flag:" + done: ""}
						switch stage.slug {
						case "terry-interrogation":
							expected["set_flag:notebook.s1.lan-di-hong-kong"] = ""
						case "family-departure":
							expected["set_flag:notebook.s1.family-departure"] = ""
							expected["travel_story:s1.harbor.bus-arrival"] = ""
						case "gui-after-battle":
							target := time.Date(1986, 12, 31, 5, 21, 0, 0, time.UTC)
							if hour >= 5.35 {
								target = target.AddDate(0, 0, 1)
							}
							expected["set_story_clock:"+target.Format(time.RFC3339)] = ""
							expected["travel_story:s1.home.bedroom-morning"] = ""
						case "departure-rest":
							target := time.Date(1986, 12, 31, 8, 30, 0, 0, time.UTC)
							if hour >= 8.5 {
								target = target.AddDate(0, 0, 1)
							}
							expected["set_story_clock:"+target.Format(time.RFC3339)] = ""
							expected["travel_story:s1.home.bedroom-morning"] = ""
						}
						if len(repo.completed) != len(expected) {
							t.Fatal("wrong effect count", repo.completed)
						}
						for _, effect := range repo.completed {
							key := effect.Name + ":" + *effect.Arguments[0].Value
							if _, found := expected[key]; !found {
								t.Fatal("unexpected reward, time, item or future result", effect)
							}
						}
					})
				}
			}
		})
	}
}
