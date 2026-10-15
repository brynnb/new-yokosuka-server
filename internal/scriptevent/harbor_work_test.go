package scriptevent

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestMarkRescuesRequireActualVictoryAndAcknowledgedAftermath(t *testing.T) {
	for _, part := range []string{"lunch", "after-work"} {
		t.Run(part, func(t *testing.T) { testMarkRescue(t, part) })
	}
}

func testMarkRescue(t *testing.T, part string) {
	t.Helper()
	prefix, required, bounds, yen, hourStart, dateDay, cast := "mark-"+part, "story.s1.workday-one-morning.completed", "s1.mfsy.mark-lunch", 9636, 12.0, 26, 4
	if part == "after-work" {
		required, bounds, yen, hourStart, dateDay, cast = "story.s1.workday-two-payday.completed", "s1.mfsy.mark-after-work", 15036, 17, 27, 6
	}
	ctx, compiled, compilerPath := compileHarborStory(t, prefix+"-rescue")
	endings := []string{"success", "cancel-intro", "cancel-ending", "timeout-retry", "defeat-retry", "missing-prerequisite", "before-hours", "already-complete"}
	if part == "after-work" {
		endings = append(endings, "cancel-explanation")
	}
	for _, ending := range endings {
		t.Run(ending, func(t *testing.T) {
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines,
				State: store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Yen: int64(yen), Flags: map[string]bool{required: ending != "missing-prerequisite", "story.s1.workday-two-attack.completed": true, "story.s1." + prefix + "-rescue.completed": ending == "already-complete"}, Progress: map[string]float64{}}}}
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
			hour := hourStart
			if ending == "before-hours" {
				hour = hourStart - .01
			}
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "MFSY"}, WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: dateDay}, ActorBounds: map[string]map[string]bool{"AKIR": {bounds: true}}})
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
			if ending == "missing-prerequisite" || ending == "before-hours" || ending == "already-complete" {
				if y.RuntimeEvent.Type != "declined" {
					t.Fatal("unearned rescue started", y)
				}
				return
			}
			if y.RuntimeEvent.Name != "start_activity" {
				t.Fatal("missing original introduction", y)
			}
			if ending == "cancel-intro" {
				advance(scriptruntime.Cancel())
				if len(repo.completed) > 0 {
					t.Fatal("cancelled introduction settled")
				}
				return
			}
			advance(scriptruntime.Continue())
			if y.Combat == nil || len(y.Combat.Actors) != cast || y.Combat.Ready {
				t.Fatal("film replaced three-opponent fight", y)
			}
			token := y.Combat.Token
			advance(scriptruntime.Input{Type: "combatReady", CombatToken: token})
			lastFight := y.Combat
			if ending == "timeout-retry" {
				now = now.Add(4 * time.Second)
				advance(scriptruntime.Continue())
			} else {
				for seq := int64(1); seq < 1700 && y.Combat != nil; seq++ {
					lastFight = y.Combat
					now = now.Add(100 * time.Millisecond)
					intent := &scriptruntime.CombatIntent{Sequence: seq}
					if ending != "defeat-retry" {
						intent.Guard = true
						intent.Action = "leg"
						if part == "after-work" {
							intent.Action = "hand"
						}
						// Back toward the clear edge before attacking, so the three
						// opponents approach from one side rather than surrounding Ryo.
						if seq < 11 && part == "lunch" {
							intent.Action = ""
							intent.MoveZ = -1
							intent.Sprint = true
						}
						p := y.Combat.Actors[0]
						var target *CombatActorView
						for i := 1; i < len(y.Combat.Actors); i++ {
							e := &y.Combat.Actors[i]
							if e.Health > 0 && (target == nil || math.Hypot(e.X-p.X, e.Z-p.Z) < math.Hypot(target.X-p.X, target.Z-p.Z)) {
								target = e
							}
						}
						if target != nil && seq >= 11 && part == "lunch" {
							d := math.Hypot(target.X-p.X, target.Z-p.Z)
							if d < .9 {
								intent.MoveX = (p.X - target.X) / math.Max(.01, d)
								intent.MoveZ = (p.Z - target.Z) / math.Max(.01, d)
							}
							if d > 1.4 {
								intent.MoveX = (target.X - p.X) / d
								intent.MoveZ = (target.Z - p.Z) / d
							}
						}
					}
					advance(scriptruntime.Input{Type: "combatInput", CombatToken: token, Combat: intent})
				}
			}
			if len(repo.completed) > 0 {
				t.Fatal("fight bypassed acknowledged ending")
			}
			if ending == "timeout-retry" || ending == "defeat-retry" {
				if y.RuntimeEvent.Type != "options" {
					t.Fatal("failed fight awarded rescue", y)
				}
				advance(scriptruntime.Select(y.Options[0].ID))
				if y.Combat == nil || y.Combat.Token == token || y.Combat.Ready {
					t.Fatal("retry did not acquire a fresh fight", y)
				}
				advance(scriptruntime.Cancel())
				if len(repo.completed) > 0 {
					t.Fatal("retry cancellation settled")
				}
				return
			}
			if y.RuntimeEvent.Name != "start_activity" || *y.RuntimeEvent.Arguments[0].Value != "s1.mfsy."+prefix+"-aftermath.scene" {
				t.Fatalf("victory did not reach original aftermath: last fight %+v; yield %+v", lastFight, y)
			}
			if ending == "cancel-ending" {
				advance(scriptruntime.Cancel())
				if len(repo.completed) > 0 {
					t.Fatal("cancelled aftermath settled")
				}
				return
			}
			advance(scriptruntime.Continue())
			count := 2
			if part == "after-work" {
				if y.RuntimeEvent.Name != "start_activity" || *y.RuntimeEvent.Arguments[0].Value != "s1.mfsy.mark-brother-explanation.scene" || len(repo.completed) > 0 {
					t.Fatal("aftermath bypassed the brother explanation", y)
				}
				if ending == "cancel-explanation" {
					advance(scriptruntime.Cancel())
					if len(repo.completed) > 0 {
						t.Fatal("cancelled explanation completed the day")
					}
					return
				}
				advance(scriptruntime.Continue())
				count = 5
			}
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != count {
				t.Fatal("wrong rescue settlement", y, repo.completed)
			}
			flags := map[string]bool{}
			for _, effect := range repo.completed {
				if part == "after-work" && effect.Name == "set_progress" {
					if *effect.Arguments[0].Value != "story.s1.workday-two.finished" {
						t.Fatal("wrong completed workday date", effect)
					}
					continue
				}
				if effect.Name != "set_flag" {
					t.Fatal("rescue awarded wages, items or a calendar change", effect)
				}
				flags[*effect.Arguments[0].Value] = true
			}
			if !flags["story.s1."+prefix+"-rescue.completed"] || (part == "lunch" && !flags["notebook.s1.mark-chen-rivals"]) || (part == "after-work" && (!flags["story.s1.workday-two.completed"] || !flags["notebook.s1.mark-brother"] || !flags["notebook.s1.mad-angels-chi-you-men"])) {
				t.Fatal("missing rescue clue", flags)
			}
		})
	}
}

func compileHarborStory(t *testing.T, slug string) (context.Context, scriptcontent.Compilation, string) {
	t.Helper()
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
	for _, record := range records {
		if record.Slug == "story-s1-"+slug {
			source = record.SourceText
		}
	}
	if source == "" {
		t.Fatal("missing actual chapter", slug)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	compiler, err := scriptcontent.NewProcessCompiler(compilerPath)
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := compiler.Compile(ctx, slug+".yarn", source)
	if err != nil || !compiled.Valid {
		t.Fatal(err, compiled.Diagnostics)
	}
	return ctx, compiled, compilerPath
}

func TestFirstPaydayRequiresEarnedShiftAndFinalAcknowledgement(t *testing.T) {
	for _, day := range []string{"one", "two"} {
		t.Run(day, func(t *testing.T) { testWorkdayPayday(t, day) })
	}
}

func testWorkdayPayday(t *testing.T, day string) {
	chapter, amount, caption := "workday-"+day, "3000", "My first wages: 3,000 yen."
	if day == "two" {
		amount, caption = "2400", "Collected today's wages: 2,400 yen."
	}
	ctx, compiled, compilerPath := compileHarborStory(t, chapter+"-payday")
	for _, ending := range []string{"success", "cancel-motion", "cancel-ending", "missing-afternoon", "missing-attack", "already-paid"} {
		t.Run(ending, func(t *testing.T) {
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Yen: 9636,
				Flags: map[string]bool{"story.s1." + chapter + "-morning.completed": true, "story.s1." + chapter + "-afternoon.completed": ending != "missing-afternoon", "story.s1." + chapter + "-attack.completed": ending != "missing-attack", "story.s1." + chapter + "-payday.completed": ending == "already-paid"}, Progress: map[string]float64{}}}}
			bridge, err := scriptruntime.NewBridge(compilerPath)
			if err != nil {
				t.Fatal(err)
			}
			engine, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			hour := 17.0
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "MFSY"}, WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: 26}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.mfsy." + chapter + "-payday": true}}})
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
			if strings.HasPrefix(ending, "missing-") || ending == "already-paid" {
				if y.RuntimeEvent.Type != "declined" || len(repo.completed) > 0 {
					t.Fatal("unearned or repeated payday", y)
				}
				return
			}
			advance(scriptruntime.Continue())
			advance(scriptruntime.Select(y.Options[0].ID))
			if y.RuntimeEvent.Name != "play_sequence" || len(repo.completed) > 0 {
				t.Fatal("salary bypassed presentation", y)
			}
			if ending == "cancel-motion" {
				advance(scriptruntime.Cancel())
				if len(repo.completed) > 0 {
					t.Fatal("cancelled handover paid")
				}
				return
			}
			for i := 0; i < 8; i++ {
				advance(scriptruntime.Continue())
				if y.Line != nil && y.Line.Text != nil && strings.Contains(*y.Line.Text, caption) {
					break
				}
			}
			if y.Line == nil || y.Line.Text == nil || !strings.Contains(*y.Line.Text, caption) || len(repo.completed) > 0 {
				t.Fatal("wages bypassed final caption", y)
			}
			if ending == "cancel-ending" {
				advance(scriptruntime.Cancel())
				if len(repo.completed) > 0 {
					t.Fatal("cancelled final caption paid")
				}
				return
			}
			advance(scriptruntime.Continue())
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 4 {
				t.Fatal("wrong payroll settlement", y, repo.completed)
			}
			grants := 0
			for _, effect := range repo.completed {
				switch effect.Name {
				case "grant_yen":
					grants++
					if *effect.Arguments[0].Value != amount || *effect.Arguments[1].Value != "story.s1."+chapter+"-wages" {
						t.Fatal("wrong salary", effect)
					}
				case "set_flag", "set_progress":
				default:
					t.Fatal("payday awarded unrelated effects", effect)
				}
			}
			if grants != 1 {
				t.Fatal("not exactly one salary grant", grants)
			}
		})
	}
}

func TestWorkdayPhoenixVisionSavesMorningAndCommuteOnlyAfterAcknowledgement(t *testing.T) {
	ctx, compiled, compilerPath := compileHarborStory(t, "workday-one-night")
	for _, ending := range []string{"success", "cancel-dream", "stay-awake", "missing-workday", "missing-mirror", "before-evening", "already-complete"} {
		t.Run(ending, func(t *testing.T) {
			inventory := map[string]int{"phoenix_mirror": 1}
			if ending == "missing-mirror" {
				inventory = map[string]int{}
			}
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Yen: 12636, Inventory: inventory,
				Flags: map[string]bool{"story.s1.workday-one.completed": ending != "missing-workday", "story.s1.workday-one-night.completed": ending == "already-complete"}, Progress: map[string]float64{}}}}
			bridge, err := scriptruntime.NewBridge(compilerPath)
			if err != nil {
				t.Fatal(err)
			}
			engine, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			hour := 20.0
			if ending == "before-evening" {
				hour = 19.99
			}
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "JOMO"}, WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: 26}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.jomo.workday-one-night": true}}})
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
			if ending == "missing-workday" || ending == "missing-mirror" || ending == "before-evening" || ending == "already-complete" {
				if y.RuntimeEvent.Type != "declined" {
					t.Fatal("ineligible dream started", y)
				}
				return
			}
			if ending == "stay-awake" {
				advance(scriptruntime.Select(y.Options[1].ID))
				if len(repo.completed) > 0 {
					t.Fatal("declining sleep advanced the day")
				}
				return
			}
			advance(scriptruntime.Select(y.Options[0].ID))
			if y.RuntimeEvent.Name != "start_activity" || *y.RuntimeEvent.Arguments[0].Value != "s1.jomo.phoenix-vision.scene" || len(repo.completed) > 0 {
				t.Fatal("missing original Phoenix vision", y)
			}
			if ending == "cancel-dream" {
				advance(scriptruntime.Cancel())
				if len(repo.completed) > 0 {
					t.Fatal("cancelled dream advanced time or traveled")
				}
				return
			}
			advance(scriptruntime.Continue())
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 4 {
				t.Fatal("morning did not settle atomically", y, repo.completed)
			}
			counts, flags := map[string]int{}, map[string]bool{}
			for _, effect := range repo.completed {
				counts[effect.Name]++
				switch effect.Name {
				case "set_story_clock":
					if *effect.Arguments[0].Value != "1986-12-27T08:30:00Z" {
						t.Fatal("wrong next morning", effect)
					}
				case "travel_story":
					if *effect.Arguments[0].Value != "s1.work.harbor-loading-start" {
						t.Fatal("wrong commute", effect)
					}
				case "set_flag":
					flags[*effect.Arguments[0].Value] = true
				default:
					t.Fatal("dream awarded money, items or unrelated effects", effect)
				}
			}
			if counts["set_story_clock"] != 1 || counts["travel_story"] != 1 || counts["set_flag"] != 2 || !flags["story.s1.workday-one-night.completed"] || !flags["notebook.s1.workday-two-morning"] {
				t.Fatal("dream omitted a saved calendar, arrival or milestone", repo.completed)
			}
		})
	}
}

func TestSecondMorningBoardingRequiresLaterPersonalDateNotPriorRaceWin(t *testing.T) {
	ctx, compiled, compilerPath := compileHarborStory(t, "workday-two-race-entry")
	for _, scenario := range []string{"same-day", "next-day", "missing-payday-date"} {
		t.Run(scenario, func(t *testing.T) {
			date := &CalendarDate{Year: 1986, Month: 12, Day: 27}
			if scenario == "same-day" {
				date.Day = 26
			}
			progress := map[string]float64{"story.s1.workday-one.payday": float64(time.Date(1986, 12, 26, 0, 0, 0, 0, time.UTC).Unix() / 86400)}
			if scenario == "missing-payday-date" {
				progress = map[string]float64{}
			}
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Yen: 12636,
				Flags: map[string]bool{"story.s1.workday-one.completed": true, "story.s1.workday-one-race.completed": true}, Progress: progress}}}
			bridge, err := scriptruntime.NewBridge(compilerPath)
			if err != nil {
				t.Fatal(err)
			}
			engine, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			hour := 8.75
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "MFSY"}, WorldFacts{GameHour: &hour, GameDate: date, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.mfsy.workday-two-race-entry": true}}})
			if err != nil {
				t.Fatal(err)
			}
			if scenario != "next-day" {
				if y.RuntimeEvent.Type != "declined" || len(repo.completed) > 0 {
					t.Fatal("boarding ignored saved payday date", y)
				}
				return
			}
			if y.RuntimeEvent.Type != "line" || len(repo.completed) > 0 {
				t.Fatal("previous race result won or boarded day two", y)
			}
			y, err = engine.Advance(ctx, 1, 2, 91, scriptruntime.Continue())
			if err != nil {
				t.Fatal(err)
			}
			y, err = engine.Advance(ctx, 1, 2, 91, scriptruntime.Select(y.Options[0].ID))
			if err != nil {
				t.Fatal(err)
			}
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 2 {
				t.Fatal("wrong reward-free boarding", y, repo.completed)
			}
			counts := map[string]int{}
			for _, effect := range repo.completed {
				counts[effect.Name]++
				if effect.Name != "travel_story" && effect.Name != "set_flag" {
					t.Fatal("boarding awarded pay or result", effect)
				}
				if effect.Name == "travel_story" && *effect.Arguments[0].Value != "s1.work.morning-race-grid" || effect.Name == "set_flag" && *effect.Arguments[0].Value != "story.s1.workday-two-race-entry.completed" {
					t.Fatal("boarding saved the wrong destination or milestone", effect)
				}
			}
			if counts["travel_story"] != 1 || counts["set_flag"] != 1 {
				t.Fatal("boarding omitted travel or saved entry", repo.completed)
			}
		})
	}
}

func TestWorkdayWavesAllowDefensiveInputsAcrossRealisticNetworkCadences(t *testing.T) {
	for _, wave := range []string{"one", "two"} {
		for _, ms := range []int{100, 117, 133, 150} {
			a, err := newCombat("s1.mfsy.workday-two-wave-" + wave)
			if err != nil {
				t.Fatal(err)
			}
			now := time.Unix(1000, 0)
			a.respond(scriptruntime.Input{Type: "combatReady", CombatToken: a.token}, now)
			result := ""
			for seq := int64(1); seq < 1700 && result == ""; seq++ {
				now = now.Add(time.Duration(ms) * time.Millisecond)
				intent := &scriptruntime.CombatIntent{Sequence: seq}
				if seq > 4 {
					intent.Guard = true
					intent.Action = "hand"
				}
				result, err = a.respond(scriptruntime.Input{Type: "combatInput", CombatToken: a.token, Combat: intent}, now)
				if err != nil {
					t.Fatal(err)
				}
			}
			if result != "success" {
				t.Fatalf("wave %s at %dms: %s (health %d)", wave, ms, result, a.fighters[0].Health)
			}
		}
	}
}

func TestSecondWorkdayWavesNeedBothVictoriesAndAcknowledgedClue(t *testing.T) {
	ctx, compiled, compilerPath := compileHarborStory(t, "workday-two-attack")
	for _, ending := range []string{"success", "missing-quota", "decline", "cancel-first", "cancel-between", "cancel-second", "timeout-second", "cancel-ending"} {
		t.Run(ending, func(t *testing.T) {
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Yen: 12636,
				Flags: map[string]bool{"story.s1.workday-two-afternoon.completed": ending != "missing-quota"}, Progress: map[string]float64{}}}}
			bridge, err := scriptruntime.NewBridge(compilerPath)
			if err != nil {
				t.Fatal(err)
			}
			engine, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			now, hour := time.Unix(1000, 0), 14.5
			engine.now = func() time.Time { return now }
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "MFSY"}, WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: 27}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.mfsy.workday-two-attack": true}}})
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
			cancel := func() {
				t.Helper()
				advance(scriptruntime.Cancel())
				if len(repo.completed) != 0 {
					t.Fatal("cancelled waves saved a clue or wages", repo.completed)
				}
			}
			if ending == "missing-quota" {
				if y.RuntimeEvent.Type != "declined" {
					t.Fatal("unearned ambush", y)
				}
				return
			}
			advance(scriptruntime.Continue())
			if ending == "decline" {
				advance(scriptruntime.Select(y.Options[1].ID))
				if len(repo.completed) > 0 {
					t.Fatal("declined ambush settled")
				}
				return
			}
			advance(scriptruntime.Select(y.Options[0].ID))
			if y.Combat == nil || len(y.Combat.Actors) != 6 {
				t.Fatal("not five actual opponents", y)
			}
			firstToken := y.Combat.Token
			if ending == "cancel-first" {
				cancel()
				return
			}
			drive := func() {
				t.Helper()
				token := y.Combat.Token
				advance(scriptruntime.Input{Type: "combatReady", CombatToken: token})
				var last *CombatView
				for seq := int64(1); seq < 1700 && y.Combat != nil; seq++ {
					now = now.Add(100 * time.Millisecond)
					last = y.Combat
					// Use ordinary guard/jab inputs: the faster jab can interrupt a
					// crowded exchange where repeatedly winding up a kick loses.
					intent := &scriptruntime.CombatIntent{Sequence: seq, Guard: true, Action: "hand"}
					advance(scriptruntime.Input{Type: "combatInput", CombatToken: token, Combat: intent})
				}
				if y.RuntimeEvent.Type != "line" || len(repo.completed) > 0 {
					t.Fatal("real fight failed or settled without caption", y, repo.completed, last)
				}
			}
			drive()
			if ending == "cancel-between" {
				cancel()
				return
			}
			advance(scriptruntime.Continue())
			if y.Combat == nil || len(y.Combat.Actors) != 5 || y.Combat.Token == firstToken || y.Combat.Actors[0].Health != 100 {
				t.Fatal("second wave did not start fresh with four opponents/full health", y)
			}
			secondToken := y.Combat.Token
			advance(scriptruntime.Input{Type: "combatInput", CombatToken: firstToken, Combat: &scriptruntime.CombatIntent{Sequence: 999, Action: "leg"}})
			if y.Combat == nil || y.Combat.Token != secondToken || y.Combat.Ready {
				t.Fatal("stale first wave input affected the second", y)
			}
			if ending == "cancel-second" {
				cancel()
				return
			}
			if ending == "timeout-second" {
				advance(scriptruntime.Input{Type: "combatReady", CombatToken: secondToken})
				now = now.Add(4 * time.Second)
				advance(scriptruntime.Continue())
				if y.RuntimeEvent.Type != "options" || len(repo.completed) > 0 {
					t.Fatal("failed second wave settled", y)
				}
				advance(scriptruntime.Select(y.Options[0].ID))
				if y.Combat == nil || len(y.Combat.Actors) != 5 || y.Combat.Token == secondToken {
					t.Fatal("retry lost second-wave state", y)
				}
				cancel()
				return
			}
			drive()
			if ending == "cancel-ending" {
				cancel()
				return
			}
			advance(scriptruntime.Continue())
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 3 {
				t.Fatal("wrong two-wave settlement", y, repo.completed)
			}
			flags, clocks := map[string]bool{}, 0
			for _, e := range repo.completed {
				switch e.Name {
				case "set_flag":
					flags[*e.Arguments[0].Value] = true
				case "set_story_clock":
					clocks++
					if *e.Arguments[0].Value != "1986-12-27T17:00:00Z" {
						t.Fatal("wrong shift end", e)
					}
				default:
					t.Fatal("fight awarded wages or unrelated state", e)
				}
			}
			if clocks != 1 || !flags["story.s1.workday-two-attack.completed"] || !flags["notebook.s1.warehouse-seventeen-hangout"] {
				t.Fatal("missing clue/clock", repo.completed)
			}
		})
	}
}
