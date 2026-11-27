package scriptevent

import (
	"strconv"
	"strings"
	"testing"

	"github.com/brynnb/new-yokosuka-server/internal/dialoguestate"
	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestDobuitaEnokiRevengeStory(t *testing.T) {
	ctx, compiled, compiler := compileHarborStory(t, "enoki-revenge")
	bridge, err := scriptruntime.NewBridge(compiler)
	if err != nil {
		t.Fatal(err)
	}
	const encounter = "s1.d000.enoki-revenge"
	for _, scenario := range []string{"win", "defeat then win", "leave intro", "leave win", "missing park", "early step", "last step", "late step", "legacy harbor arrival", "legacy Goro success", "completed", "out of range", "before evening", "last minute", "too late", "rain", "snow"} {
		t.Run(scenario, func(t *testing.T) {
			bank := dialoguestate.NewStory()
			mark := func(bit int) {
				addr, err := dialoguestate.ParseValueAddress("2:" + strconv.Itoa(bit))
				if err != nil {
					t.Fatal(err)
				}
				if err := addr.Write(&bank, 1); err != nil {
					t.Fatal(err)
				}
			}
			if scenario != "missing park" {
				mark(801)
			}
			switch scenario {
			case "early step":
				mark(110)
			case "last step":
				mark(200)
			case "late step":
				mark(210)
			default:
				mark(140)
			}
			if scenario == "completed" {
				mark(851)
			}
			hour := 19.0
			date := CalendarDate{Year: 1986, Month: 12, Day: 4}
			switch scenario {
			case "before evening":
				hour = 18 + 59.0/60
			case "last minute":
				hour = 22 + 59.0/60
			case "too late":
				hour = 23
			case "rain":
				date.Day = 7
			case "snow":
				date.Day = 11
			}
			state := store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Flags: map[string]bool{}, NativeDialogue: &bank}
			if scenario == "legacy harbor arrival" {
				state.Flags["story.s1.harbor-arrival.completed"] = true
			}
			if scenario == "legacy Goro success" {
				state.Flags["story.s1.goro-harbor.completed"] = true
			}
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "enoki", VersionID: 42, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: state}}
			eng, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			bounds := map[string]map[string]bool{"AKIR": {encounter: scenario != "out of range"}}
			y, err := eng.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "D000"}, WorldFacts{GameHour: &hour, GameDate: &date, ActorBounds: bounds})
			if err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "missing park", "early step", "late step", "legacy harbor arrival", "legacy Goro success", "completed", "out of range", "before evening", "too late", "rain", "snow":
				if y.RuntimeEvent.Type != "declined" || len(repo.completed) != 0 {
					t.Fatalf("unexpected admission: %v", y.RuntimeEvent)
				}
				return
			}
			advance := func(in scriptruntime.Input) {
				t.Helper()
				y, err = eng.Advance(ctx, 1, 2, 91, in)
				if err != nil {
					t.Fatal(err)
				}
			}
			var stages []string
			lines := 0
			fights := 0
			var lastToken string
			for n := 0; n < 130; n++ {
				if y.RuntimeEvent.Type == "complete" {
					break
				}
				if len(repo.completed) != 0 {
					t.Fatal("settled before ending")
				}
				if y.Combat != nil {
					token := y.Combat.Token
					if token == lastToken || y.Combat.ID != encounter || y.Combat.Ready {
						t.Fatal("stale combat", y.Combat)
					}
					lastToken = token
					result := "success"
					if fights == 0 && scenario == "defeat then win" {
						result = "defeated"
					}
					fights++
					advance(scriptruntime.Input{Type: "combatReady", CombatToken: token})
					advance(scriptruntime.Input{Type: "combatResult", CombatToken: token, Combat: &scriptruntime.CombatResult{Outcome: result}})
					continue
				}
				if y.RuntimeEvent.Name == "play_sequence" {
					command := *y.RuntimeEvent.Arguments[0].Value
					if strings.HasSuffix(command, ".start") {
						stages = append(stages, strings.TrimSuffix(strings.TrimPrefix(command, encounter+"-"), ".start"))
					}
					if (scenario == "leave intro" && command == encounter+"-intro.finish") || (scenario == "leave win" && command == encounter+"-win.finish") {
						advance(scriptruntime.Cancel())
						if y.RuntimeEvent.Type != "cancelled" || len(repo.completed) != 0 {
							t.Fatal("cancellation settled the encounter")
						}
						return
					}
				} else if y.RuntimeEvent.Type == "line" {
					lines++
				} else {
					t.Fatal("unexpected event", y.RuntimeEvent)
				}
				advance(scriptruntime.Continue())
			}
			wantStages, wantLines := "intro,win", 13
			if scenario == "defeat then win" {
				wantStages, wantLines = "intro,defeat,intro,win", 22
			}
			if y.RuntimeEvent.Type != "complete" || strings.Join(stages, ",") != wantStages || lines != wantLines || len(repo.completed) != 2 {
				t.Fatalf("unexpected story: %v %v %d %v", y.RuntimeEvent, stages, lines, repo.completed)
			}
			seen := map[string]bool{}
			for _, effect := range repo.completed {
				seen[effect.Name+" "+*effect.Arguments[0].Value] = true
			}
			if !seen["set_flag story.s1.enoki-revenge.completed"] || !seen["set_native_value 2:851"] {
				t.Fatal(repo.completed)
			}
		})
	}
}
