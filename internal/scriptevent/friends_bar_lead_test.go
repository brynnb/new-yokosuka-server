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

func TestFriendsBarLeadSettlementAndGates(t *testing.T) {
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
		if r.Slug == "story-s1-friends-bar-lead" {
			source = r.SourceText
		}
	}
	if source == "" {
		t.Fatal("missing bar lead")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	compiler, err := scriptcontent.NewProcessCompiler(compilerPath)
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := compiler.Compile(ctx, "friends-bar-lead.yarn", source)
	if err != nil || !compiled.Valid {
		t.Fatal(err, compiled.Diagnostics)
	}
	for _, scenario := range []string{"same-day", "missing-park", "wrong-hours", "outside", "free-roam", "after-visit", "already-done", "cancel", "legacy-day", "complete"} {
		t.Run(scenario, func(t *testing.T) {
			parkDay := float64(time.Date(1986, 12, 26, 0, 0, 0, 0, time.UTC).Unix() / 86400)
			state := store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Flags: map[string]bool{"story.s1.nozomi-park-tears.completed": scenario != "missing-park", "story.s1.friends-visit.completed": scenario == "after-visit", "story.s1.friends-bar-lead.completed": scenario == "already-done"}, Progress: map[string]float64{"story.s1.nozomi-park-tears.day": parkDay}}
			if scenario == "free-roam" {
				state.PlayMode = store.FreeRoamMode
			}
			if scenario == "legacy-day" {
				delete(state.Progress, "story.s1.nozomi-park-tears.day")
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
			hour, day := 19.5, 27
			if scenario == "wrong-hours" {
				hour = 17
			}
			if scenario == "same-day" {
				day = 26
			}
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "DBYO"}, WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: day}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.dbyo.friends-lead": scenario != "outside"}}})
			if err != nil {
				t.Fatal(err)
			}
			eligible := scenario == "cancel" || scenario == "legacy-day" || scenario == "complete"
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
			if y.RuntimeEvent.Name != "play_sequence" || *y.RuntimeEvent.Arguments[0].Value != "s1.dbyo.friends-lead.start" {
				t.Fatal("missing bar stage", y)
			}
			advance(scriptruntime.Continue())
			if scenario == "cancel" {
				advance(scriptruntime.Cancel())
				if len(repo.completed) != 0 {
					t.Fatal("cancel travelled or saved progress")
				}
				return
			}
			for i := 0; i < 12; i++ {
				if y.RuntimeEvent.Type != "line" {
					t.Fatalf("missing original line %d: %+v", i, y)
				}
				advance(scriptruntime.Continue())
				if len(repo.completed) != 0 {
					t.Fatal("saved before dialogue finished")
				}
			}
			if y.RuntimeEvent.Name != "play_sequence" || *y.RuntimeEvent.Arguments[0].Value != "s1.dbyo.friends-lead.finish" {
				t.Fatal("missing bar cleanup", y)
			}
			advance(scriptruntime.Continue())
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 2 {
				t.Fatal("wrong lead settlement", y, repo.completed)
			}
			want := map[string]string{"travel_story": "s1.home.friends-visit", "set_flag": "story.s1.friends-bar-lead.completed"}
			for _, effect := range repo.completed {
				if want[effect.Name] != *effect.Arguments[0].Value {
					t.Fatal("unexpected effect", effect)
				}
				delete(want, effect.Name)
			}
			if len(want) != 0 {
				t.Fatal("missing effect", want)
			}
		})
	}
}
