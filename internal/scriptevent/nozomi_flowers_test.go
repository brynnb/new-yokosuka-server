package scriptevent

import (
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/dialoguestate"
	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestNozomiFlowersPromiseDayAndSettlement(t *testing.T) {
	const completed = "story.s1.nozomi-flowers.completed"
	const activity = "s1.jomo.nozomi-flowers.scene"
	ctx, compiled, compilerPath := compileHarborStory(t, "nozomi-flowers")
	bridge, err := scriptruntime.NewBridge(compilerPath)
	if err != nil {
		t.Fatal(err)
	}
	promiseDay := float64(time.Date(1986, 12, 8, 0, 0, 0, 0, time.UTC).Unix() / 86400)
	for _, scenario := range []string{"before-promise", "yesterday", "tomorrow", "missing-date", "outside", "free-roam", "already-seen", "morning-call", "native-924", "native-380", "cancel", "complete"} {
		t.Run(scenario, func(t *testing.T) {
			snapshot := dialoguestate.NewStory()
			for _, address := range []string{"924", "380"} {
				if scenario == "native-"+address {
					bit, err := dialoguestate.ParseValueAddress("2:" + address)
					if err != nil {
						t.Fatal(err)
					}
					if err := bit.Write(&snapshot, 1); err != nil {
						t.Fatal(err)
					}
				}
			}
			state := store.CharacterScriptState{NativeDialogue: &snapshot,
				PlayMode: store.StoryMode, OpeningCompleted: true,
				Flags: map[string]bool{
					"story.s1.boat-ticket-collection.completed": scenario != "before-promise",
					"story.s1.jimmy-morning-call.completed":     scenario == "morning-call",
					completed:                                   scenario == "already-seen",
				},
				Progress: map[string]float64{"story.s1.jimmy-promise.day": promiseDay},
			}
			date := CalendarDate{Year: 1986, Month: 12, Day: 8}
			switch scenario {
			case "yesterday":
				date.Day--
			case "tomorrow":
				date.Day++
			case "missing-date":
				delete(state.Progress, "story.s1.jimmy-promise.day")
			case "free-roam":
				state.PlayMode = store.FreeRoamMode
			}
			repo := &memoryRepository{record: store.PublishedScriptEvent{
				RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: state,
			}}
			engine, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			facts := WorldFacts{GameDate: &date, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.jomo.nozomi-flowers": scenario != "outside"}}}
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "JOMO"}, facts)
			if err != nil {
				t.Fatal(err)
			}
			if len(repo.completed) != 0 {
				t.Fatal("scene wrote progress on entry")
			}
			if scenario != "cancel" && scenario != "complete" {
				if y.RuntimeEvent.Type != "declined" {
					t.Fatalf("ineligible entry: %+v", y)
				}
				return
			}
			if y.RuntimeEvent.Name != "start_activity" || len(y.RuntimeEvent.Arguments) != 1 || y.RuntimeEvent.Arguments[0].Value == nil || *y.RuntimeEvent.Arguments[0].Value != activity {
				t.Fatalf("expected the altar film: %+v", y)
			}
			if scenario == "cancel" {
				if _, err = engine.Advance(ctx, 1, 2, 91, scriptruntime.Cancel()); err != nil {
					t.Fatal(err)
				}
				if !repo.cancelled || len(repo.completed) != 0 {
					t.Fatal("cancelled film settled")
				}
				return
			}
			y, err = engine.Advance(ctx, 1, 2, 91, scriptruntime.Continue())
			if err != nil {
				t.Fatal(err)
			}
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 2 {
				t.Fatalf("unexpected effects: %+v", repo.completed)
			}
			native := repo.completed[0]
			if native.Name != "set_native_value" || len(native.Arguments) != 2 || *native.Arguments[0].Value != "2:924" || *native.Arguments[1].Value != "1" {
				t.Fatalf("unexpected native settlement: %+v", native)
			}
			effect := repo.completed[1]
			if effect.Name != "set_flag" || len(effect.Arguments) == 0 || effect.Arguments[0].Value == nil || *effect.Arguments[0].Value != completed {
				t.Fatalf("unexpected settlement: %+v", effect)
			}
		})
	}
}
