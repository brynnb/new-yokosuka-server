package scriptevent

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/dialoguestate"
	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

// Compile the actual authored content and exercise its consequential gates
// through the normal engine. Presentation acknowledgements cannot pay wages.
func TestHarborHiringCalendarAndSettlement(t *testing.T) {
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
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	compiler, err := scriptcontent.NewProcessCompiler(compilerPath)
	if err != nil {
		t.Fatal(err)
	}
	promise := "story.s1.harbor-job-promise.day"
	day := float64(time.Date(1986, 12, 24, 0, 0, 0, 0, time.UTC).Unix() / 86400)
	for _, chapter := range []struct {
		id, prerequisite, notebook string
		activities                 []string
	}{
		{"goro-job-lead", "story.s1.jimmy-interrogation.completed", "notebook.s1.harbor-job-promise", []string{"goro-job-lead"}},
		{"goro-job-appointment", "story.s1.goro-job-lead.completed", "notebook.s1.alpha-trading-appointment", []string{"goro-job-appointment"}},
		{"harbor-job-hiring", "story.s1.goro-job-appointment.completed", "notebook.s1.harbor-job-training", []string{"yada-job-interview", "mark-job-introduction"}},
	} {
		var source string
		for _, d := range definitions {
			if d.Slug == "story-s1-"+chapter.id {
				source = d.SourceText
			}
		}
		if source == "" {
			t.Fatal("missing chapter", chapter.id)
		}
		compiled, err := compiler.Compile(ctx, chapter.id+".yarn", source)
		if err != nil || !compiled.Valid {
			t.Fatal(err, compiled.Diagnostics)
		}
		scenarios := []string{"success", "cancel-first", "missing-prerequisite", "wrong-bounds", "outside-hours", "already-complete", "free-roam"}
		if chapter.id == "goro-job-appointment" {
			scenarios = append(scenarios, "same-day", "missing-day", "late-day")
		}
		if chapter.id == "harbor-job-hiring" {
			scenarios = append(scenarios, "decline", "cancel-second")
		}
		for _, scenario := range scenarios {
			t.Run(chapter.id+"/"+scenario, func(t *testing.T) {
				done := "story.s1." + chapter.id + ".completed"
				snapshot := dialoguestate.NewStory()
				state := store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Yen: 9636, NativeDialogue: &snapshot,
					Flags:    map[string]bool{chapter.prerequisite: scenario != "missing-prerequisite", done: scenario == "already-complete"},
					Progress: map[string]float64{promise: day - 1}, Inventory: map[string]int{"phoenix_mirror": 1}}
				if scenario == "free-roam" {
					state.PlayMode = store.FreeRoamMode
				}
				if scenario == "same-day" {
					state.Progress[promise] = day
				}
				if scenario == "missing-day" {
					delete(state.Progress, promise)
				}
				if scenario == "late-day" {
					state.Progress[promise] = day - 5
				}
				repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: state}}
				bridge, e := scriptruntime.NewBridge(compilerPath)
				if e != nil {
					t.Fatal(e)
				}
				engine, e := New(repo, bridge)
				if e != nil {
					t.Fatal(e)
				}
				hour := 14.5
				if scenario == "outside-hours" {
					hour = 7
				}
				facts := WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: 24}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.mfsy." + chapter.id: scenario != "wrong-bounds"}}}
				y, e := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "MFSY"}, facts)
				if e != nil {
					t.Fatal(e)
				}
				gated := scenario == "missing-prerequisite" || scenario == "wrong-bounds" || scenario == "outside-hours" || scenario == "already-complete" || scenario == "free-roam" || scenario == "same-day" || scenario == "missing-day"
				if gated {
					if y.RuntimeEvent.Type != "declined" || len(repo.completed) > 0 {
						t.Fatal("ineligible chapter started", y)
					}
					return
				}
				advance := func(input scriptruntime.Input) {
					t.Helper()
					y, e = engine.Advance(ctx, 1, 2, 91, input)
					if e != nil {
						t.Fatal(e)
					}
				}
				if chapter.id == "harbor-job-hiring" {
					if y.RuntimeEvent.Type != "options" {
						t.Fatal("missing hiring choice", y)
					}
					if scenario == "decline" {
						advance(scriptruntime.Select(y.Options[1].ID))
						if len(repo.completed) > 0 || y.RuntimeEvent.Type != "complete" {
							t.Fatal("decline hired player", y)
						}
						return
					}
					advance(scriptruntime.Select(y.Options[0].ID))
				}
				for i, activity := range chapter.activities {
					if len(repo.completed) > 0 || y.RuntimeEvent.Name != "start_activity" || *y.RuntimeEvent.Arguments[0].Value != "s1.mfsy."+activity+".scene" {
						t.Fatal("wrong activity or premature settlement", y, repo.completed)
					}
					if (scenario == "cancel-first" && i == 0) || (scenario == "cancel-second" && i == 1) {
						advance(scriptruntime.Cancel())
						if !repo.cancelled || len(repo.completed) > 0 {
							t.Fatal("cancelled hiring settled")
						}
						return
					}
					advance(scriptruntime.Continue())
				}
				if y.RuntimeEvent.Type != "complete" {
					t.Fatal("chapter did not finish", y)
				}
				want := []string{"set_flag " + done, "set_flag " + chapter.notebook}
				if chapter.id == "goro-job-lead" {
					want = append([]string{
						"set_native_value 2:410 1",
						"set_progress " + promise + " " + strconv.FormatFloat(day, 'g', -1, 64),
					}, want...)
				}
				var got []string
				for _, effect := range repo.completed {
					fields := []string{effect.Name}
					for _, arg := range effect.Arguments {
						if arg.Value == nil {
							t.Fatalf("chapter effect %s has an unresolved argument", effect.Name)
						}
						fields = append(fields, *arg.Value)
					}
					got = append(got, strings.Join(fields, " "))
				}
				if !slices.Equal(got, want) {
					t.Fatalf("chapter effects %v; want %v", got, want)
				}
			})
		}
	}
}
