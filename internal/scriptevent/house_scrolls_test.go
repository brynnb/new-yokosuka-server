package scriptevent

import (
	"testing"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestHouseScrollsRequireObjectUseAndAcknowledgedPickup(t *testing.T) {
	for _, scroll := range []struct{ slug, object, item string }{
		{"twin-blades-scroll", "imk1", "scroll_twin_blades"},
		{"shadow-reaper-scroll", "bkgu", "scroll_shadow_reaper"},
	} {
		ctx, compiled, compiler := compileHarborStory(t, scroll.slug)
		for _, scenario := range []string{"take", "leave", "cancel", "wrong-bounds", "already-taken", "free-roam"} {
			t.Run(scroll.slug+"/"+scenario, func(t *testing.T) {
				mode := store.StoryMode
				if scenario == "free-roam" {
					mode = store.FreeRoamMode
				}
				repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines,
					State: store.CharacterScriptState{PlayMode: mode, OpeningCompleted: true, Flags: map[string]bool{"story.s1." + scroll.slug + ".completed": scenario == "already-taken"}}}}
				bridge, err := scriptruntime.NewBridge(compiler)
				if err != nil {
					t.Fatal(err)
				}
				engine, err := New(repo, bridge)
				if err != nil {
					t.Fatal(err)
				}
				y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "use", Area: "JOMO", Object: scroll.object}, WorldFacts{ActorBounds: map[string]map[string]bool{"AKIR": {"s1.jomo." + scroll.slug: scenario != "wrong-bounds"}}})
				if err != nil {
					t.Fatal(err)
				}
				if scenario == "wrong-bounds" || scenario == "already-taken" || scenario == "free-roam" {
					if y.RuntimeEvent.Type != "declined" || len(repo.completed) != 0 {
						t.Fatal("ineligible scroll", y, repo.completed)
					}
					return
				}
				selected := false
				for i := 0; i < 10 && y.RuntimeEvent.Type != "complete"; i++ {
					input := scriptruntime.Continue()
					if y.RuntimeEvent.Type == "options" {
						choice := 0
						if scenario == "leave" {
							choice = 1
						}
						input = scriptruntime.Select(y.Options[choice].ID)
						selected = true
					} else if scenario == "cancel" && selected {
						input = scriptruntime.Cancel()
					}
					y, err = engine.Advance(ctx, 1, 2, 91, input)
					if err != nil {
						t.Fatal(err)
					}
					if scenario == "cancel" && selected {
						break
					}
				}
				if scenario != "take" {
					if len(repo.completed) != 0 {
						t.Fatal("unacknowledged scroll settled", repo.completed)
					}
					return
				}
				want := map[string]bool{"give_item:" + scroll.item: true, "set_flag:story.s1." + scroll.slug + ".completed": true}
				for _, effect := range repo.completed {
					delete(want, effect.Name+":"+*effect.Arguments[0].Value)
				}
				if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 2 || len(want) != 0 {
					t.Fatal("wrong scroll outcome", y, repo.completed, want)
				}
			})
		}
	}
}
