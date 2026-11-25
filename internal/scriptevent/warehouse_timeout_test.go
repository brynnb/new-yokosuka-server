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

func TestWarehouseTimedScenes(t *testing.T) {
	const window = "story.s1.warehouse-eight-window.completed"
	const diversion = "story.s1.goro-guard-distraction.completed"
	const heard = "story.s1.warehouse-eight-overheard.completed"
	officeLines := []string{"E1009BA013", "E1009BB001", "E1009BC001", "E1009BB002", "E1009BC002", "E1009BC003", "E1009BB003", "E1009BC004", "E1009BA014", "E1009BA017"}
	officeEffects := []string{"travel_story/s1.harbor.warehouse-eight-office-exit", "set_native_value/2:242", "set_flag/" + heard, "set_flag/notebook.s1.old-warehouse-eight"}
	for _, route := range []struct {
		slug, object      string
		voices, effects   []string
		atFour, aboveFour bool
	}{
		{"warehouse-eight-light-timeout", "MS8S.light-timeout", []string{"E1009BA018"}, nil, true, false},
		{"warehouse-eight-office-timeout", "MS8S.office-timeout", officeLines, officeEffects, false, true},
		{"warehouse-eight-office-deadline", "MS8S.office-deadline", officeLines, officeEffects, true, true},
	} {
		t.Run(route.slug, func(t *testing.T) {
			ctx, compilation, compiler := compileHarborStory(t, route.slug)
			bridge, err := scriptruntime.NewBridge(compiler)
			if err != nil {
				t.Fatal(err)
			}
			validFloor := 0.0
			if !route.atFour {
				validFloor = 4.275
			}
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
					// A timed branch can start away from the ordinary listening cone.
					bounds := AuthoritativeActorBounds("ms8s", "MS8S", "AKIR", -14.5, tc.height, 144.5, 0)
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
