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

func TestHarborArrivalFilmRequiresPendingAndSettlesAfterPlayback(t *testing.T) {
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
		if r.Slug == "story-s1-harbor-bus-arrival-film" {
			source = r.SourceText
		}
	}
	if source == "" {
		t.Fatal("missing arrival film")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	compiler, err := scriptcontent.NewProcessCompiler(compilerPath)
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := compiler.Compile(ctx, "harbor-arrival-film.yarn", source)
	if err != nil || !compiled.Valid {
		t.Fatal(err, compiled.Diagnostics)
	}
	for _, scenario := range []string{"missing-pending", "already-done", "outside", "free-roam", "cancel", "complete"} {
		t.Run(scenario, func(t *testing.T) {
			state := store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Flags: map[string]bool{"story.s1.harbor-arrival-film.pending": scenario != "missing-pending", "story.s1.harbor-arrival-film.completed": scenario == "already-done"}, Progress: map[string]float64{}}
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
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "MFSY"}, WorldFacts{ActorBounds: map[string]map[string]bool{"AKIR": {"s1.mfsy.harbor-bus-arrival": scenario != "outside"}}})
			if err != nil {
				t.Fatal(err)
			}
			if scenario != "cancel" && scenario != "complete" {
				if y.RuntimeEvent.Type != "declined" {
					t.Fatal("unearned arrival began", y)
				}
				return
			}
			if y.RuntimeEvent.Name != "start_activity" || *y.RuntimeEvent.Arguments[0].Value != "s1.mfsy.harbor-bus-arrival.scene" {
				t.Fatal("wrong activity", y)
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
				if len(repo.completed) != 0 {
					t.Fatal("cancel saved arrival")
				}
				return
			}
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 1 || repo.completed[0].Name != "set_flag" || *repo.completed[0].Arguments[0].Value != "story.s1.harbor-arrival-film.completed" {
				t.Fatal("wrong settlement", y, repo.completed)
			}
		})
	}
}
