package scriptevent

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/brynnb/new-yokosuka-server/internal/dialoguestate"
	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestWarehouseRoomDirectorScenes(t *testing.T) {
	const window = "story.s1.warehouse-eight-window.completed"
	const diversion = "story.s1.goro-guard-distraction.completed"
	const heard = "story.s1.warehouse-eight-overheard.completed"
	officeLines := []string{"E1009BA013", "E1009BB001", "E1009BC001", "E1009BB002", "E1009BC002", "E1009BC003", "E1009BB003", "E1009BC004", "E1009BA014", "E1009BA017"}
	officeEffects := []string{"travel_story/s1.harbor.warehouse-eight-office-exit", "set_native_value/2:242", "set_flag/" + heard, "set_flag/notebook.s1.old-warehouse-eight"}
	for _, route := range []struct {
		slug, object      string
		voices, effects   []string
		position          [3]float64
		atFour, aboveFour bool
	}{
		{"warehouse-eight-light-timeout", "MS8S.light-timeout", []string{"E1009BA018"}, nil, [3]float64{-14.5, 0, 144.5}, true, false},
		{"warehouse-eight-office-timeout", "MS8S.office-timeout", officeLines, officeEffects, [3]float64{-14.5, 4.275, 144.5}, false, true},
		{"warehouse-eight-office-deadline", "MS8S.office-deadline", officeLines, officeEffects, [3]float64{-14.5, 0, 144.5}, true, true},
		{"warehouse-eight-empty-floor", "MS8S.empty-floor", []string{"E1009BA006"}, nil, [3]float64{-13, 0, 143}, false, false},
		{"warehouse-eight-office-door", "MS8S.office-door", []string{"E1009BA028"}, nil, [3]float64{-22.270999908447266, 4.275000095367432, 139.1945037841797}, false, true},
		{"warehouse-eight-inner-office", "MS8S.inner-office", []string{"E1009BA003"}, nil, [3]float64{-26.11520004272461, 4.275000095367432, 142.9875030517578}, false, true},
	} {
		t.Run(route.slug, func(t *testing.T) {
			ctx, compilation, compiler := compileHarborStory(t, route.slug)
			bridge, err := scriptruntime.NewBridge(compiler)
			if err != nil {
				t.Fatal(err)
			}
			validFloor := route.position[1]
			for _, tc := range []struct {
				name, receipt                               string
				height                                      float64
				want, cancel, nativeComplete, namedComplete bool
			}{
				{"exactly four", window, 4, route.atFour, false, false, false},
				{"upstairs", diversion, 4.275, route.aboveFour, false, false, false},
				{"window entry", window, validFloor, true, false, false, false},
				{"diversion entry", diversion, validFloor, true, false, false, false},
				{"no entry", "", validFloor, false, false, false, false},
				{"native clue already earned", window, validFloor, false, false, true, false},
				{"previous named completion", diversion, validFloor, false, false, false, true},
				{"cancel on final line", window, validFloor, true, true, false, false},
			} {
				t.Run(tc.name, func(t *testing.T) {
					native := dialoguestate.NewStory()
					if tc.nativeComplete {
						flag, err := dialoguestate.ParseValueAddress("2:242")
						if err != nil {
							t.Fatal(err)
						}
						if err := flag.Write(&native, 1); err != nil {
							t.Fatal(err)
						}
					}
					flags := map[string]bool{heard: tc.namedComplete}
					if tc.receipt != "" {
						flags[tc.receipt] = true
					}
					repo := &memoryRepository{record: store.PublishedScriptEvent{
						RunID: 91, LeaseToken: "warehouse-timeout", VersionID: 34, EntryNode: "Start", Program: compilation.Program, Lines: compilation.Lines,
						State: store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, NativeDialogue: &native, Flags: flags},
					}}
					engine, err := New(repo, bridge)
					if err != nil {
						t.Fatal(err)
					}
					// The server derives floor and approach from accepted world presence.
					bounds := AuthoritativeActorBounds("ms8s", "MS8S", "AKIR", route.position[0], tc.height, route.position[2], 0)
					y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "use", Area: "MS8S", Object: route.object}, WorldFacts{ActorBounds: bounds})
					if err != nil {
						t.Fatal(err)
					}
					if !tc.want {
						if y.RuntimeEvent.Type != "declined" || len(repo.completed) != 0 {
							t.Fatalf("ineligible use: %v; effects %v", y.RuntimeEvent, repo.completed)
						}
						return
					}
					var voices []string
					for commands := 0; y.RuntimeEvent.Type != "complete"; commands++ {
						if commands >= 64 || len(repo.completed) != 0 {
							t.Fatalf("unexpected early settlement or stalled event: %v", y.RuntimeEvent)
						}
						if y.Line != nil {
							for _, tag := range y.Line.Metadata {
								if id, ok := strings.CutPrefix(tag, "voice:"); ok {
									voices = append(voices, id)
								}
							}
							if tc.cancel && len(voices) == len(route.voices) {
								y, err = engine.Advance(ctx, 1, 2, 91, scriptruntime.Cancel())
								if err != nil || y.RuntimeEvent.Type != "cancelled" || len(repo.completed) != 0 {
									t.Fatalf("cancel yielded %v effects %v error %v", y.RuntimeEvent, repo.completed, err)
								}
								return
							}
						}
						y, err = engine.Advance(ctx, 1, 2, 91, scriptruntime.Continue())
						if err != nil {
							t.Fatal(err)
						}
					}
					if tc.cancel || !slices.Equal(voices, route.voices) {
						t.Fatalf("unexpected completed voices %v", voices)
					}
					var effects []string
					for _, command := range repo.completed {
						effects = append(effects, command.Name+"/"+*command.Arguments[0].Value)
					}
					if !slices.Equal(effects, route.effects) {
						t.Fatalf("settled %v, want %v", effects, route.effects)
					}
				})
			}
		})
	}
}

func TestWarehouseInspectionBounds(t *testing.T) {
	const xmin = -23.125
	const xmax = -4.4257001876831055
	const zmax = 146.3000030517578
	belowFour := float64(math.Nextafter32(4, 0))
	previousX := float64(math.Nextafter32(xmin, -100))
	nextZ := float64(math.Nextafter32(zmax, 200))
	for _, tc := range []struct {
		name, object string
		x, y, z      float64
		inside       bool
	}{
		{"rectangle inclusive minimum", "empty-floor", xmin, 0, 140, true},
		{"rectangle inclusive maximum", "empty-floor", xmax, belowFour, zmax, true},
		{"rounds back to native boundary", "empty-floor", xmin - 0.0000001, 0, 140, true},
		{"next native point outside x", "empty-floor", previousX, 0, 140, false},
		{"next native point outside z", "empty-floor", xmax, 0, nextZ, false},
		{"rounded upper edge excluded", "empty-floor", -10, 4 - 0.00000001, 143, false},
		{"wrong office rejected", "office-door", -26.11520004272461, 4.275, 142.9875030517578, false},
		{"off center inside native sphere", "office-door", -22.52, 4.275, 139.1945037841797, true},
		{"sphere excludes corner of broad box", "office-door", -22.52, 4.275, 139.44, false},
		{"native opposite bearing excluded", "office-door", -22.270999908447266, 4.275, 139.1, false},
		{"inner office in range", "inner-office", -26.11520004272461, 4.275, 143.17, true},
		{"floor boundary excluded upstairs", "inner-office", -26.11520004272461, 4, 142.9875030517578, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := "s1.ms8s.warehouse-eight-" + tc.object
			regions := AuthoritativeActorBounds("ms8s", "MS8S", "AKIR", tc.x, tc.y, tc.z, 0)
			actual, known := regions["AKIR"][key]
			if !known || actual != tc.inside {
				t.Fatalf("%s at (%g,%g,%g): inside %v, known %v, want %v", key, tc.x, tc.y, tc.z, actual, known, tc.inside)
			}
		})
	}
}
