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

func TestNozomiParkTearsPersonalDateAndSettlement(t *testing.T) {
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
		if record.Slug == "story-s1-nozomi-park-tears" {
			source = record.SourceText
		}
	}
	if source == "" {
		t.Fatal("missing park tears script")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	compiler, err := scriptcontent.NewProcessCompiler(compilerPath)
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := compiler.Compile(ctx, "nozomi-park-tears.yarn", source)
	if err != nil || !compiled.Valid {
		t.Fatal(err, compiled.Diagnostics)
	}
	for _, scenario := range []string{"before-date", "missing-mirror", "wrong-hours", "outside", "free-roam", "already-done", "decline", "cancel", "complete-without-confession"} {
		t.Run(scenario, func(t *testing.T) {
			state := store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Flags: map[string]bool{
				"story.s1.master-chen-mirror.completed": scenario != "missing-mirror",
				"story.s1.nozomi-park-tears.completed":  scenario == "already-done",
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
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "JD00"}, WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: day}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.jd00.nozomi-park-tears": scenario != "outside"}}})
			if err != nil {
				t.Fatal(err)
			}
			eligible := scenario == "decline" || scenario == "cancel" || scenario == "complete-without-confession"
			if !eligible {
				if y.RuntimeEvent.Type != "declined" {
					t.Fatal("ineligible visit began", y)
				}
				return
			}
			if len(y.Options) != 2 {
				t.Fatalf("visit and decline must both be offered: %+v", y.Options)
			}
			advance := func(input scriptruntime.Input) {
				t.Helper()
				y, err = engine.Advance(ctx, 1, 2, 91, input)
				if err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "decline" {
				advance(scriptruntime.Select(y.Options[1].ID))
				if len(repo.completed) != 0 {
					t.Fatal("decline saved progress")
				}
				return
			}
			advance(scriptruntime.Select(y.Options[0].ID))
			for _, activity := range []string{"s1.jd00.nozomi-park-tears-1.scene", "s1.jd00.nozomi-park-tears-2.scene"} {
				if y.RuntimeEvent.Name != "start_activity" || *y.RuntimeEvent.Arguments[0].Value != activity {
					t.Fatalf("missing activity %s: %+v", activity, y.RuntimeEvent)
				}
				if len(repo.completed) != 0 {
					t.Fatal("presentation saved progress early")
				}
				if scenario == "cancel" {
					advance(scriptruntime.Cancel())
					if len(repo.completed) != 0 {
						t.Fatal("cancel saved progress")
					}
					return
				}
				advance(scriptruntime.Continue())
			}
			if y.RuntimeEvent.Type != "complete" {
				t.Fatal("did not finish both films", y)
			}
			names := map[string]bool{}
			for _, effect := range repo.completed {
				names[effect.Name] = true
			}
			for _, name := range []string{"set_story_clock", "set_progress", "set_flag"} {
				if !names[name] {
					t.Fatalf("missing atomic effect %s: %+v", name, repo.completed)
				}
			}
		})
	}
}
