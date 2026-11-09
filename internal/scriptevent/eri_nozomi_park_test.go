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

func TestEriParkLeadUsesPersonalDateAndDoesNotCompleteVisit(t *testing.T) {
	compilerPath := os.Getenv("NEW_YOKOSUKA_YARN_COMPILER")
	if compilerPath == "" {
		t.Skip("Yarn compiler required")
	}
	data, err := os.ReadFile("../officialscript/early_investigation.generated.json")
	if err != nil {
		t.Fatal(err)
	}
	var records []store.OfficialYarnImport
	if err := json.Unmarshal(data, &records); err != nil {
		t.Fatal(err)
	}
	var source string
	for _, record := range records {
		if record.Slug == "story-s1-eri-nozomi-park" {
			source = record.SourceText
		}
	}
	if source == "" {
		t.Fatal("missing Eri park lead")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	compiler, err := scriptcontent.NewProcessCompiler(compilerPath)
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := compiler.Compile(ctx, "eri-nozomi-park.yarn", source)
	if err != nil || !compiled.Valid {
		t.Fatal(err, compiled.Diagnostics)
	}
	for _, scenario := range []string{"before-date", "missing-mirror", "wrong-hours", "outside", "free-roam", "after-visit", "cancel", "complete"} {
		t.Run(scenario, func(t *testing.T) {
			state := store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Flags: map[string]bool{
				"story.s1.master-chen-mirror.completed": scenario != "missing-mirror",
				"story.s1.nozomi-park-tears.completed":  scenario == "after-visit",
			}, Progress: map[string]float64{}}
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
			hour, day := 19.5, 26
			if scenario == "wrong-hours" {
				hour = 17
			}
			if scenario == "before-date" {
				day = 25
			}
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "D000"}, WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: day}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.d000.eri-nozomi-lead": scenario != "outside"}}})
			if err != nil {
				t.Fatal(err)
			}
			eligible := scenario == "cancel" || scenario == "complete"
			if !eligible {
				if y.RuntimeEvent.Type != "declined" {
					t.Fatal("ineligible lead began", y)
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
			if y.RuntimeEvent.Name != "play_sequence" {
				t.Fatal("missing Eri stage", y)
			}
			advance(scriptruntime.Continue())
			if y.RuntimeEvent.Type != "line" {
				t.Fatal("missing original Eri dialogue", y)
			}
			if scenario == "cancel" {
				advance(scriptruntime.Cancel())
				if len(repo.completed) != 0 {
					t.Fatal("cancel saved progress")
				}
				return
			}
			for i := 0; i < 8; i++ {
				advance(scriptruntime.Continue())
				if len(repo.completed) != 0 {
					t.Fatal("dialogue saved progress early")
				}
			}
			if y.RuntimeEvent.Name != "play_sequence" {
				t.Fatal("missing Eri cleanup", y)
			}
			advance(scriptruntime.Continue())
			if y.RuntimeEvent.Type != "complete" {
				t.Fatal("lead did not complete", y)
			}
			flags := map[string]bool{}
			for _, effect := range repo.completed {
				if effect.Name != "set_flag" {
					t.Fatal("unexpected reward", effect)
				}
				flags[*effect.Arguments[0].Value] = true
			}
			if !flags["story.s1.eri-nozomi-lead.completed"] || !flags["notebook.s1.eri-nozomi-park"] || flags["story.s1.nozomi-park-tears.completed"] {
				t.Fatal("wrong lead outcomes", flags)
			}
		})
	}
}
