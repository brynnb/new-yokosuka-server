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

func TestYamanoseFootballEligibility(t *testing.T) {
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
		if record.Slug == "story-s1-yamanose-football" {
			source = record.SourceText
		}
	}
	if source == "" {
		t.Fatal("missing football script")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	compiler, err := scriptcontent.NewProcessCompiler(compilerPath)
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := compiler.Compile(ctx, "yamanose-football.yarn", source)
	if err != nil || !compiled.Valid {
		t.Fatal(err, compiled.Diagnostics)
	}
	day := float64(time.Date(1986, 12, 4, 0, 0, 0, 0, time.UTC).Unix() / 86400)
	for _, scenario := range []string{"missing-kitten", "same-day", "next-day", "older-save", "wrong-hours", "outside", "free-roam", "already-done", "adopted"} {
		t.Run(scenario, func(t *testing.T) {
			state := store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Flags: map[string]bool{
				"story.s1.first-kitten.completed":   scenario != "missing-kitten",
				"story.s1.football.completed":       scenario == "already-done",
				"story.s1.kitten-adopted.completed": scenario == "adopted",
			}, Progress: map[string]float64{}}
			if scenario == "same-day" {
				state.Progress["story.s1.first-kitten.day"] = day
			}
			if scenario == "next-day" {
				state.Progress["story.s1.first-kitten.day"] = day - 1
			}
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
			hour := 10.0
			if scenario == "wrong-hours" {
				hour = 20
			}
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "JU00"}, WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: 4}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.ju00.football": scenario != "outside"}}})
			if err != nil {
				t.Fatal(err)
			}
			eligible := scenario == "next-day" || scenario == "older-save"
			if (y.RuntimeEvent.Type != "declined") != eligible {
				t.Fatalf("unexpected eligibility: %+v", y.RuntimeEvent)
			}
			if len(repo.completed) != 0 {
				t.Fatal("starting an encounter saved progress")
			}
		})
	}
}
