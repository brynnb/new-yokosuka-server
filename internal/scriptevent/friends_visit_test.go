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

func TestFriendsVisitPersonalDayAndSettlement(t *testing.T) {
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
	for _, r := range records {
		if r.Slug == "story-s1-friends-visit" {
			source = r.SourceText
		}
	}
	if source == "" {
		t.Fatal("missing friends visit")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	compiler, err := scriptcontent.NewProcessCompiler(compilerPath)
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := compiler.Compile(ctx, "friends-visit.yarn", source)
	if err != nil || !compiled.Valid {
		t.Fatal(err, compiled.Diagnostics)
	}
	for _, scenario := range []string{"same-day", "missing-park", "wrong-hours", "outside", "free-roam", "already-done", "decline", "cancel-first", "cancel-second", "legacy-day", "complete"} {
		t.Run(scenario, func(t *testing.T) {
			parkDay := float64(time.Date(1986, 12, 26, 0, 0, 0, 0, time.UTC).Unix() / 86400)
			state := store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Flags: map[string]bool{
				"story.s1.nozomi-park-tears.completed": scenario != "missing-park", "story.s1.friends-visit.completed": scenario == "already-done",
			}, Progress: map[string]float64{"story.s1.nozomi-park-tears.day": parkDay}}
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
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "JOMO"}, WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: day}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.jomo.friends-visit": scenario != "outside"}}})
			if err != nil {
				t.Fatal(err)
			}
			eligible := scenario == "decline" || scenario == "cancel-first" || scenario == "cancel-second" || scenario == "legacy-day" || scenario == "complete"
			if !eligible {
				if y.RuntimeEvent.Type != "declined" {
					t.Fatal("ineligible visit began", y)
				}
				return
			}
			if len(y.Options) != 2 {
				t.Fatal("missing visit choice", y.Options)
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
			for index, activity := range []string{"s1.jomo.friends-visit-arrival.scene", "s1.jomo.friends-visit-departure.scene"} {
				if y.RuntimeEvent.Name != "start_activity" || *y.RuntimeEvent.Arguments[0].Value != activity {
					t.Fatal("wrong film", y.RuntimeEvent)
				}
				if len(repo.completed) != 0 {
					t.Fatal("saved before both films finished")
				}
				if (scenario == "cancel-first" && index == 0) || (scenario == "cancel-second" && index == 1) {
					advance(scriptruntime.Cancel())
					if len(repo.completed) != 0 {
						t.Fatal("cancel saved progress")
					}
					return
				}
				advance(scriptruntime.Continue())
			}
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 1 || repo.completed[0].Name != "set_flag" || *repo.completed[0].Arguments[0].Value != "story.s1.friends-visit.completed" {
				t.Fatal("wrong settlement", repo.completed, y)
			}
		})
	}
}
