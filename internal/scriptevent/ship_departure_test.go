package scriptevent

import (
	"fmt"
	"testing"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestShipDepartureRequiresAllFilmsAndIndependentKeepsakes(t *testing.T) {
	ctx, compiled, compiler := compileHarborStory(t, "departure")
	scenarios := []string{"missing-letter-flag", "missing-amulet-flag", "missing-letter", "missing-amulet", "free-roam", "not-opened", "wrong-bounds", "completed", "decline", "success"}
	for i := range 2 {
		scenarios = append(scenarios, fmt.Sprint("cancel-", i))
	}
	for _, scenario := range scenarios {
		t.Run(scenario, func(t *testing.T) {
			mode := store.StoryMode
			if scenario == "free-roam" {
				mode = store.FreeRoamMode
			}
			inventory := map[string]int{"letter_of_introduction": 1, "nozomi_amulet": 1}
			if scenario == "missing-letter" {
				delete(inventory, "letter_of_introduction")
			}
			if scenario == "missing-amulet" {
				delete(inventory, "nozomi_amulet")
			}
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines,
				State: store.CharacterScriptState{PlayMode: mode, OpeningCompleted: scenario != "not-opened", Yen: 22836, Inventory: inventory, Flags: map[string]bool{
					"story.s1.chen-introduction-letter.completed": scenario != "missing-letter-flag",
					"story.s1.nozomi-amulet.completed":            scenario != "missing-amulet-flag", "story.s1.departure.completed": scenario == "completed",
				}}}}
			bridge, err := scriptruntime.NewBridge(compiler)
			if err != nil {
				t.Fatal(err)
			}
			engine, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "MEND"}, WorldFacts{ActorBounds: map[string]map[string]bool{"AKIR": {"s1.mend.departure": scenario != "wrong-bounds"}}})
			if err != nil {
				t.Fatal(err)
			}
			pending := func() {
				t.Helper()
				if len(repo.completed) != 0 {
					t.Fatal("unacknowledged ship outcome", repo.completed)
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
			case "missing-letter-flag", "missing-amulet-flag", "missing-letter", "missing-amulet", "free-roam", "not-opened", "wrong-bounds", "completed":
				if y.RuntimeEvent.Type != "declined" {
					t.Fatal("unearned or repeated ending", y)
				}
				pending()
				return
			}
			if y.RuntimeEvent.Type != "options" || len(y.Options) != 2 {
				t.Fatal("missing departure choice", y)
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
			for i, part := range []string{"boarding", "sailing"} {
				if y.RuntimeEvent.Name != "start_activity" || *y.RuntimeEvent.Arguments[0].Value != "s1.mend.ship-"+part+".scene" {
					t.Fatal("wrong original film", part, y)
				}
				pending()
				if scenario == fmt.Sprint("cancel-", i) {
					advance(scriptruntime.Cancel())
					pending()
					return
				}
				advance(scriptruntime.Continue())
			}
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 3 {
				t.Fatal("wrong ending settlement", y, repo.completed)
			}
			want := map[string]bool{"travel_story:s1.departure.ship-deck": true, "set_flag:story.s1.departure.completed": true, "set_flag:notebook.s1.departure": true}
			for _, effect := range repo.completed {
				key := effect.Name + ":" + *effect.Arguments[0].Value
				if !want[key] {
					t.Fatal("unexpected item, economy, calendar or S2 outcome", effect)
				}
				delete(want, key)
			}
			if len(want) != 0 {
				t.Fatal("incomplete ending", want)
			}
		})
	}
}
