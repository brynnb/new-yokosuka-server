package scriptevent

import (
	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
	"strings"
	"testing"
	"time"
)

func TestGoroTrapRequiresNineRealInputsAndAcknowledgedEnding(t *testing.T) {
	ctx, compiled, compiler := compileHarborStory(t, "goro-trap")
	for _, scenario := range []string{"missing-warning", "early", "wrong-bounds", "already-complete", "leave", "cancel-intro", "cancel-motion", "wrong-last", "timeout-last", "cancel-ending", "success"} {
		t.Run(scenario, func(t *testing.T) {
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Yen: 17436, Flags: map[string]bool{"story.s1.workday-four-morning.completed": true, "story.s1.workday-four-spying.completed": scenario != "missing-warning", "story.s1.goro-trap.completed": scenario == "already-complete"}}}}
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
			hour := 14.0
			if scenario == "early" {
				hour = 13.99
			}
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "MFSY"}, WorldFacts{GameHour: &hour, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.mfsy.goro-trap": scenario != "wrong-bounds"}}})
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
			empty := func() {
				t.Helper()
				if len(repo.completed) > 0 {
					t.Fatal("unearned trap result", repo.completed)
				}
			}
			if scenario == "missing-warning" || scenario == "early" || scenario == "wrong-bounds" || scenario == "already-complete" {
				if y.RuntimeEvent.Type != "declined" {
					t.Fatal("ineligible trap started", y)
				}
				empty()
				return
			}
			if y.RuntimeEvent.Type != "options" {
				t.Fatal("missing help/leave choice", y)
			}
			if scenario == "leave" {
				advance(scriptruntime.Select(y.Options[1].ID))
				empty()
				return
			}
			advance(scriptruntime.Select(y.Options[0].ID))
			if scenario == "cancel-intro" {
				advance(scriptruntime.Cancel())
				empty()
				return
			}
			buttons := []string{"B", "A", "B", "A", "A", "B", "Left/Down/A"}
			var prior string
			for i := range buttons {
				for attempts := 0; y.Challenge == nil && attempts < 12; attempts++ {
					if y.RuntimeEvent.Name == "start_activity" {
						t.Fatal("film bypassed QTE", i)
					}
					advance(scriptruntime.Continue())
				}
				if y.Challenge == nil {
					t.Fatal("missing QTE", i, y)
				}
				token := y.Challenge.Token
				if !y.Challenge.Ready {
					now = now.Add(time.Minute)
					advance(scriptruntime.Continue())
					if y.Challenge.Ready {
						t.Fatal("continue/download delay won prompt")
					}
					if prior != "" {
						advance(scriptruntime.Input{Type: "challengeReady", ChallengeToken: prior})
						if y.Challenge.Ready {
							t.Fatal("stale token acquired beat")
						}
					}
					advance(scriptruntime.Input{Type: "challengeReady", ChallengeToken: token})
				}
				if !y.Challenge.Ready {
					t.Fatal("client attempt not ready", y.Challenge)
				}
				if i == 6 && (scenario == "wrong-last" || scenario == "timeout-last") {
					if scenario == "wrong-last" {
						advance(scriptruntime.Input{Type: "challengeResult", ChallengeToken: token, ChallengeOutcome: "failure"})
					} else {
						now = now.Add(3 * time.Second)
						advance(scriptruntime.Input{Type: "challengeResult", ChallengeToken: token, ChallengeOutcome: "failure"})
					}
					failureMotion := false
					for a := 0; y.RuntimeEvent.Type != "options" && a < 8; a++ {
						if y.RuntimeEvent.Name == "play_sequence" && strings.Contains(*y.RuntimeEvent.Arguments[0].Value, "failure.start") {
							failureMotion = true
						}
						advance(scriptruntime.Continue())
					}
					if !failureMotion || y.RuntimeEvent.Type != "options" {
						t.Fatal("failure did not present motion/retry", y)
					}
					empty()
					advance(scriptruntime.Select(y.Options[0].ID))
					for a := 0; y.Challenge == nil && a < 12; a++ {
						advance(scriptruntime.Continue())
					}
					if y.Challenge == nil || y.Challenge.Token == token || y.Challenge.Ready {
						t.Fatal("retry not fresh", y)
					}
					advance(scriptruntime.Input{Type: "challengeReady", ChallengeToken: token})
					if y.Challenge.Ready {
						t.Fatal("stale retry input accepted")
					}
					advance(scriptruntime.Cancel())
					empty()
					return
				}
				advance(scriptruntime.Input{Type: "challengeResult", ChallengeToken: token, ChallengeOutcome: "success"})
				empty()
				prior = token
				if i == 0 && scenario == "cancel-motion" {
					if y.RuntimeEvent.Name != "play_sequence" {
						t.Fatal("missing paired success motion", y)
					}
					advance(scriptruntime.Cancel())
					empty()
					return
				}
			}
			for a := 0; y.RuntimeEvent.Name != "start_activity" && a < 4; a++ {
				advance(scriptruntime.Continue())
			}
			if y.RuntimeEvent.Name != "start_activity" || *y.RuntimeEvent.Arguments[0].Value != "s1.mfsy.goro-trap-aftermath.scene" {
				t.Fatal("missing original threats ending", y)
			}
			empty()
			if scenario == "cancel-ending" {
				advance(scriptruntime.Cancel())
				empty()
				return
			}
			advance(scriptruntime.Continue())
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 2 {
				t.Fatal("wrong trap settlement", y, repo.completed)
			}
			want := map[string]bool{"story.s1.goro-trap.completed": true, "notebook.s1.goro-trap": true}
			for _, e := range repo.completed {
				if e.Name != "set_flag" || !want[*e.Arguments[0].Value] {
					t.Fatal("trap granted later outcome", e)
				}
				delete(want, *e.Arguments[0].Value)
			}
		})
	}
}

func TestMarkLongZhaCannotPayOrFinishBeforeAcknowledgedExplanation(t *testing.T) {
	testHarborMilestoneFilm(t, "mark-long-zha", "story.s1.workday-four-payday.completed", 17, 4)
}

func TestGoroMaiAnnouncementNeedsFifthMorningAndAcknowledgedFilm(t *testing.T) {
	testHarborMilestoneFilm(t, "goro-mai-marriage", "story.s1.workday-five-morning.completed", 12, 2)
}

func TestWarningLetterRequiresEarnedPaydayAndCannotPayOrCompleteChen(t *testing.T) {
	testHarborMilestoneFilm(t, "warning-letter", "story.s1.workday-five-payday.completed", 17, 2)
}

func testHarborMilestoneFilm(t *testing.T, slug, required string, hourStart float64, effectCount int) {
	t.Helper()
	ctx, compiled, compiler := compileHarborStory(t, slug)
	for _, scenario := range []string{"missing-prerequisite", "before-hours", "already-complete", "free-roam", "opening-incomplete", "wrong-bounds", "cancel", "success"} {
		t.Run(scenario, func(t *testing.T) {
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Yen: 19836, Flags: map[string]bool{required: scenario != "missing-prerequisite", "story.s1." + slug + ".completed": scenario == "already-complete"}}}}
			if scenario == "free-roam" {
				repo.record.State.PlayMode = store.FreeRoamMode
			}
			repo.record.State.OpeningCompleted = scenario != "opening-incomplete"
			bridge, err := scriptruntime.NewBridge(compiler)
			if err != nil {
				t.Fatal(err)
			}
			engine, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			hour := hourStart
			if scenario == "before-hours" {
				hour -= .01
			}
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "MFSY"}, WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: 30}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.mfsy." + slug: scenario != "wrong-bounds"}}})
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "missing-prerequisite" || scenario == "before-hours" || scenario == "already-complete" || scenario == "free-roam" || scenario == "opening-incomplete" || scenario == "wrong-bounds" {
				if y.RuntimeEvent.Type != "declined" {
					t.Fatal("unearned explanation", y)
				}
				return
			}
			if y.RuntimeEvent.Name != "start_activity" || len(repo.completed) > 0 {
				t.Fatal("explanation bypassed presentation", y)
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
				if len(repo.completed) > 0 {
					t.Fatal("cancelled chapter saved")
				}
				return
			}
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != effectCount {
				t.Fatal("wrong chapter ending", y, repo.completed)
			}
			for _, e := range repo.completed {
				if e.Name != "set_flag" && e.Name != "set_progress" {
					t.Fatal("explanation awarded unrelated effect", e)
				}
			}
		})
	}
}
