package scriptevent

import (
	"math"
	"strconv"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestNozomiRideYarnSettlesOnlyRealDrivingSuccess(t *testing.T) {
	ctx, compiled, compiler := compileHarborStory(t, "nozomi-ride")
	for _, scenario := range []string{"success", "timeout-retry", "interrupted-retry", "cancel", "return", "missing-bike", "wrong-bounds", "free-roam", "already-complete"} {
		t.Run(scenario, func(t *testing.T) {
			mode := store.StoryMode
			if scenario == "free-roam" {
				mode = store.FreeRoamMode
			}
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: store.CharacterScriptState{PlayMode: mode, OpeningCompleted: true, Yen: 22836, Flags: map[string]bool{"story.s1.nozomi-motorcycle.completed": scenario != "missing-bike", "story.s1.nozomi-ride.completed": scenario == "already-complete"}}}}
			bridge, err := scriptruntime.NewBridge(compiler)
			if err != nil {
				t.Fatal(err)
			}
			engine, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			now := time.Now()
			engine.now = func() time.Time { return now }
			hour := .25
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "NBIK"}, WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: 31}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.nbik.nozomi-ride": scenario != "wrong-bounds"}}})
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "missing-bike" || scenario == "wrong-bounds" || scenario == "free-roam" || scenario == "already-complete" {
				if y.RuntimeEvent.Type != "declined" || len(repo.completed) != 0 {
					t.Fatal("unearned ride allowed", y, repo.completed)
				}
				return
			}
			if y.RuntimeEvent.Type != "options" || len(y.Options) != 2 {
				t.Fatal("missing start/return choice", y)
			}
			choice := 0
			if scenario == "return" {
				choice = 1
			}
			y, err = engine.Advance(ctx, 1, 2, 91, scriptruntime.Select(y.Options[choice].ID))
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "return" {
				if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 1 || repo.completed[0].Name != "travel_story" || *repo.completed[0].Arguments[0].Value != "s1.nozomi.naoyuki-return" {
					t.Fatal("return awarded ride/rescue", y, repo.completed)
				}
				return
			}
			if y.Challenge == nil || y.Challenge.Driving == nil {
				t.Fatal("missing actual driving prompt", y)
			}
			advance := func(input scriptruntime.Input) {
				t.Helper()
				var e error
				y, e = engine.Advance(ctx, 1, 2, 91, input)
				if e != nil {
					t.Fatal(e)
				}
			}
			if scenario == "cancel" {
				advance(scriptruntime.Cancel())
				if len(repo.completed) != 0 {
					t.Fatal("cancel saved outcome", repo.completed)
				}
				return
			}
			token := y.Challenge.Token
			advance(scriptruntime.Input{Type: "challengeReady", ChallengeToken: token})
			if scenario == "timeout-retry" || scenario == "interrupted-retry" {
				gap := 121 * time.Second
				if scenario == "interrupted-retry" {
					gap = 4 * time.Second
				}
				now = now.Add(gap)
				advance(scriptruntime.Input{Type: "challengePoll", ChallengeToken: token})
				if y.RuntimeEvent.Type != "options" || len(repo.completed) != 0 {
					t.Fatal("failed ride saved success or cannot retry", y, repo.completed)
				}
				advance(scriptruntime.Select(y.Options[0].ID))
				if y.Challenge == nil || y.Challenge.Token == token || y.Challenge.Ready || y.Challenge.Driving.Checkpoint != 0 {
					t.Fatal("retry inherited deadline/gates/token", y)
				}
				old := token
				token = y.Challenge.Token
				advance(scriptruntime.Input{Type: "challengeMove", ChallengeToken: old, Driving: &scriptruntime.DrivingIntent{Sequence: 1, Throttle: 1}})
				if y.Challenge.Ready || y.Challenge.Driving.Sequence != 0 {
					t.Fatal("old input acquired retry", y)
				}
				advance(scriptruntime.Input{Type: "challengeReady", ChallengeToken: token})
			}
			road, e := newDriving("s1.nbik.nozomi-ride")
			if e != nil {
				t.Fatal(e)
			}
			target := 1
			for sequence := int64(1); sequence <= 2400 && y.Challenge != nil; sequence++ {
				v := y.Challenge.Driving
				p := v.Actor
				for target < len(road.definition.Centerline)-1 && math.Hypot(road.definition.Centerline[target][0]-p.X, road.definition.Centerline[target][2]-p.Z) < 10 {
					target++
				}
				point := road.definition.Centerline[target]
				angle := math.Remainder(math.Atan2(point[0]-p.X, point[2]-p.Z)-p.Yaw, 2*math.Pi)
				throttle, brake := 1.0, 0.0
				if v.Speed > 10 {
					throttle = 0
				}
				if math.Abs(angle) > .3 && v.Speed > 7 {
					brake = .5
				}
				now = now.Add(50 * time.Millisecond)
				advance(scriptruntime.Input{Type: "challengeMove", ChallengeToken: token, Driving: &scriptruntime.DrivingIntent{Sequence: sequence, Throttle: throttle, Brake: brake, Steering: math.Max(-1, math.Min(1, angle*2))}})
			}
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 3 {
				t.Fatal("actual ride did not settle only travel/minute/ride", y, repo.completed)
			}
			want := map[string]string{"travel_story": "s1.work.biker-alley", "set_flag": "story.s1.nozomi-ride.completed", "set_progress": "story.s1.nozomi-ride.minute"}
			for _, effect := range repo.completed {
				if want[effect.Name] != *effect.Arguments[0].Value {
					t.Fatal("unexpected rescue/reward/time effect", effect)
				}
				delete(want, effect.Name)
			}
			if len(want) != 0 {
				t.Fatal("missing ride effects", want)
			}
		})
	}
}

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

func TestNozomiTransportInquiryAndBorrowingDoNotCompleteTheRide(t *testing.T) {
	for _, slug := range []string{"saijo-nozomi-transport", "nozomi-motorcycle"} {
		t.Run(slug, func(t *testing.T) {
			borrowing := slug == "nozomi-motorcycle"
			ctx, compiled, compiler := compileHarborStory(t, slug)
			cases := []string{"success", "cancel", "missing-call", "already-complete", "before-night", "after-midnight", "too-late", "free-roam"}
			if borrowing {
				cases = append(cases, "leave", "wrong-bounds")
			} else {
				cases = append(cases, "missing-actor", "already-borrowed")
			}
			for _, scenario := range cases {
				t.Run(scenario, func(t *testing.T) {
					flags := map[string]bool{"story.s1.nozomi-night-call.completed": scenario != "missing-call", "story.s1." + slug + ".completed": scenario == "already-complete"}
					if scenario == "already-borrowed" {
						flags["story.s1.nozomi-motorcycle.completed"] = true
					}
					mode := store.StoryMode
					if scenario == "free-roam" {
						mode = store.FreeRoamMode
					}
					repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: store.CharacterScriptState{PlayMode: mode, OpeningCompleted: true, Yen: 22836, Flags: flags}}}
					bridge, err := scriptruntime.NewBridge(compiler)
					if err != nil {
						t.Fatal(err)
					}
					engine, err := New(repo, bridge)
					if err != nil {
						t.Fatal(err)
					}
					hour := 23.9
					switch scenario {
					case "before-night":
						hour = 23.74
					case "after-midnight":
						hour = .5
					case "too-late":
						hour = 3
					}
					selector := scriptcontent.TriggerSelector{Kind: "talk", Area: "DBYO", Actor: "SAJO"}
					if borrowing {
						selector = scriptcontent.TriggerSelector{Kind: "enter", Area: "JD00"}
					}
					y, err := engine.Start(ctx, 1, 2, selector, WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: 30}, ActorPresence: map[string]bool{"SAJO": scenario != "missing-actor"}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.jd00.nozomi-motorcycle": scenario != "wrong-bounds"}}})
					if err != nil {
						t.Fatal(err)
					}
					if scenario == "missing-call" || scenario == "already-complete" || scenario == "before-night" || scenario == "too-late" || scenario == "free-roam" || scenario == "missing-actor" || scenario == "already-borrowed" || scenario == "wrong-bounds" {
						if y.RuntimeEvent.Type != "declined" || len(repo.completed) != 0 {
							t.Fatal("unearned transport started", y, repo.completed)
						}
						return
					}
					cancelled := false
					for step := 0; step < 20 && y.RuntimeEvent.Type != "complete"; step++ {
						if len(repo.completed) != 0 {
							t.Fatal("outcome before final acknowledgement", repo.completed)
						}
						input := scriptruntime.Continue()
						if y.RuntimeEvent.Type == "options" {
							if !borrowing || len(y.Options) != 2 {
								t.Fatal("wrong borrowing choice", y)
							}
							choice := 0
							if scenario == "leave" {
								choice = 1
							}
							input = scriptruntime.Select(y.Options[choice].ID)
						}
						if scenario == "cancel" && (y.Line != nil || y.RuntimeEvent.Name == "start_activity") {
							input, cancelled = scriptruntime.Cancel(), true
						}
						y, err = engine.Advance(ctx, 1, 2, 91, input)
						if err != nil {
							t.Fatal(err)
						}
						if cancelled {
							break
						}
					}
					if scenario == "cancel" || scenario == "leave" {
						if len(repo.completed) != 0 || scenario == "cancel" && !cancelled {
							t.Fatal("cancel/decline awarded transport", repo.completed)
						}
						return
					}
					want := map[string]string{"story.s1.saijo-nozomi-transport.completed": "set_flag", "notebook.s1.naoyuki-motorcycle": "set_flag"}
					if borrowing {
						// No Saijo receipt is injected: knowing the friend already is
						// a valid path. Borrowing still cannot grant a driving result.
						want = map[string]string{"story.s1.nozomi-motorcycle.completed": "set_flag", "notebook.s1.borrowed-motorcycle": "set_flag", "story.s1.nozomi-motorcycle.minute": "set_progress"}
					}
					if y.RuntimeEvent.Type != "complete" || len(repo.completed) != len(want) {
						t.Fatal("wrong transport settlement", y, repo.completed)
					}
					for _, effect := range repo.completed {
						key := *effect.Arguments[0].Value
						if want[key] != effect.Name {
							t.Fatal("transport awarded travel, ride, rescue or a reward", effect)
						}
						delete(want, key)
					}
					if len(want) != 0 {
						t.Fatal("missing transport outcome", want)
					}
				})
			}
		})
	}
}
