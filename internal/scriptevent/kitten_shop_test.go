package scriptevent

import (
	"strconv"
	"testing"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestKittenFoodShopChecksActualCartAndCommitsOnCheckout(t *testing.T) {
	ctx, compiled, compiler := compileHarborStory(t, "kitten-food-shop")
	prices := []int64{500, 180, 100, 300}
	stock := []string{"kitten_sliced_fish", "kitten_canned_tuna", "kitten_milk", "kitten_dried_fish"}
	for _, tc := range []struct {
		name    string
		yen     int64
		choices []int
		cancel  bool
	}{
		{"five-fish", 2500, []int{0, 0, 0, 0, 0}, false},
		{"all-products", 1080, []int{0, 1, 2, 3}, false},
		{"cancel-full-cart", 1080, []int{0, 1, 2, 3}, true},
		{"not-enough-yen", 99, nil, false},
		{"empty-cart", 0, nil, false},
		{"stack-limit", 500, nil, false},
		{"one-below-limit", 1000, []int{0}, false},
		{"prior-visit", 500, []int{0}, false},
		{"wrong-bounds", 2500, nil, false},
		{"free-roam", 2500, nil, false},
		{"not-met", 2500, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mode := store.StoryMode
			if tc.name == "free-roam" {
				mode = store.FreeRoamMode
			}
			bag := map[string]int{}
			if tc.name == "stack-limit" {
				bag[stock[0]] = 255
			}
			if tc.name == "one-below-limit" {
				bag[stock[0]] = 254
			}
			flags := map[string]bool{"story.s1.first-kitten.completed": tc.name != "not-met", "story.s1.kitten-food-shop.completed": tc.name == "prior-visit"}
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: store.CharacterScriptState{PlayMode: mode, OpeningCompleted: true, Yen: tc.yen, Inventory: bag, Flags: flags}}}
			bridge, err := scriptruntime.NewBridge(compiler)
			if err != nil {
				t.Fatal(err)
			}
			engine, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "DCBN"}, WorldFacts{ActorBounds: map[string]map[string]bool{"AKIR": {"s1.dcbn.kitten-food-shop": tc.name != "wrong-bounds"}}})
			if err != nil {
				t.Fatal(err)
			}
			if tc.name == "free-roam" || tc.name == "wrong-bounds" || tc.name == "not-met" {
				if y.RuntimeEvent.Type != "declined" {
					t.Fatalf("unexpected admission: %v", y)
				}
				return
			}
			budget := tc.yen
			wanted := map[string]int{}
			for _, key := range stock {
				wanted[key] = bag[key]
			}
			for step := 0; step <= len(tc.choices); step++ {
				if y.RuntimeEvent.Type != "options" || len(y.Options) != 5 {
					t.Fatalf("missing shop basket: %v", y)
				}
				for i, key := range stock {
					if eligible := budget >= prices[i] && wanted[key] < 255; y.Options[i].IsAvailable != eligible {
						t.Fatalf("step %d: %s availability %v with %d yen and stock %d", step, key, y.Options[i].IsAvailable, budget, wanted[key])
					}
				}
				if len(repo.completed) > 0 {
					t.Fatal("unsettled cart changed durable state")
				}
				input := scriptruntime.Select(y.Options[4].ID)
				if step < len(tc.choices) {
					i := tc.choices[step]
					input = scriptruntime.Select(y.Options[i].ID)
					budget -= prices[i]
					wanted[stock[i]]++
				} else if tc.cancel {
					input = scriptruntime.Cancel()
				}
				y, err = engine.Advance(ctx, 1, 2, 91, input)
				if err != nil {
					t.Fatal(err)
				}
			}
			if tc.cancel {
				if len(repo.completed) != 0 {
					t.Fatal(repo.completed)
				}
				return
			}
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 2*len(tc.choices) {
				t.Fatalf("bad checkout: %v %v", y, repo.completed)
			}
			for i, choice := range tc.choices {
				debit, grant := repo.completed[2*i], repo.completed[2*i+1]
				if debit.Name != "spend_yen" || *debit.Arguments[0].Value != strconv.FormatInt(prices[choice], 10) || grant.Name != "give_item" || *grant.Arguments[0].Value != stock[choice] || *grant.Arguments[1].Value != "1" {
					t.Fatal(debit, grant)
				}
			}
		})
	}
}
