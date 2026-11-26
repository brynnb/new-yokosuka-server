package scriptevent

import (
	"context"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/dialoguestate"
	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestNativeStateRequiresSnapshotAndIsolatesStagedChanges(t *testing.T) {
	query := scriptruntime.Event{Name: "native_value", Arguments: []scriptcontent.CompiledArgument{staticString("2:832")}}
	missing := eventState{}
	if _, err := missing.resolveQuery(query); err == nil {
		t.Fatal("missing snapshot read as zero")
	}
	snapshot := dialoguestate.NewStory()
	snapshot.Revision = 12
	source := store.CharacterScriptState{NativeDialogue: &snapshot}
	state := eventState{CharacterScriptState: cloneState(source)}
	for sequence, value := range []string{"1", "0", "1"} {
		if err := state.stage(scriptruntime.Event{Sequence: sequence + 1, Name: "set_native_value", Arguments: []scriptcontent.CompiledArgument{staticString("2:832"), {Type: "number", IsStatic: true, Value: &value}}}); err != nil {
			t.Fatal(err)
		}
		got, err := state.resolveQuery(query)
		if err != nil || got.Value != value {
			t.Fatalf("staged read=%#v err=%v", got, err)
		}
	}
	if source.NativeDialogue.State.Banks.Bank2[104] != 0 || source.NativeDialogue.Revision != 12 {
		t.Fatal("staging mutated source")
	}
	state.committed(5)
	if state.NativeDialogue.Revision != 13 || state.Revision != 5 {
		t.Fatal("receipt did not advance exactly once")
	}
	invalid := "2"
	if err := state.stage(scriptruntime.Event{Name: "set_native_value", Arguments: []scriptcontent.CompiledArgument{staticString("2:832"), {Type: "number", IsStatic: true, Value: &invalid}}}); err == nil || len(state.effects) != 3 {
		t.Fatal("invalid write was staged")
	}
	if err := ValidatePreviewFixture(PreviewFixture{NativeDialogue: &dialoguestate.Snapshot{}}); err == nil {
		t.Fatal("accepted incomplete native preview")
	}
}

func TestOfficialEngineNativeBankReadAfterWriteAndReceipt(t *testing.T) {
	path := os.Getenv("NEW_YOKOSUKA_YARN_COMPILER")
	if path == "" {
		t.Skip("NEW_YOKOSUKA_YARN_COMPILER is not set")
	}
	compiler, err := scriptcontent.NewProcessCompiler(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	compiled, err := compiler.Compile(ctx, "native-state.yarn", `title: Start
---
<<if native_value("2:832") == 0>>
<<set_native_value "2:832" 1>>
<<set_native_value "4:31" 255>>
<<set_native_value "01c7:2" 1>>
<<grant_yen 500 "native state test">>
<<if native_value("2:832") == 1 && native_value("4:31") == 255 && native_value("01c7:2") == 1>>
Ryo: The staged native values are available.
<<endif>>
<<endif>>
<<complete>>
===
`)
	if err != nil || !compiled.Valid {
		t.Fatalf("compile=%#v err=%v", compiled.Diagnostics, err)
	}
	snapshot := dialoguestate.NewStory()
	snapshot.Revision = 9
	repository := &memoryRepository{record: store.PublishedScriptEvent{
		RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines,
		State: store.CharacterScriptState{Revision: 2, Yen: 2000, NativeDialogue: &snapshot},
	}}
	bridge, err := scriptruntime.NewBridge(path)
	if err != nil {
		t.Fatal(err)
	}
	engine, err := New(repository, bridge)
	if err != nil {
		t.Fatal(err)
	}
	var settlements []Settlement
	engine.SetCommitObserver(func(value Settlement) { settlements = append(settlements, value) })
	yield, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "talk", Area: "JOMO", Actor: "INE_"}, WorldFacts{})
	if err != nil || yield.RuntimeEvent.Type != "line" {
		t.Fatalf("start=%#v err=%v", yield, err)
	}
	if len(repository.completed) != 0 || len(settlements) != 0 || snapshot.State.Banks.Bank2[104] != 0 {
		t.Fatal("unsettled state escaped")
	}
	yield, err = engine.Advance(ctx, 1, 2, yield.RunID, scriptruntime.Continue())
	if err != nil || yield.RuntimeEvent.Type != "complete" || yield.State == nil {
		t.Fatalf("completion=%#v err=%v", yield, err)
	}
	if yield.State.Yen != 2500 || yield.State.NativeDialogue.Revision != 10 || yield.State.NativeDialogue.State.Banks.Bank2[104] != 1 || yield.State.NativeDialogue.GameState.SceneParameters[2] != 1 || len(repository.completed) != 4 {
		t.Fatalf("receipt=%#v effects=%#v", yield.State, repository.completed)
	}
	if len(settlements) != 1 || !reflect.DeepEqual(settlements[0].State, *yield.State) {
		t.Fatalf("durable notification differs from terminal state: %#v", settlements)
	}
	// A second visit evaluates the committed native bit, not a named shadow flag.
	repository.record.State = cloneState(*yield.State)
	repository.completed = nil
	yield, err = engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "talk", Area: "JOMO", Actor: "INE_"}, WorldFacts{})
	if err != nil || yield.RuntimeEvent.Type != "complete" || yield.State == nil || yield.State.Yen != 2500 || yield.State.NativeDialogue.Revision != 10 || len(repository.completed) != 0 {
		t.Fatalf("repeat visit=%#v err=%v effects=%#v", yield, err, repository.completed)
	}
	repository.record.State = store.CharacterScriptState{NativeDialogue: &snapshot}
	yield, err = engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "talk", Area: "JOMO", Actor: "INE_"}, WorldFacts{})
	if err != nil || yield.RuntimeEvent.Type != "line" {
		t.Fatalf("cancel setup=%#v err=%v", yield, err)
	}
	yield, err = engine.Advance(ctx, 1, 2, yield.RunID, scriptruntime.Cancel())
	if err != nil || yield.RuntimeEvent.Type != "cancelled" || !repository.cancelled || len(repository.completed) != 0 || snapshot.State.Banks.Bank2[104] != 0 {
		t.Fatalf("cancel=%#v err=%v", yield, err)
	}
	if len(settlements) != 1 {
		t.Fatal("read-only or cancelled event sent a settlement")
	}
	// Run the same real bytecode through preview, with its own explicit snapshot.
	runner, err := NewPreviewRunner(bridge)
	if err != nil {
		t.Fatal(err)
	}
	before := snapshot.Clone()
	preview, err := runner.Preview(ctx, PreviewRequest{Program: compiled.Program, StartNode: "Start", Lines: compiled.Lines, Fixture: PreviewFixture{NativeDialogue: &snapshot}})
	if err != nil || preview.State.NativeDialogue.State.Banks.Bank2[104] != 1 {
		t.Fatalf("preview=%#v err=%v", preview, err)
	}
	if !reflect.DeepEqual(snapshot, before) {
		t.Fatal("preview changed input snapshot")
	}
}

func TestNativeStoryStepUsesOnlyEarnedLegacyReceipts(t *testing.T) {
	const ambush = "story.s1.parking-lot-ambush.completed"
	const tattoo = "story.s1.charlie-tattoo-confrontation.completed"
	const letter = "story.s1.chinese-letter.completed"
	for _, tc := range []struct {
		flags []string
		bit   int
		step  string
	}{
		{[]string{"notebook.s1.tattoo-parlor"}, 0, "0"},
		{[]string{ambush}, 0, "51"},
		{[]string{ambush, tattoo}, 0, "61"},
		{[]string{ambush, letter}, 110, "62"},
		{[]string{ambush}, 155, "71"},
		{[]string{letter}, 979, "979"},
	} {
		snapshot := dialoguestate.NewStory()
		snapshot.State.Banks.Bank2 = make([]byte, dialoguestate.StoryBank2ByteLength)
		if tc.bit != 0 {
			snapshot.State.Banks.Bank2[tc.bit/8] = 1 << uint(tc.bit%8)
		}
		before := append([]byte(nil), snapshot.State.Banks.Bank2...)
		flags := map[string]bool{}
		for _, flag := range tc.flags {
			flags[flag] = true
		}
		state := eventState{CharacterScriptState: store.CharacterScriptState{NativeDialogue: &snapshot, Flags: flags}}
		got, err := state.resolveQuery(scriptruntime.Event{Name: "native_story_step"})
		if err != nil || got.Value != tc.step || !reflect.DeepEqual(before, snapshot.State.Banks.Bank2) {
			t.Errorf("flags %v, native bit %d: got %v, want %s, error = %v", tc.flags, tc.bit, got, tc.step, err)
		}
	}
}
