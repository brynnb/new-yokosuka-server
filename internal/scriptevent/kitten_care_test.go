package scriptevent

import (
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestKittenKitchenFoodRequiresAnAcknowledgedPersonalPickup(t *testing.T) {
	for _, food := range []struct{ slug, object, item string }{
		{"kitten-fish", "knib", "kitten_dried_fish"},
		{"kitten-milk", "kmil", "kitten_milk"},
	} {
		ctx, compiled, compiler := compileHarborStory(t, food.slug)
		for _, scenario := range []string{"success", "leave", "cancel", "missing-intro", "wrong-bounds", "free-roam", "already-complete"} {
			t.Run(food.slug+"/"+scenario, func(t *testing.T) {
				mode := store.StoryMode
				if scenario == "free-roam" {
					mode = store.FreeRoamMode
				}
				repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines,
					State: store.CharacterScriptState{PlayMode: mode, OpeningCompleted: true, Flags: map[string]bool{"story.s1.first-kitten.completed": scenario != "missing-intro", "story.s1." + food.slug + ".completed": scenario == "already-complete"}}}}
				bridge, err := scriptruntime.NewBridge(compiler)
				if err != nil {
					t.Fatal(err)
				}
				engine, err := New(repo, bridge)
				if err != nil {
					t.Fatal(err)
				}
				y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "use", Area: "JOMO", Object: food.object}, WorldFacts{ActorBounds: map[string]map[string]bool{"AKIR": {"s1.jomo." + food.slug: scenario != "wrong-bounds"}}})
				if err != nil {
					t.Fatal(err)
				}
				if scenario == "missing-intro" || scenario == "wrong-bounds" || scenario == "free-roam" || scenario == "already-complete" {
					if y.RuntimeEvent.Type != "declined" || len(repo.completed) != 0 {
						t.Fatal("ineligible pickup", y, repo.completed)
					}
					return
				}
				for i := 0; i < 10 && y.RuntimeEvent.Type != "complete"; i++ {
					input := scriptruntime.Continue()
					if y.RuntimeEvent.Type == "options" {
						choice := 0
						if scenario == "leave" {
							choice = 1
						}
						input = scriptruntime.Select(y.Options[choice].ID)
					} else if scenario == "cancel" && i > 0 {
						input = scriptruntime.Cancel()
					}
					y, err = engine.Advance(ctx, 1, 2, 91, input)
					if err != nil {
						t.Fatal(err)
					}
					if scenario == "cancel" && i > 0 {
						break
					}
				}
				if scenario != "success" {
					if len(repo.completed) != 0 {
						t.Fatal("unacknowledged pickup settled", repo.completed)
					}
					return
				}
				want := map[string]bool{"give_item:" + food.item: true, "set_flag:story.s1." + food.slug + ".completed": true}
				for _, effect := range repo.completed {
					delete(want, effect.Name+":"+*effect.Arguments[0].Value)
				}
				if y.RuntimeEvent.Type != "complete" || len(want) != 0 || len(repo.completed) != 2 {
					t.Fatal("unexpected pickup effects", y, repo.completed, want)
				}
			})
		}
	}
}

func TestKittenCareConsumesOnlyAcknowledgedFoodOncePerPersonalDay(t *testing.T) {
	ctx, compiled, compiler := compileHarborStory(t, "kitten-feed")
	day := float64(time.Date(1986, 12, 4, 0, 0, 0, 0, time.UTC).Unix() / 86400)
	for _, scenario := range []string{"fish", "milk", "leave", "cancel", "no-food", "already-fed-today", "healed", "missing-intro", "free-roam", "wrong-hours", "wrong-bounds"} {
		t.Run(scenario, func(t *testing.T) {
			mode := store.StoryMode
			if scenario == "free-roam" {
				mode = store.FreeRoamMode
			}
			inventory := map[string]int{"kitten_dried_fish": 1, "kitten_milk": 1}
			if scenario == "no-food" {
				inventory = nil
			}
			progress := map[string]float64{}
			if scenario == "already-fed-today" {
				progress["story.s1.kitten-care.last-day"] = day
			}
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines,
				State: store.CharacterScriptState{PlayMode: mode, OpeningCompleted: true, Inventory: inventory, Progress: progress, Flags: map[string]bool{"story.s1.first-kitten.completed": scenario != "missing-intro", "story.s1.kitten-healed.completed": scenario == "healed"}}}}
			bridge, err := scriptruntime.NewBridge(compiler)
			if err != nil {
				t.Fatal(err)
			}
			engine, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			hour := 12.0
			if scenario == "wrong-hours" {
				hour = 20
			}
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "talk", Area: "JU00", Actor: "MEGM"}, WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: 4}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.ju00.first-kitten.shrine": scenario != "wrong-bounds"}}})
			if err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "no-food", "already-fed-today", "healed", "missing-intro", "free-roam", "wrong-hours", "wrong-bounds":
				if y.RuntimeEvent.Type != "declined" || len(repo.completed) != 0 {
					t.Fatal("ineligible feeding", y, repo.completed)
				}
				return
			}
			for i := 0; i < 10 && y.RuntimeEvent.Type != "complete"; i++ {
				input := scriptruntime.Continue()
				if y.RuntimeEvent.Type == "options" {
					choice := 0
					if scenario == "milk" {
						choice = 1
					}
					if scenario == "leave" {
						choice = 2
					}
					input = scriptruntime.Select(y.Options[choice].ID)
				} else if scenario == "cancel" && i > 1 {
					input = scriptruntime.Cancel()
				}
				y, err = engine.Advance(ctx, 1, 2, 91, input)
				if err != nil {
					t.Fatal(err)
				}
				if scenario == "cancel" && i > 1 {
					break
				}
			}
			if scenario == "leave" || scenario == "cancel" {
				if len(repo.completed) != 0 {
					t.Fatal("unacknowledged food settled", repo.completed)
				}
				return
			}
			item := "kitten_dried_fish"
			if scenario == "milk" {
				item = "kitten_milk"
			}
			want := map[string]bool{"remove_item:" + item: true, "increment_progress:story.s1.kitten-care.feedings": true, "set_progress:story.s1.kitten-care.last-day": true}
			for _, effect := range repo.completed {
				delete(want, effect.Name+":"+*effect.Arguments[0].Value)
			}
			if y.RuntimeEvent.Type != "complete" || len(want) != 0 || len(repo.completed) != 3 {
				t.Fatal("unexpected feeding effects", y, repo.completed, want)
			}
		})
	}
}

func TestKittenRecoveryRequiresCareAndAcknowledgedOriginalFilm(t *testing.T) {
	ctx, compiled, compiler := compileHarborStory(t, "kitten-recovery")
	day := float64(time.Date(1986, 12, 4, 0, 0, 0, 0, time.UTC).Unix() / 86400)
	for _, scenario := range []string{"success", "leave", "cancel", "only-one-feeding", "same-day", "no-date", "missing-intro", "already-healed", "free-roam", "wrong-hours", "wrong-bounds"} {
		t.Run(scenario, func(t *testing.T) {
			mode := store.StoryMode
			if scenario == "free-roam" {
				mode = store.FreeRoamMode
			}
			progress := map[string]float64{"story.s1.kitten-care.feedings": 2, "story.s1.kitten-care.last-day": day}
			if scenario == "only-one-feeding" {
				progress["story.s1.kitten-care.feedings"] = 1
			}
			if scenario == "no-date" {
				delete(progress, "story.s1.kitten-care.last-day")
			}
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines,
				State: store.CharacterScriptState{PlayMode: mode, OpeningCompleted: true, Progress: progress, Flags: map[string]bool{"story.s1.first-kitten.completed": scenario != "missing-intro", "story.s1.kitten-healed.completed": scenario == "already-healed"}}}}
			bridge, err := scriptruntime.NewBridge(compiler)
			if err != nil {
				t.Fatal(err)
			}
			engine, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			hour := 12.0
			if scenario == "wrong-hours" {
				hour = 20
			}
			date := 5
			if scenario == "same-day" {
				date = 4
			}
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "talk", Area: "JU00", Actor: "MEGM"}, WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: date}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.ju00.first-kitten.shrine": scenario != "wrong-bounds"}}})
			if err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "only-one-feeding", "same-day", "no-date", "missing-intro", "already-healed", "free-roam", "wrong-hours", "wrong-bounds":
				if y.RuntimeEvent.Type != "declined" || len(repo.completed) != 0 {
					t.Fatal("unearned recovery", y, repo.completed)
				}
				return
			}
			if y.RuntimeEvent.Type != "options" || len(y.Options) != 2 {
				t.Fatal("missing recovery confirmation", y)
			}
			choice := 0
			if scenario == "leave" {
				choice = 1
			}
			y, err = engine.Advance(ctx, 1, 2, 91, scriptruntime.Select(y.Options[choice].ID))
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "leave" {
				if len(repo.completed) != 0 {
					t.Fatal("declined recovery settled", repo.completed)
				}
				return
			}
			if y.RuntimeEvent.Name != "start_activity" || *y.RuntimeEvent.Arguments[0].Value != "s1.ju00.kitten-recovery.scene" {
				t.Fatal("wrong film", y)
			}
			if len(repo.completed) != 0 {
				t.Fatal("film start settled recovery", repo.completed)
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
					t.Fatal("cancelled film settled recovery", repo.completed)
				}
				return
			}
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 1 || repo.completed[0].Name != "set_flag" || *repo.completed[0].Arguments[0].Value != "story.s1.kitten-healed.completed" {
				t.Fatal("unexpected recovery outcome", y, repo.completed)
			}
		})
	}
}
