package scriptevent

import (
	"fmt"
	"testing"

	"github.com/brynnb/new-yokosuka-server/internal/dialoguestate"
	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestYamagishiMirrorOriginalWindowAndReceipt(t *testing.T) {
	const bound = "s1.jd00.yamagishi-mirror"
	ctx, compiled, compiler := compileHarborStory(t, "yamagishi-mirror")
	bridge, err := scriptruntime.NewBridge(compiler)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		hour    float64
		item    bool
		bits    []int
		decline bool
	}{
		{"opens at 0830", 8.5, true, nil, false},
		{"last minute with native ownership", 18.99, false, []int{290, 380}, false},
		{"before opening", 8.49, true, nil, true},
		{"closed at 1900", 19, true, nil, true},
		{"no mirror", 12, false, nil, true},
		{"source step 192", 12, true, []int{390}, true},
		{"source step 193", 12, true, []int{395}, true},
		{"later source chapter", 12, true, []int{400}, true},
		{"already inspected", 12, true, []int{817}, true},
		{"legacy arcade receipt", 12, true, nil, true},
		{"outside park", 12, true, nil, true},
		{"actor absent", 12, true, nil, true},
		{"decline offer", 12, true, nil, false},
		{"cancel film", 12, true, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snapshot := dialoguestate.NewStory()
			for _, bit := range tc.bits {
				address, err := dialoguestate.ParseValueAddress(fmt.Sprintf("2:%d", bit))
				if err != nil {
					t.Fatal(err)
				}
				if err = address.Write(&snapshot, 1); err != nil {
					t.Fatal(err)
				}
			}
			state := store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, NativeDialogue: &snapshot, Flags: map[string]bool{"story.s1.chai-arcade.completed": tc.name == "legacy arcade receipt"}, Inventory: map[string]int{}}
			if tc.item {
				state.Inventory["phoenix_mirror"] = 1
			}
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: state}}
			engine, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "talk", Area: "JD00", Actor: "YAMA"}, WorldFacts{GameHour: &tc.hour, ActorPresence: map[string]bool{"YAMA": tc.name != "actor absent"}, ActorBounds: map[string]map[string]bool{"AKIR": {bound: tc.name != "outside park"}}})
			if err != nil {
				t.Fatal(err)
			}
			if tc.decline {
				if y.RuntimeEvent.Type != "declined" || len(repo.completed) > 0 {
					t.Fatalf("ineligible route %s", y.RuntimeEvent.Type)
				}
				return
			}
			if y.RuntimeEvent.Type != "options" || len(y.Options) != 2 {
				t.Fatalf("missing invitation: %v", y.RuntimeEvent)
			}
			choice := 0
			if tc.name == "decline offer" {
				choice = 1
			}
			y, err = engine.Advance(ctx, 1, 2, 91, scriptruntime.Select(y.Options[choice].ID))
			if err != nil {
				t.Fatal(err)
			}
			if choice == 1 {
				if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 0 {
					t.Fatalf("declined offer %v", repo.completed)
				}
				return
			}
			if len(repo.completed) != 0 || len(y.RuntimeEvent.Arguments) != 1 || *y.RuntimeEvent.Arguments[0].Value != bound+".scene" {
				t.Fatalf("expected native film before settlement: %v", y.RuntimeEvent)
			}
			input := scriptruntime.Continue()
			if tc.name == "cancel film" {
				input = scriptruntime.Cancel()
			}
			y, err = engine.Advance(ctx, 1, 2, 91, input)
			if err != nil {
				t.Fatal(err)
			}
			if tc.name == "cancel film" {
				if len(repo.completed) != 0 || !repo.cancelled {
					t.Fatal("cancel saved a receipt")
				}
				return
			}
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 2 {
				t.Fatalf("unexpected completion: %v", repo.completed)
			}
			first, last := repo.completed[0], repo.completed[1]
			if first.Name != "set_native_value" || *first.Arguments[0].Value != "2:817" || last.Name != "set_flag" || *last.Arguments[0].Value != "story.s1.yamagishi-mirror.completed" {
				t.Fatalf("unexpected writes: %v", repo.completed)
			}
		})
	}
}
