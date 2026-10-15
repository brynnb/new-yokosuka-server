package scriptevent

import (
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

type observedRace struct {
	began, ended bool
	view         RaceView
}

func (r *observedRace) BeginRace(_, _, _ int64, _ string, _ RaceDefinition, _ time.Time) (RaceView, error) {
	r.began = true
	return r.view, nil
}
func (r *observedRace) PollRace(_, _, _ int64, _ string, _ time.Time) (RaceView, error) {
	return r.view, nil
}
func (r *observedRace) EndRace(_, _, _ int64, _ string) { r.ended = true }

func TestMorningRaceUsesObservedCourseAndAtomicYarnSettlement(t *testing.T) {
	for _, day := range []string{"one", "two", "three", "four", "five"} {
		t.Run(day, func(t *testing.T) { testMorningRaceDay(t, day) })
	}
}

func testMorningRaceDay(t *testing.T, day string) {
	t.Helper()
	chapter := "workday-" + day
	ctx, compiled, compilerPath := compileHarborStory(t, chapter+"-race")
	required := "story.s1.chicken-race.completed"
	if day == "two" {
		required = "story.s1.workday-one.completed"
	} else if day == "three" {
		required = "story.s1.workday-two.completed"
	} else if day == "four" {
		required = "story.s1.workday-three.completed"
	} else if day == "five" {
		required = "story.s1.workday-four.completed"
	}
	for _, ending := range []string{"success", "cancel-loading", "cancel-driving", "failure-retry", "cancel-ending", "missing-entry"} {
		t.Run(ending, func(t *testing.T) {
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines,
				State: store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Yen: 9636, Flags: map[string]bool{"story.s1." + chapter + "-race-entry.completed": ending != "missing-entry", required: true}, Progress: map[string]float64{}}}}
			bridge, err := scriptruntime.NewBridge(compilerPath)
			if err != nil {
				t.Fatal(err)
			}
			engine, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			racer := &observedRace{}
			engine.SetRaceService(racer)
			hour := 8.75
			date := &CalendarDate{Year: 1986, Month: 12, Day: 26}
			if day == "two" {
				date.Day = 27
			} else if day == "three" {
				date.Day = 28
			} else if day == "four" {
				date.Day = 29
			}
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "MA00"}, WorldFacts{GameHour: &hour, GameDate: date, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.ma00." + chapter + "-race": true}}})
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
			if ending == "missing-entry" {
				if y.RuntimeEvent.Type != "declined" || racer.began {
					t.Fatal("unearned race started", y)
				}
				return
			}
			defer func() {
				if engine.active[91] != nil {
					_, _ = engine.Advance(ctx, 1, 2, 91, scriptruntime.Cancel())
				}
			}()
			advance(scriptruntime.Select(y.Options[0].ID))
			token := y.Challenge.Token
			if y.Challenge.Race == nil || y.Challenge.Ready || racer.began {
				t.Fatal("preparation started vehicle", y)
			}
			if ending == "cancel-loading" {
				advance(scriptruntime.Cancel())
				if len(repo.completed) != 0 {
					t.Fatal("cancel settled")
				}
				return
			}
			advance(scriptruntime.Input{Type: "challengeReady", ChallengeToken: "ffffffffffffffffffffffffffffffff"})
			if racer.began {
				t.Fatal("stale readiness started race")
			}
			advance(scriptruntime.Input{Type: "challengeReady", ChallengeToken: token})
			if !racer.began {
				t.Fatal("vehicle lease did not start")
			}
			advance(scriptruntime.Continue())
			advance(scriptruntime.Input{Type: "challengeInput", ChallengeToken: token, Button: "A"})
			if y.Challenge == nil || len(repo.completed) > 0 {
				t.Fatal("acknowledging input won race")
			}
			if ending == "cancel-driving" {
				advance(scriptruntime.Cancel())
				if !racer.ended || len(repo.completed) != 0 {
					t.Fatal("cancellation leaked or settled")
				}
				return
			}
			if ending == "failure-retry" {
				racer.view.Result = "failure"
				advance(scriptruntime.Input{Type: "challengePoll", ChallengeToken: token})
				if !racer.ended || y.RuntimeEvent.Type != "line" || len(repo.completed) != 0 {
					t.Fatal("failure settled or leaked", y)
				}
				advance(scriptruntime.Continue())
				racer.began = false
				racer.ended = false
				racer.view = RaceView{}
				advance(scriptruntime.Select(y.Options[0].ID))
				if y.Challenge.Token == token {
					t.Fatal("retry reused old race token")
				}
				return
			}
			racer.view.Passed = 13
			advance(scriptruntime.Input{Type: "challengePoll", ChallengeToken: token})
			if y.Challenge == nil || len(repo.completed) > 0 {
				t.Fatal("one lap won race")
			}
			racer.view.Passed = 39
			racer.view.Result = "success"
			advance(scriptruntime.Input{Type: "challengePoll", ChallengeToken: token})
			if !racer.ended || y.RuntimeEvent.Type != "line" || len(repo.completed) != 0 {
				t.Fatal("ending was not acknowledged", y)
			}
			if ending == "cancel-ending" {
				advance(scriptruntime.Cancel())
				if len(repo.completed) != 0 {
					t.Fatal("unacknowledged race ending settled")
				}
				return
			}
			advance(scriptruntime.Continue())
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 5 {
				t.Fatal("wrong race settlement", y, repo.completed)
			}
			found, counts := map[string]bool{}, map[string]int{}
			for _, effect := range repo.completed {
				counts[effect.Name]++
				if effect.Name != "set_flag" && effect.Name != "set_progress" && effect.Name != "set_story_clock" && effect.Name != "travel_story" {
					t.Fatal("race awarded unreviewed pay/prize", effect)
				}
				if effect.Name == "travel_story" && *effect.Arguments[0].Value != "s1.work.harbor-loading-start" {
					t.Fatal("incorrect post-race arrival", effect)
				}
				if effect.Name == "set_story_clock" && *effect.Arguments[0].Value != time.Date(date.Year, time.Month(date.Month), date.Day, 9, 0, 0, 0, time.UTC).Format(time.RFC3339) {
					t.Fatal("incorrect race calendar", effect)
				}
				if effect.Name == "set_flag" {
					found[*effect.Arguments[0].Value] = true
				}
			}
			if !found["story.s1."+chapter+"-race.completed"] || !found["notebook.s1."+chapter+"-race"] {
				t.Fatal("race milestone missing", repo.completed)
			}
			if counts["set_flag"] != 2 || counts["set_progress"] != 1 || counts["set_story_clock"] != 1 || counts["travel_story"] != 1 {
				t.Fatal("race omitted its saved calendar, date, arrival or flags", repo.completed)
			}
		})
	}
}
