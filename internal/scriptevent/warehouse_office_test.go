package scriptevent

import (
	"slices"
	"strings"
	"testing"

	"github.com/brynnb/new-yokosuka-server/internal/dialoguestate"
	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestWarehouseOfficeUpperWalkway(t *testing.T) {
	for _, entrance := range []struct{ slug, receipt string }{
		{"warehouse-eight-office", "story.s1.goro-guard-distraction.completed"},
		{"warehouse-eight-overheard", "story.s1.warehouse-eight-window.completed"},
	} {
		t.Run(entrance.slug, func(t *testing.T) { testWarehouseOfficeWalkway(t, entrance.slug, entrance.receipt) })
	}
}
func testWarehouseOfficeWalkway(t *testing.T, slug, entry string) {
	t.Helper()
	const completed = "story.s1.warehouse-eight-overheard.completed"
	ctx, compiled, compiler := compileHarborStory(t, slug)
	bridge, err := scriptruntime.NewBridge(compiler)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name       string
		x, y, z    float64
		ineligible bool
	}{
		{"upper walkway", -19.1, 4.275, 137.16, false},
		{"ground floor under office", -19.1, 0, 137.16, true},
		{"below four metres inside sphere", -19.1, 3.5, 137.16, true},
		{"exactly four metres", -19.1, 4, 137.16, true},
		{"rounds to four native metres", -19.1, 4 + 1.0/8388608, 137.16, true},
		{"first native float above four metres", -19.1, 4 + 1.0/2097152, 137.16, false},
		{"outside cone", -16.8, 4.275, 137.02, true},
		{"outside radius", -21.5, 4.275, 137.16, true},
		{"without entrance receipt", -19.1, 4.275, 137.16, true},
		{"source completion", -19.1, 4.275, 137.16, true},
		{"cancel on invoice", -19.1, 4.275, 137.16, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snapshot := dialoguestate.NewStory()
			if tc.name == "source completion" {
				a, e := dialoguestate.ParseValueAddress("2:242")
				if e != nil {
					t.Fatal(e)
				}
				if e = a.Write(&snapshot, 1); e != nil {
					t.Fatal(e)
				}
			}
			state := store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, NativeDialogue: &snapshot, Flags: map[string]bool{entry: tc.name != "without entrance receipt"}}
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: state}}
			engine, e := New(repo, bridge)
			if e != nil {
				t.Fatal(e)
			}
			bounds := AuthoritativeActorBounds("ms8s", "MS8S", "AKIR", tc.x, tc.y, tc.z, 0)
			y, e := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "MS8S"}, WorldFacts{ActorBounds: bounds})
			if e != nil {
				t.Fatal(e)
			}
			if tc.ineligible {
				if y.RuntimeEvent.Type != "declined" || len(repo.completed) > 0 {
					t.Fatalf("unexpected admission %v", y.RuntimeEvent)
				}
				return
			}
			var voices []string
			for steps := 0; y.RuntimeEvent.Type != "complete"; steps++ {
				if steps >= 24 || len(repo.completed) > 0 {
					t.Fatalf("unfinished invoice %v", y.RuntimeEvent)
				}
				if y.Line != nil {
					for _, tag := range y.Line.Metadata {
						if strings.HasPrefix(tag, "voice:") {
							voices = append(voices, strings.TrimPrefix(tag, "voice:"))
						}
					}
				}
				if tc.name == "cancel on invoice" && len(voices) == 2 {
					_, e = engine.Advance(ctx, 1, 2, 91, scriptruntime.Cancel())
					if e != nil {
						t.Fatal(e)
					}
					if !repo.cancelled || len(repo.completed) > 0 {
						t.Fatal("cancel settled a clue or travel")
					}
					return
				}
				y, e = engine.Advance(ctx, 1, 2, 91, scriptruntime.Continue())
				if e != nil {
					t.Fatal(e)
				}
			}
			want := []string{"E1009BA013", "E1009BB001", "E1009BC001", "E1009BB002", "E1009BC002", "E1009BC003", "E1009BB003", "E1009BC004", "E1009BA014", "E1009BA017"}
			if !slices.Equal(voices, want) {
				t.Errorf("invoice voices %v", voices)
			}
			var effects []string
			for _, c := range repo.completed {
				effects = append(effects, c.Name+"/"+*c.Arguments[0].Value)
			}
			if !slices.Equal(effects, []string{"travel_story/s1.harbor.warehouse-eight-office-exit", "set_native_value/2:242", "set_flag/" + completed, "set_flag/notebook.s1.old-warehouse-eight"}) {
				t.Errorf("invoice settlement %v", effects)
			}
		})
	}
}
