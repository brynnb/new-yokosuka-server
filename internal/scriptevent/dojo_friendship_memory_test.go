package scriptevent

import (
	"testing"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestDojoFriendshipMemoryRequiresPriorDojoAndCompletedPresentation(t *testing.T) {
	ctx, compiled, compiler := compileHarborStory(t, "dojo-friendship-memory")
	for _, scenario := range []string{"complete", "cancel", "already-seen", "wrong-bounds", "missing-dojo", "not-opened", "free-roam"} {
		t.Run(scenario, func(t *testing.T) {
			mode := store.StoryMode
			if scenario == "free-roam" {
				mode = store.FreeRoamMode
			}
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines,
				State: store.CharacterScriptState{PlayMode: mode, OpeningCompleted: scenario != "not-opened", Flags: map[string]bool{"story.s1.dojo-friendship-memory.completed": scenario == "already-seen", "story.s1.first-dojo.completed": scenario != "missing-dojo"}}}}
			bridge, err := scriptruntime.NewBridge(compiler)
			if err != nil {
				t.Fatal(err)
			}
			engine, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "use", Area: "JHD0", Object: "GART"}, WorldFacts{ActorBounds: map[string]map[string]bool{"AKIR": {"s1.jhd0.dojo-friendship-memory": scenario != "wrong-bounds"}}})
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "wrong-bounds" || scenario == "missing-dojo" || scenario == "not-opened" || scenario == "free-roam" || scenario == "already-seen" {
				if y.RuntimeEvent.Type != "declined" || len(repo.completed) != 0 {
					t.Fatal("ineligible memory", y, repo.completed)
				}
				return
			}
			if y.RuntimeEvent.Name != "start_activity" || *y.RuntimeEvent.Arguments[0].Value != "s1.jhd0.dojo-friendship-memory.scene" || len(repo.completed) != 0 {
				t.Fatal("wrong presentation", y, repo.completed)
			}
			input := scriptruntime.Continue()
			if scenario == "cancel" {
				input = scriptruntime.Cancel()
			}
			y, err = engine.Advance(ctx, 1, 2, 91, input)
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "cancel" {
				if len(repo.completed) != 0 {
					t.Fatal("cancelled memory settled", repo.completed)
				}
				return
			}
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 1 || repo.completed[0].Name != "set_flag" || *repo.completed[0].Arguments[0].Value != "story.s1.dojo-friendship-memory.completed" {
				t.Fatal("wrong memory effects", y, repo.completed)
			}
		})
	}
}
