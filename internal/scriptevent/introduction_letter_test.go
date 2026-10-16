package scriptevent

import (
	"testing"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestIntroductionLetterRequiresCounterAndAcknowledgedFarewell(t *testing.T) {
	ctx, compiled, compiler := compileHarborStory(t, "chen-introduction-letter")
	for _, scenario := range []string{"missing-counter", "free-roam", "not-opened", "wrong-bounds", "completed", "decline", "cancel", "success"} {
		t.Run(scenario, func(t *testing.T) {
			mode := store.StoryMode
			if scenario == "free-roam" {
				mode = store.FreeRoamMode
			}
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines,
				State: store.CharacterScriptState{PlayMode: mode, OpeningCompleted: scenario != "not-opened", Yen: 22836, Flags: map[string]bool{"story.s1.final-chai-counter.completed": scenario != "missing-counter", "story.s1.chen-introduction-letter.completed": scenario == "completed"}}}}
			bridge, err := scriptruntime.NewBridge(compiler)
			if err != nil {
				t.Fatal(err)
			}
			engine, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "MEND"}, WorldFacts{ActorBounds: map[string]map[string]bool{"AKIR": {"s1.mend.chen-introduction-letter": scenario != "wrong-bounds"}}})
			if err != nil {
				t.Fatal(err)
			}
			pending := func() {
				t.Helper()
				if len(repo.completed) != 0 {
					t.Fatal("unacknowledged letter/future outcome", repo.completed)
				}
			}
			advance := func(in scriptruntime.Input) {
				t.Helper()
				y, err = engine.Advance(ctx, 1, 2, 91, in)
				if err != nil {
					t.Fatal(err)
				}
			}
			switch scenario {
			case "missing-counter", "free-roam", "not-opened", "wrong-bounds", "completed":
				if y.RuntimeEvent.Type != "declined" {
					t.Fatal("unearned or repeated letter", y)
				}
				pending()
				return
			}
			if y.RuntimeEvent.Type != "options" || len(y.Options) != 2 {
				t.Fatal("missing confirmation", y)
			}
			choice := 0
			if scenario == "decline" {
				choice = 1
			}
			advance(scriptruntime.Select(y.Options[choice].ID))
			pending()
			if scenario == "decline" {
				return
			}
			if y.RuntimeEvent.Name != "start_activity" || *y.RuntimeEvent.Arguments[0].Value != "s1.mend.chen-introduction-letter.scene" {
				t.Fatal("wrong original farewell", y)
			}
			if scenario == "cancel" {
				advance(scriptruntime.Cancel())
				pending()
				return
			}
			advance(scriptruntime.Continue())
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 3 {
				t.Fatal("wrong letter settlement", y, repo.completed)
			}
			want := map[string]bool{"give_item:letter_of_introduction": true, "set_flag:story.s1.chen-introduction-letter.completed": true, "set_flag:notebook.s1.tao-li-shao": true}
			for _, effect := range repo.completed {
				key := effect.Name + ":" + *effect.Arguments[0].Value
				if !want[key] {
					t.Fatal("unexpected economy, travel, clock or ship outcome", effect)
				}
				delete(want, key)
				if effect.Name == "give_item" && *effect.Arguments[1].Value != "1" {
					t.Fatal("more than one letter", effect)
				}
			}
			if len(want) != 0 {
				t.Fatal("missing independent letter outcome", want)
			}
		})
	}
}
