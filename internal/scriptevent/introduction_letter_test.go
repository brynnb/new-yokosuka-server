package scriptevent

import (
	"testing"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestDepartureKeepsakesRequireIndependentAcknowledgement(t *testing.T) {
	for _, stage := range []struct {
		slug, prerequisite, notebook, item string
		requireLetter                      bool
	}{
		{"chen-introduction-letter", "final-chai-counter", "tao-li-shao", "letter_of_introduction", false},
		{"nozomi-amulet", "chen-introduction-letter", "nozomi-amulet", "nozomi_amulet", true},
	} {
		ctx, compiled, compiler := compileHarborStory(t, stage.slug)
		scenarios := []string{"missing-prerequisite", "free-roam", "not-opened", "wrong-bounds", "completed", "decline", "cancel", "success"}
		if stage.requireLetter {
			scenarios = append(scenarios, "missing-item")
		}
		for _, scenario := range scenarios {
			t.Run(stage.slug+"/"+scenario, func(t *testing.T) {
				mode := store.StoryMode
				if scenario == "free-roam" {
					mode = store.FreeRoamMode
				}
				inventory := map[string]int{"letter_of_introduction": 1}
				if scenario == "missing-item" {
					inventory = nil
				}
				repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines,
					State: store.CharacterScriptState{PlayMode: mode, OpeningCompleted: scenario != "not-opened", Yen: 22836, Inventory: inventory, Flags: map[string]bool{"story.s1." + stage.prerequisite + ".completed": scenario != "missing-prerequisite", "story.s1." + stage.slug + ".completed": scenario == "completed"}}}}
				bridge, err := scriptruntime.NewBridge(compiler)
				if err != nil {
					t.Fatal(err)
				}
				engine, err := New(repo, bridge)
				if err != nil {
					t.Fatal(err)
				}
				y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "MEND"}, WorldFacts{ActorBounds: map[string]map[string]bool{"AKIR": {"s1.mend." + stage.slug: scenario != "wrong-bounds"}}})
				if err != nil {
					t.Fatal(err)
				}
				pending := func() {
					t.Helper()
					if len(repo.completed) != 0 {
						t.Fatal("unacknowledged keepsake/future outcome", repo.completed)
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
				case "missing-prerequisite", "missing-item", "free-roam", "not-opened", "wrong-bounds", "completed":
					if y.RuntimeEvent.Type != "declined" {
						t.Fatal("unearned or repeated keepsake", y)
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
				if y.RuntimeEvent.Name != "start_activity" || *y.RuntimeEvent.Arguments[0].Value != "s1.mend."+stage.slug+".scene" {
					t.Fatal("wrong original farewell", y)
				}
				if scenario == "cancel" {
					advance(scriptruntime.Cancel())
					pending()
					return
				}
				advance(scriptruntime.Continue())
				if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 3 {
					t.Fatal("wrong keepsake settlement", y, repo.completed)
				}
				want := map[string]bool{"give_item:" + stage.item: true, "set_flag:story.s1." + stage.slug + ".completed": true, "set_flag:notebook.s1." + stage.notebook: true}
				for _, effect := range repo.completed {
					key := effect.Name + ":" + *effect.Arguments[0].Value
					if !want[key] {
						t.Fatal("unexpected economy, travel, clock or ship outcome", effect)
					}
					delete(want, key)
					if effect.Name == "give_item" && *effect.Arguments[1].Value != "1" {
						t.Fatal("more than one keepsake", effect)
					}
				}
				if len(want) != 0 {
					t.Fatal("missing independent keepsake outcome", want)
				}
			})
		}
	}
}
