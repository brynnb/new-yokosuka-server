package scriptevent

import (
	"slices"
	"testing"

	"github.com/brynnb/new-yokosuka-server/internal/dialoguestate"
	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestWarehouseDeskInspections(t *testing.T) {
	for _, route := range []struct {
		slug, object, voice string
		x, z                float64
	}{
		{"warehouse-invoice-address", "FUT0", "E1009BA020", -25.5, 138.5},
		{"warehouse-invoice-label", "FUT1", "E1009BA019", -26.75, 140},
		{"warehouse-invoice-label-read", "FUT1.read", "E1009BA009", -26.75, 140},
		{"warehouse-office-document-left", "SHO0", "E1009BA034", -24.4, 137.48},
		{"warehouse-office-document-left-reply-1", "SHO0.1", "E1009BA029", -24.4, 137.48},
		{"warehouse-office-document-left-reply-2", "SHO0.2", "E1009BA030", -24.4, 137.48},
		{"warehouse-office-document-right", "SHO1", "E1009BA034", -27.96, 139.79},
		{"warehouse-office-document-right-reply-1", "SHO1.1", "E1009BA029", -27.96, 139.79},
		{"warehouse-office-document-right-reply-2", "SHO1.2", "E1009BA030", -27.96, 139.79},
	} {
		t.Run(route.object, func(t *testing.T) {
			ctx, compiled, compiler := compileHarborStory(t, route.slug)
			bridge, err := scriptruntime.NewBridge(compiler)
			if err != nil {
				t.Fatal(err)
			}
			for _, tc := range []struct {
				name     string
				height   float64
				opening  bool
				playMode string
				cancel   bool
			}{
				{"read", 4.275, true, store.StoryMode, false},
				{"cancel", 4.275, true, store.StoryMode, true},
				{"under desk", 0, true, store.StoryMode, false},
				{"outside reach", 4.275, true, store.StoryMode, false},
				{"opening", 4.275, false, store.StoryMode, false},
				{"free roam", 4.275, true, store.FreeRoamMode, false},
			} {
				t.Run(tc.name, func(t *testing.T) {
					snapshot := dialoguestate.NewStory()
					repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "invoice", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: store.CharacterScriptState{PlayMode: tc.playMode, OpeningCompleted: tc.opening, NativeDialogue: &snapshot}}}
					engine, err := New(repo, bridge)
					if err != nil {
						t.Fatal(err)
					}
					x := route.x
					if tc.name == "outside reach" {
						x += 8
					}
					bounds := AuthoritativeActorBounds("ms8s", "MS8S", "AKIR", x, tc.height, route.z, 0)
					selector := scriptcontent.TriggerSelector{Kind: "use", Area: "MS8S", Object: route.object}
					y, err := engine.Start(ctx, 1, 2, selector, WorldFacts{ActorBounds: bounds})
					if err != nil {
						t.Fatal(err)
					}
					if tc.name != "read" && !tc.cancel {
						if y.RuntimeEvent.Type != "declined" {
							t.Fatalf("unexpected admission: %#v", y)
						}
						return
					}
					if y.Line == nil || !slices.Contains(y.Line.Metadata, "voice:"+route.voice) {
						t.Fatalf("expected primary voice %s, got %#v", route.voice, y)
					}
					action := scriptruntime.Continue()
					terminal := "complete"
					if tc.cancel {
						action = scriptruntime.Cancel()
						terminal = "cancelled"
					}
					y, err = engine.Advance(ctx, 1, 2, 91, action)
					if err != nil || y.RuntimeEvent.Type != terminal || len(repo.completed) != 0 {
						t.Fatalf("terminal %s: %#v effects=%#v err=%v", terminal, y, repo.completed, err)
					}
				})
			}
		})
	}
}

func TestWarehouseDocumentReachIsIndependentPerDesk(t *testing.T) {
	for _, tc := range []struct {
		side string
		x, z float64
	}{
		{"left", -24.4, 137.48},
		{"right", -27.96, 139.79},
	} {
		for _, world := range []string{"ms8s", "mfsy"} {
			bounds := AuthoritativeActorBounds(world, "MS8S", "AKIR", tc.x, 4.275, tc.z, 0)["AKIR"]
			for _, side := range []string{"left", "right"} {
				inReach, known := bounds["s1.ms8s.warehouse-office-document-"+side]
				if !known || inReach != (world == "ms8s" && side == tc.side) {
					t.Errorf("at %s desk in %s: %s reach %t, known %t", tc.side, world, side, inReach, known)
				}
			}
		}
	}
}
