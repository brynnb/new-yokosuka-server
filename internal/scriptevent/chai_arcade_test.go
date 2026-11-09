package scriptevent

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

// Compile the actual generated chapter, not a second test-only Yarn story.
// The clock is controlled, but health, AI, hits and outcomes are simulated.
func TestChaiChapterRequiresRealOutcomeAndEndingAcknowledgement(t *testing.T) {
	compilerPath := os.Getenv("NEW_YOKOSUKA_YARN_COMPILER")
	if compilerPath == "" {
		t.Skip("Yarn compiler required")
	}
	data, err := os.ReadFile("../officialscript/early_investigation.generated.json")
	if err != nil {
		t.Fatal(err)
	}
	var definitions []store.OfficialYarnImport
	if err = json.Unmarshal(data, &definitions); err != nil {
		t.Fatal(err)
	}
	var source string
	for _, def := range definitions {
		if def.Slug == "story-s1-chai-arcade" {
			source = def.SourceText
		}
	}
	if source == "" {
		t.Fatal("missing real arcade chapter")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	compiler, err := scriptcontent.NewProcessCompiler(compilerPath)
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := compiler.Compile(ctx, "chai-arcade.yarn", source)
	if err != nil || !compiled.Valid {
		t.Fatal(err, compiled.Diagnostics)
	}
	for _, ending := range []string{"win", "defeat", "timeout", "timeout-retry", "cancel-fight", "cancel-win", "cancel-defeat", "missing-call", "before-noon", "wrong-bounds"} {
		t.Run(ending, func(t *testing.T) {
			called := ending != "missing-call"
			hour := 12.0
			if ending == "before-noon" {
				hour = 11.99
			}
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines,
				State: store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Yen: 9636, Flags: map[string]bool{"story.s1.jimmy-morning-call.completed": called}, Inventory: map[string]int{"phoenix_mirror": 1}}}}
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
			facts := WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: 24}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.dgct.chai-arcade": ending != "wrong-bounds"}}}
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "DGCT"}, facts)
			if err != nil {
				t.Fatal(err)
			}
			if !called || hour < 12 || ending == "wrong-bounds" {
				if y.RuntimeEvent.Type != "declined" || len(repo.completed) > 0 {
					t.Fatal("ineligible chapter started", y)
				}
				return
			}
			advance := func(input scriptruntime.Input) Yield {
				t.Helper()
				next, e := engine.Advance(ctx, 1, 2, 91, input)
				if e != nil {
					t.Fatal(e)
				}
				return next
			}
			if y.RuntimeEvent.Name != "start_activity" {
				t.Fatal("missing introduction", y)
			}
			y = advance(scriptruntime.Continue())
			if y.Combat == nil || y.Combat.Ready {
				t.Fatal("introduction did not lead to preparation", y)
			}
			token := y.Combat.Token
			y = advance(scriptruntime.Input{Type: "combatReady", CombatToken: token})
			if ending == "cancel-fight" {
				advance(scriptruntime.Cancel())
				if !repo.cancelled || len(repo.completed) > 0 {
					t.Fatal("cancelled fight settled")
				}
				return
			}
			if ending == "timeout" || ending == "timeout-retry" {
				now = now.Add(5 * time.Minute)
				y = advance(scriptruntime.Input{Type: "combatResult", CombatToken: token, Combat: &scriptruntime.CombatResult{Outcome: "failure"}})
			} else {
				win := ending == "win" || ending == "cancel-win"
				outcome := "defeated"
				if win {
					outcome = "success"
				}
				y = advance(scriptruntime.Input{Type: "combatResult", CombatToken: token, Combat: &scriptruntime.CombatResult{Outcome: outcome}})
			}
			if len(repo.completed) > 0 {
				t.Fatal("fight or movie implicitly settled")
			}
			if ending == "timeout" || ending == "timeout-retry" {
				if y.RuntimeEvent.Type != "options" {
					t.Fatal("timeout impersonated knockout", y)
				}
				if ending == "timeout-retry" {
					y = advance(scriptruntime.Select(y.Options[0].ID))
					if y.Combat == nil || y.Combat.Token == token || y.Combat.Ready {
						t.Fatal("retry reused the old fight", y)
					}
					y = advance(scriptruntime.Input{Type: "combatReady", CombatToken: token})
					if y.Combat == nil || y.Combat.Ready {
						t.Fatal("old readiness acquired the retry", y)
					}
					advance(scriptruntime.Cancel())
					if len(repo.completed) > 0 {
						t.Fatal("retry cancellation settled")
					}
					return
				}
				y = advance(scriptruntime.Select(y.Options[1].ID))
				if y.RuntimeEvent.Type != "complete" || len(repo.completed) > 0 {
					t.Fatal("failed fight advanced story", y)
				}
				return
			}
			lost := ending == "defeat" || ending == "cancel-defeat"
			want := "s1.dgct.chai-victory.scene"
			if lost {
				want = "s1.dgct.chai-rescue.scene"
			}
			if y.RuntimeEvent.Name != "start_activity" || *y.RuntimeEvent.Arguments[0].Value != want {
				t.Fatal("wrong ending", ending, y)
			}
			if ending == "cancel-win" || ending == "cancel-defeat" {
				advance(scriptruntime.Cancel())
				if !repo.cancelled || len(repo.completed) > 0 {
					t.Fatal("cancelled ending settled")
				}
				return
			}
			y = advance(scriptruntime.Continue())
			if y.RuntimeEvent.Type != "complete" {
				t.Fatal("ending did not complete", y)
			}
			flags := map[string]bool{}
			clock, travel := 0, 0
			for _, effect := range repo.completed {
				switch effect.Name {
				case "set_flag":
					flags[*effect.Arguments[0].Value] = true
				case "set_story_clock":
					clock++ // Recovery advances the clock only after its own film.
				case "travel_story":
					travel++
					if *effect.Arguments[0].Value != "s1.home.bedroom-morning" {
						t.Fatal("wrong loss recovery destination", effect)
					}
				default:
					t.Fatal("unexpected chapter effect", effect)
				}
			}
			if !flags["story.s1.chai-arcade.completed"] || !flags["notebook.s1.chai-asia-travel"] || flags["story.s1.chai-arcade.lost"] != lost || flags["story.s1.chai-arcade.won"] == lost || flags["story.s1.chai-recovery.pending"] != lost || clock != 0 || travel != map[bool]int{true: 1, false: 0}[lost] {
				t.Fatal("wrong chapter settlement", flags, clock, travel)
			}
			if _, err = engine.Advance(ctx, 1, 2, 91, scriptruntime.Input{Type: "combatResult", CombatToken: token, Combat: &scriptruntime.CombatResult{Outcome: "success"}}); err == nil {
				t.Fatal("late combat input reentered settled chapter")
			}
		})
	}
}

func TestChaiRecoveryRequiresPendingLossAndCommitsRestAfterFilm(t *testing.T) {
	ctx, compiled, compilerPath := compileHarborStory(t, "chai-home-recovery")
	for _, scenario := range []string{"complete", "cancel", "old-loss", "not-lost", "already-complete", "wrong-bounds", "free-roam"} {
		t.Run(scenario, func(t *testing.T) {
			mode := store.StoryMode
			if scenario == "free-roam" {
				mode = store.FreeRoamMode
			}
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines,
				State: store.CharacterScriptState{PlayMode: mode, OpeningCompleted: true, Flags: map[string]bool{
					"story.s1.chai-recovery.pending":   scenario != "old-loss",
					"story.s1.chai-arcade.lost":        scenario != "not-lost",
					"story.s1.chai-recovery.completed": scenario == "already-complete",
				}, Progress: map[string]float64{}}}}
			bridge, err := scriptruntime.NewBridge(compilerPath)
			if err != nil {
				t.Fatal(err)
			}
			engine, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			hour := 16.0
			facts := WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: 24}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.jomo.chai-home-recovery": scenario != "wrong-bounds"}}}
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "JOMO"}, facts)
			if err != nil {
				t.Fatal(err)
			}
			if scenario != "complete" && scenario != "cancel" {
				if y.RuntimeEvent.Type != "declined" || len(repo.completed) != 0 {
					t.Fatal("ineligible recovery started", y)
				}
				return
			}
			if y.RuntimeEvent.Name != "start_activity" || *y.RuntimeEvent.Arguments[0].Value != "s1.jomo.chai-home-recovery.scene" || len(repo.completed) != 0 {
				t.Fatal("missing original recovery", y)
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
				if !repo.cancelled || len(repo.completed) != 0 {
					t.Fatal("cancelled recovery settled", y)
				}
				return
			}
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 3 {
				t.Fatal("wrong recovery settlement", y, repo.completed)
			}
			got := map[string]string{}
			for _, effect := range repo.completed {
				got[effect.Name] = *effect.Arguments[0].Value
			}
			if got["set_story_clock"] != "1986-12-25T08:30:00Z" || got["clear_flag"] != "story.s1.chai-recovery.pending" || got["set_flag"] != "story.s1.chai-recovery.completed" {
				t.Fatal("wrong recovery effects", got)
			}
		})
	}
}
