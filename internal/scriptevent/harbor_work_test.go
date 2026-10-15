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

func TestNozomiPhotographsSaveChoiceOnlyAfterTheOriginalContinuation(t *testing.T) {
	ctx, compiled, compilerPath := compileHarborStory(t, "nozomi-photos")
	for _, scenario := range []string{"apart", "together", "cancel-intro", "cancel-ending", "missing-morning", "before-lunch", "free-roam", "already-complete"} {
		t.Run(scenario, func(t *testing.T) {
			mode := store.StoryMode
			if scenario == "free-roam" {
				mode = store.FreeRoamMode
			}
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines,
				State: store.CharacterScriptState{PlayMode: mode, OpeningCompleted: true, Yen: 15036, Flags: map[string]bool{"story.s1.workday-three-morning.completed": scenario != "missing-morning", "story.s1.nozomi-photos.completed": scenario == "already-complete"}, Progress: map[string]float64{}}}}
			bridge, err := scriptruntime.NewBridge(compilerPath)
			if err != nil {
				t.Fatal(err)
			}
			engine, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			hour := 12.0
			if scenario == "before-lunch" {
				hour = 11.99
			}
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "MFSY"}, WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: 28}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.mfsy.nozomi-photos": true}}})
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
			if scenario == "missing-morning" || scenario == "before-lunch" || scenario == "free-roam" || scenario == "already-complete" {
				if y.RuntimeEvent.Type != "declined" || len(repo.completed) > 0 {
					t.Fatal("ineligible photo meeting started", y)
				}
				return
			}
			if y.RuntimeEvent.Name != "start_activity" || *y.RuntimeEvent.Arguments[0].Value != "s1.mfsy.nozomi-photo-intro.scene" {
				t.Fatal("missing picture-taking film", y)
			}
			if scenario == "cancel-intro" {
				advance(scriptruntime.Cancel())
				if len(repo.completed) > 0 {
					t.Fatal("cancelled introduction saved a photo")
				}
				return
			}
			advance(scriptruntime.Continue())
			if y.RuntimeEvent.Type != "options" || len(y.Options) != 2 || len(repo.completed) > 0 {
				t.Fatal("missing real photo choice", y)
			}
			choice := 0
			if scenario == "together" {
				choice = 1
			}
			advance(scriptruntime.Select(y.Options[choice].ID))
			if y.RuntimeEvent.Name != "start_activity" || *y.RuntimeEvent.Arguments[0].Value != "s1.mfsy.nozomi-photo-ending.scene" || len(repo.completed) > 0 {
				t.Fatal("choice bypassed original continuation", y)
			}
			if scenario == "cancel-ending" {
				advance(scriptruntime.Cancel())
				if len(repo.completed) > 0 {
					t.Fatal("cancelled continuation saved a choice")
				}
				return
			}
			advance(scriptruntime.Continue())
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 3 {
				t.Fatal("wrong photo settlement", y, repo.completed)
			}
			flags := map[string]bool{}
			for _, effect := range repo.completed {
				if effect.Name != "set_flag" {
					t.Fatal("photo meeting changed economy, inventory or calendar", effect)
				}
				flags[*effect.Arguments[0].Value] = true
			}
			selected, other := "apart", "together"
			if choice == 1 {
				selected, other = other, selected
			}
			if !flags["story.s1.nozomi-photos.completed"] || !flags["notebook.s1.nozomi-photos"] || !flags["story.s1.nozomi-photo."+selected] || flags["story.s1.nozomi-photo."+other] {
				t.Fatal("wrong saved photo choice", flags)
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

func TestPaydaysRequireEarnedShiftAndFinalAcknowledgement(t *testing.T) {
	for _, day := range []string{"one", "two", "three", "four", "five"} {
		t.Run(day, func(t *testing.T) { testWorkdayPayday(t, day) })
	}
}

func TestFourthLunchWarningUsesEarnedMorningAndAcknowledgedDialogue(t *testing.T) {
	ctx, compiled, compilerPath := compileHarborStory(t, "workday-four-spying")
	for _, ending := range []string{"success", "opening-boundary", "missing-morning", "missing-charlie", "before-lunch-walk", "after-lunch", "wrong-bounds", "free-roam", "opening-incomplete", "already-complete", "cancel-staging", "cancel-first-line", "cancel-last-line", "cancel-release"} {
		t.Run(ending, func(t *testing.T) {
			flags := map[string]bool{"story.s1.workday-four-morning.completed": ending != "missing-morning", "story.s1.charlie-harbor.completed": ending != "missing-charlie", "story.s1.workday-four-spying.completed": ending == "already-complete"}
			mode := store.StoryMode
			if ending == "free-roam" {
				mode = store.FreeRoamMode
			}
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: store.CharacterScriptState{PlayMode: mode, OpeningCompleted: ending != "opening-incomplete", Yen: 17436, Flags: flags}}}
			bridge, err := scriptruntime.NewBridge(compilerPath)
			if err != nil {
				t.Fatal(err)
			}
			engine, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			hour := 13.0
			switch ending {
			case "opening-boundary":
				hour = 12.75
			case "before-lunch-walk":
				hour = 12.749
			case "after-lunch":
				hour = 14
			}
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "MFSY"}, WorldFacts{GameHour: &hour, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.mfsy.workday-four-spying": ending != "wrong-bounds"}}})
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
			if strings.HasPrefix(ending, "missing-") || ending == "before-lunch-walk" || ending == "after-lunch" || ending == "wrong-bounds" || ending == "free-roam" || ending == "opening-incomplete" || ending == "already-complete" {
				if y.RuntimeEvent.Type != "declined" || len(repo.completed) > 0 {
					t.Fatal("ineligible warning started", y)
				}
				return
			}
			for step := 0; step < 8; step++ {
				// Start tableau, six original lines, release tableau. None may
				// grant a clue before the final presentation acknowledgement.
				if len(repo.completed) != 0 {
					t.Fatal("early clue", step, repo.completed)
				}
				if step == 0 || step == 7 {
					if y.RuntimeEvent.Name != "play_sequence" {
						t.Fatal("missing owned staging", y)
					}
				} else if y.Line == nil {
					t.Fatal("missing original voice line", step, y)
				}
				cancel := (ending == "cancel-staging" && step == 0) || (ending == "cancel-first-line" && step == 1) || (ending == "cancel-last-line" && step == 6) || (ending == "cancel-release" && step == 7)
				if cancel {
					advance(scriptruntime.Cancel())
					if len(repo.completed) != 0 {
						t.Fatal("cancelled warning settled", repo.completed)
					}
					return
				}
				advance(scriptruntime.Continue())
			}
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 2 {
				t.Fatal("wrong warning settlement", y, repo.completed)
			}
			want := map[string]bool{"story.s1.workday-four-spying.completed": true, "notebook.s1.harbor-spying": true}
			for _, effect := range repo.completed {
				if effect.Name != "set_flag" || !want[*effect.Arguments[0].Value] {
					t.Fatal("warning granted unrelated outcome", effect)
				}
				delete(want, *effect.Arguments[0].Value)
			}
			if len(want) != 0 {
				t.Fatal("missing warning effects", want)
			}
		})
	}
}

func testWorkdayPayday(t *testing.T, day string) {
	chapter, amount, caption := "workday-"+day, "3000", "My first wages: 3,000 yen."
	if day != "one" {
		amount, caption = "2400", "Collected today's wages: 2,400 yen."
	}
	if day == "five" {
		amount, caption = "3000", "Collected today's wages: 3,000 yen."
	}
	ctx, compiled, compilerPath := compileHarborStory(t, chapter+"-payday")
	for _, ending := range []string{"success", "cancel-motion", "cancel-ending", "missing-afternoon", "missing-story-beat", "already-paid"} {
		t.Run(ending, func(t *testing.T) {
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Yen: 9636,
				Flags: map[string]bool{"story.s1." + chapter + "-morning.completed": true, "story.s1." + chapter + "-afternoon.completed": ending != "missing-afternoon", "story.s1." + chapter + "-attack.completed": (day == "one" || day == "two") && ending != "missing-story-beat", "story.s1.nozomi-photos.completed": day == "three" && ending != "missing-story-beat", "story.s1.goro-trap.completed": day == "four" && ending != "missing-story-beat", "story.s1." + chapter + "-payday.completed": ending == "already-paid"}, Progress: map[string]float64{}}}}
			repo.record.State.Flags["story.s1.sailor-chase.completed"] = day == "five" && ending != "missing-story-beat"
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

func TestWorkingNightsSaveMorningAndCommuteOnlyAfterAcknowledgement(t *testing.T) {
	for _, day := range []string{"one", "two", "three", "four"} {
		t.Run(day, func(t *testing.T) { testWorkingNight(t, day) })
	}
}

func testWorkingNight(t *testing.T, day string) {
	t.Helper()
	chapter, next, dateDay := "workday-"+day, "workday-two", 26
	if day == "two" {
		next, dateDay = "workday-three", 27
	} else if day == "three" {
		next, dateDay = "workday-four", 28
	} else if day == "four" {
		next, dateDay = "workday-five", 29
	}
	ordinary := day == "two" || day == "four"
	ctx, compiled, compilerPath := compileHarborStory(t, chapter+"-night")
	endings := []string{"success", "cancel-presentation", "stay-awake", "missing-workday", "before-evening", "already-complete", "already-raced"}
	if day == "one" {
		endings = append(endings, "missing-mirror")
	}
	if day == "four" {
		endings = append(endings, "missing-long-zha")
	}
	for _, ending := range endings {
		t.Run(ending, func(t *testing.T) {
			inventory := map[string]int{"phoenix_mirror": 1}
			if ending == "missing-mirror" {
				inventory = map[string]int{}
			}
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Yen: 12636, Inventory: inventory,
				Flags: map[string]bool{"story.s1." + chapter + ".completed": ending != "missing-workday", "story.s1." + chapter + "-night.completed": ending == "already-complete"}, Progress: map[string]float64{}}}}
			repo.record.State.Flags["story.s1."+next+"-race.completed"] = ending == "already-raced"
			if day == "three" {
				repo.record.State.Flags["story.s1.charlie-harbor.completed"] = true
			}
			if day == "four" {
				repo.record.State.Flags["story.s1.mark-long-zha.completed"] = ending != "missing-long-zha"
			}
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
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "JOMO"}, WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: dateDay}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.jomo." + chapter + "-night": true}}})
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
			if ending == "missing-workday" || ending == "missing-mirror" || ending == "missing-long-zha" || ending == "before-evening" || ending == "already-complete" || ending == "already-raced" {
				if y.RuntimeEvent.Type != "declined" {
					t.Fatal("ineligible dream started", y)
				}
				return
			}
			if ordinary {
				advance(scriptruntime.Continue())
			}
			if ending == "stay-awake" {
				advance(scriptruntime.Select(y.Options[1].ID))
				if len(repo.completed) > 0 {
					t.Fatal("declining sleep advanced the day")
				}
				return
			}
			advance(scriptruntime.Select(y.Options[0].ID))
			dream := "s1.jomo.phoenix-vision.scene"
			if day == "three" {
				dream = "s1.jomo.lan-di-dream.scene"
			}
			if !ordinary && (y.RuntimeEvent.Name != "start_activity" || *y.RuntimeEvent.Arguments[0].Value != dream || len(repo.completed) > 0) {
				t.Fatal("missing original dream", y)
			}
			if ordinary && (y.RuntimeEvent.Type != "line" || len(repo.completed) > 0) {
				t.Fatal("ordinary sleep bypassed final acknowledgement", y)
			}
			if ending == "cancel-presentation" {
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
					if *effect.Arguments[0].Value != time.Date(1986, 12, dateDay+1, 8, 30, 0, 0, time.UTC).Format(time.RFC3339) {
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
			if counts["set_story_clock"] != 1 || counts["travel_story"] != 1 || counts["set_flag"] != 2 || !flags["story.s1."+chapter+"-night.completed"] || !flags["notebook.s1."+next+"-morning"] {
				t.Fatal("dream omitted a saved calendar, arrival or milestone", repo.completed)
			}
		})
	}
}

func TestLaterMorningBoardingRequiresCompletedPreviousDayNotPriorRaceWin(t *testing.T) {
	for _, day := range []string{"two", "three", "four", "five"} {
		t.Run(day, func(t *testing.T) { testLaterMorningBoarding(t, day) })
	}
}

func testLaterMorningBoarding(t *testing.T, day string) {
	t.Helper()
	chapter, previous, dateKey, sourceDay := "workday-"+day, "workday-one", "story.s1.workday-one.payday", 26
	if day == "three" {
		previous, dateKey, sourceDay = "workday-two", "story.s1.workday-two.finished", 27
	} else if day == "four" {
		previous, dateKey, sourceDay = "workday-three", "story.s1.workday-three.finished", 28
	} else if day == "five" {
		previous, dateKey, sourceDay = "workday-four", "story.s1.workday-four.finished", 29
	}
	ctx, compiled, compilerPath := compileHarborStory(t, chapter+"-race-entry")
	for _, scenario := range []string{"same-day", "next-day", "missing-payday-date"} {
		t.Run(scenario, func(t *testing.T) {
			date := &CalendarDate{Year: 1986, Month: 12, Day: sourceDay + 1}
			if scenario == "same-day" {
				date.Day = sourceDay
			}
			progress := map[string]float64{dateKey: float64(time.Date(1986, 12, sourceDay, 0, 0, 0, 0, time.UTC).Unix() / 86400)}
			if scenario == "missing-payday-date" {
				progress = map[string]float64{}
			}
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Yen: 12636,
				Flags: map[string]bool{"story.s1." + previous + ".completed": true, "story.s1." + previous + "-race.completed": true}, Progress: progress}}}
			bridge, err := scriptruntime.NewBridge(compilerPath)
			if err != nil {
				t.Fatal(err)
			}
			engine, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			hour := 8.75
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "MFSY"}, WorldFacts{GameHour: &hour, GameDate: date, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.mfsy." + chapter + "-race-entry": true}}})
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
				if effect.Name == "travel_story" && *effect.Arguments[0].Value != "s1.work.morning-race-grid" || effect.Name == "set_flag" && *effect.Arguments[0].Value != "story.s1."+chapter+"-race-entry.completed" {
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
