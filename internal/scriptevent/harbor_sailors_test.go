package scriptevent

import (
	"strings"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestSailorChaseRequiresChosenRouteAndAcknowledgedOriginalEnding(t *testing.T) {
	ctx, compiled, compiler := compileHarborStory(t, "sailor-chase")
	for _, scenario := range []string{"missing-morning", "missing-meeting", "early", "wrong-bounds", "free-roam", "already-complete", "leave", "cancel-intro", "cancel-running", "wrong-last", "timeout-last", "cancel-ending", "tony-left", "tony-right", "smith-left", "smith-right"} {
		t.Run(scenario, func(t *testing.T) {
			state := store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Yen: 19836, Flags: map[string]bool{"story.s1.workday-five-morning.completed": scenario != "missing-morning", "story.s1.goro-mai-marriage.completed": scenario != "missing-meeting", "story.s1.sailor-chase.completed": scenario == "already-complete"}}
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
			hour := 14.0
			if scenario == "early" {
				hour = 13.99
			}
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "MFSY"}, WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: 30}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.mfsy.sailor-chase": scenario != "wrong-bounds"}}})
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
			if scenario == "missing-morning" || scenario == "missing-meeting" || scenario == "early" || scenario == "wrong-bounds" || scenario == "free-roam" || scenario == "already-complete" {
				if y.RuntimeEvent.Type != "declined" || len(repo.completed) != 0 {
					t.Fatal("ineligible sailor chase started", y)
				}
				return
			}
			advance(scriptruntime.Continue())
			if scenario == "leave" {
				advance(scriptruntime.Select(y.Options[1].ID))
				if len(repo.completed) != 0 {
					t.Fatal("decline settled chase")
				}
				return
			}
			advance(scriptruntime.Select(y.Options[0].ID))
			if y.RuntimeEvent.Name != "start_activity" || *y.RuntimeEvent.Arguments[0].Value != "s1.mfsy.sailor-chase-intro.scene" {
				t.Fatal("missing original introduction", y)
			}
			if scenario == "cancel-intro" {
				advance(scriptruntime.Cancel())
				if len(repo.completed) != 0 {
					t.Fatal("cancelled introduction settled")
				}
				return
			}
			advance(scriptruntime.Continue())
			var previous string
			inputBeat := func(button string, last bool) bool {
				t.Helper()
				if y.RuntimeEvent.Name != "play_sequence" {
					t.Fatal("missing moving beat", y)
				}
				if scenario == "cancel-running" {
					advance(scriptruntime.Cancel())
					if len(repo.completed) != 0 {
						t.Fatal("movement settled chase")
					}
					return false
				}
				advance(scriptruntime.Continue())
				if y.Challenge == nil || y.Challenge.Ready {
					t.Fatal("animation granted an input", y)
				}
				token := y.Challenge.Token
				if previous != "" {
					advance(scriptruntime.Input{Type: "challengeReady", ChallengeToken: previous})
					if y.Challenge.Ready {
						t.Fatal("stale token readied another beat")
					}
				}
				advance(scriptruntime.Input{Type: "challengeReady", ChallengeToken: token})
				if !y.Challenge.Ready {
					t.Fatal("client attempt not ready", y.Challenge)
				}
				if last && (scenario == "wrong-last" || scenario == "timeout-last") {
					if scenario == "wrong-last" {
						advance(scriptruntime.Input{Type: "challengeResult", ChallengeToken: token, ChallengeOutcome: "failure"})
					} else {
						now = now.Add(3 * time.Second)
						advance(scriptruntime.Input{Type: "challengeResult", ChallengeToken: token, ChallengeOutcome: "failure"})
					}
					advance(scriptruntime.Continue())
					advance(scriptruntime.Continue())
					if y.RuntimeEvent.Type != "options" || len(repo.completed) != 0 {
						t.Fatal("failed final input settled chase", y)
					}
					advance(scriptruntime.Select(y.Options[0].ID))
					if y.RuntimeEvent.Name != "start_activity" {
						t.Fatal("retry did not return to original intro", y)
					}
					advance(scriptruntime.Cancel())
					return false
				}
				advance(scriptruntime.Input{Type: "challengeResult", ChallengeToken: token, ChallengeOutcome: "success"})
				previous = token
				if len(repo.completed) != 0 {
					t.Fatal("input awarded clue before interrogation")
				}
				return true
			}
			for _, b := range []string{"Left", "B", "B", "Left", "A"} {
				if !inputBeat(b, false) {
					return
				}
			}
			if y.RuntimeEvent.Type != "options" {
				t.Fatal("missing road fork", y)
			}
			if strings.HasSuffix(scenario, "right") {
				advance(scriptruntime.Select(y.Options[1].ID))
			} else {
				advance(scriptruntime.Select(y.Options[0].ID))
				if !inputBeat("Left", false) {
					return
				}
			}
			branch := "tony"
			buttons := []string{"Left", "Right", "A", "Right", "Left", "Right"}
			if strings.HasPrefix(scenario, "smith") {
				branch = "smith"
				buttons = []string{"Right", "A", "Left", "Right", "Left", "Right"}
			}
			if y.RuntimeEvent.Type != "options" {
				t.Fatal("missing sailor choice", y)
			}
			option := 0
			if branch == "smith" {
				option = 1
			}
			advance(scriptruntime.Select(y.Options[option].ID))
			for i, b := range buttons {
				if !inputBeat(b, i == len(buttons)-1) {
					return
				}
			}
			advance(scriptruntime.Continue())
			if y.RuntimeEvent.Name != "start_activity" || *y.RuntimeEvent.Arguments[0].Value != "s1.mfsy.sailor-chase-"+branch+".scene" {
				t.Fatal("wrong original interrogation", y)
			}
			if scenario == "cancel-ending" {
				advance(scriptruntime.Cancel())
				if len(repo.completed) != 0 {
					t.Fatal("cancelled interrogation saved clue")
				}
				return
			}
			advance(scriptruntime.Continue())
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 3 {
				t.Fatal("wrong sailor settlement", y, repo.completed)
			}
			for _, e := range repo.completed {
				if e.Name == "set_flag" && (*e.Arguments[0].Value == "story.s1.sailor-chase.completed" || *e.Arguments[0].Value == "notebook.s1.terry-mad-angels") {
					continue
				}
				if e.Name == "travel_story" && *e.Arguments[0].Value == "s1.work.sailor-"+branch+"-alley" {
					continue
				}
				t.Fatal("sailor chase granted unearned work/time/reward", e)
			}
		})
	}
}
