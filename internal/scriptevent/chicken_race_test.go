package scriptevent

import (
	"context"
	"encoding/json"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestChickenRaceSettlesOnlyAfterAcknowledgedOutcome(t *testing.T) {
	compilerPath := os.Getenv("NEW_YOKOSUKA_YARN_COMPILER")
	if compilerPath == "" {
		t.Skip("Yarn compiler required")
	}
	data, err := os.ReadFile("../officialscript/early_investigation.generated.json")
	if err != nil {
		t.Fatal(err)
	}
	var records []store.OfficialYarnImport
	if err = json.Unmarshal(data, &records); err != nil {
		t.Fatal(err)
	}
	var source string
	for _, r := range records {
		if r.Slug == "story-s1-chicken-race" {
			source = r.SourceText
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	compiler, err := scriptcontent.NewProcessCompiler(compilerPath)
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := compiler.Compile(ctx, "chicken-race.yarn", source)
	if err != nil || !compiled.Valid {
		t.Fatal(err, compiled.Diagnostics)
	}
	for _, scenario := range []string{"missing-training", "wrong-hours", "wrong-bounds", "free-roam", "already-complete", "decline", "cancel-intro", "cancel-ready", "cancel-ending", "cancel-draw", "cancel-loss", "success", "draw", "loss"} {
		t.Run(scenario, func(t *testing.T) {
			done := "story.s1.chicken-race.completed"
			state := store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Yen: 9636,
				Flags: map[string]bool{"story.s1.forklift-training.completed": scenario != "missing-training", done: scenario == "already-complete"}, Progress: map[string]float64{}}
			if scenario == "free-roam" {
				state.PlayMode = store.FreeRoamMode
			}
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: state}}
			bridge, err := scriptruntime.NewBridge(compilerPath)
			if err != nil {
				t.Fatal(err)
			}
			engine, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			now := time.Unix(1000, 0)
			engine.now = func() time.Time { return now }
			hour := 19.5
			if scenario == "wrong-hours" {
				hour = 17
			}
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "MFSY"}, WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: 25}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.mfsy.chicken-race": scenario != "wrong-bounds"}}})
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "missing-training" || scenario == "wrong-hours" || scenario == "wrong-bounds" || scenario == "free-roam" || scenario == "already-complete" {
				if y.RuntimeEvent.Type != "declined" || len(repo.completed) > 0 {
					t.Fatal("ineligible race began", y)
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
			assertUnsettled := func() {
				t.Helper()
				if len(repo.completed) > 0 {
					t.Fatal("unearned race effects", repo.completed)
				}
			}
			if scenario == "decline" {
				advance(scriptruntime.Select(y.Options[1].ID))
				assertUnsettled()
				return
			}
			advance(scriptruntime.Select(y.Options[0].ID))
			if y.RuntimeEvent.Name != "start_activity" {
				t.Fatal("missing original introduction", y)
			}
			if scenario == "cancel-intro" {
				advance(scriptruntime.Cancel())
				assertUnsettled()
				return
			}
			advance(scriptruntime.Continue())
			if y.RuntimeEvent.Name != "play_sequence" {
				t.Fatal("missing riding tableau", y)
			}
			advance(scriptruntime.Continue())
			if y.Challenge == nil || y.Challenge.Ready {
				t.Fatal("missing readiness boundary", y)
			}
			if scenario == "cancel-ready" {
				advance(scriptruntime.Cancel())
				assertUnsettled()
				return
			}
			token := y.Challenge.Token
			advance(scriptruntime.Input{Type: "challengeReady", ChallengeToken: token})
			advance(scriptruntime.Continue())
			assertUnsettled()
			outcome, lines, notebook, resultFlag := "success", 3, "notebook.s1.chicken-race", ""
			if scenario == "draw" || scenario == "cancel-draw" {
				outcome, lines, notebook, resultFlag = "partial", 5, "notebook.s1.chicken-race.draw", "story.s1.chicken-race.draw"
			}
			if scenario == "loss" || scenario == "cancel-loss" {
				outcome, lines, notebook, resultFlag = "failure", 4, "notebook.s1.chicken-race.loss", "story.s1.chicken-race.loss"
			}
			advance(scriptruntime.Input{Type: "challengeResult", ChallengeToken: y.Challenge.Token, ChallengeOutcome: outcome})
			if y.RuntimeEvent.Name != "play_sequence" || *y.RuntimeEvent.Arguments[0].Value != "s1.mfsy.chicken-race.finish" {
				t.Fatal("missing riding-stage cleanup", y)
			}
			advance(scriptruntime.Continue())
			if y.RuntimeEvent.Name != "play_sequence" || *y.RuntimeEvent.Arguments[0].Value != "s1.mfsy.chicken-race-aftermath.start" {
				t.Fatal("missing victory staging", y)
			}
			advance(scriptruntime.Continue())
			if y.RuntimeEvent.Type != "line" {
				t.Fatal("missing original outcome dialogue", y)
			}
			if scenario == "cancel-ending" || scenario == "cancel-draw" || scenario == "cancel-loss" {
				advance(scriptruntime.Cancel())
				assertUnsettled()
				return
			}
			for i := 0; i < lines; i++ {
				advance(scriptruntime.Continue())
				assertUnsettled()
			}
			if y.RuntimeEvent.Name != "play_sequence" || *y.RuntimeEvent.Arguments[0].Value != "s1.mfsy.chicken-race-aftermath.finish" {
				t.Fatal("missing victory-stage cleanup", y)
			}
			advance(scriptruntime.Continue())
			expectedEffects := 3
			if resultFlag != "" {
				expectedEffects++
			}
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != expectedEffects {
				t.Fatal("wrong atomic race outcome", y, repo.completed)
			}
			flags := map[string]bool{}
			recorded := false
			for _, effect := range repo.completed {
				if effect.Name != "set_flag" && effect.Name != "set_progress" {
					t.Fatal("race awarded unreviewed currency/item/time", effect)
				}
				if effect.Name == "set_flag" {
					flags[*effect.Arguments[0].Value] = true
				}
				if effect.Name == "set_progress" {
					recorded = *effect.Arguments[0].Value == "story.s1.chicken-race.day" && *effect.Arguments[1].Value == strconv.FormatInt(time.Date(1986, 12, 25, 0, 0, 0, 0, time.UTC).Unix()/86400, 10)
				}
			}
			if !flags[done] || !flags[notebook] || (resultFlag != "" && !flags[resultFlag]) || !recorded {
				t.Fatal("wrong saved race milestone, notebook or day", repo.completed)
			}
			for _, other := range []string{"notebook.s1.chicken-race", "notebook.s1.chicken-race.draw", "notebook.s1.chicken-race.loss"} {
				if other != notebook && flags[other] {
					t.Fatal("conflicting race outcomes", repo.completed)
				}
			}
		})
	}
}
