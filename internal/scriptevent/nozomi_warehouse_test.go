package scriptevent

import (
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

// Exercise the actual compiled Yarn and server simulation, not a client-supplied
// win. Each battle has its own durable boundary before the hostage films.
func TestNozomiWarehouseBattlesAndDealSettleIndependently(t *testing.T) {
	for _, stage := range []struct {
		slug, area, bounds string
		count              int
	}{
		{"nozomi-outside-guards", "MFSY", "s1.mfsy.nozomi-outside-guards", 7},
		{"nozomi-inside-guards", "TERY", "s1.tery.nozomi-inside-guards", 8},
		{"nozomi-rescue", "TERY", "s1.tery.nozomi-rescue", 0},
	} {
		t.Run(stage.slug, func(t *testing.T) {
			ctx, compiled, compiler := compileHarborStory(t, stage.slug)
			for _, scenario := range []string{"missing-ride", "missing-outside", "missing-inside", "free-roam", "wrong-bounds", "opening-incomplete", "already-complete", "leave", "cancel", "interrupted-retry", "success"} {
				t.Run(scenario, func(t *testing.T) {
					flags := map[string]bool{
						"story.s1.nozomi-ride.completed":           scenario != "missing-ride",
						"story.s1.nozomi-outside-guards.completed": stage.slug != "nozomi-outside-guards" && scenario != "missing-outside",
						"story.s1.nozomi-inside-guards.completed":  stage.slug == "nozomi-rescue" && scenario != "missing-inside",
					}
					done := "story.s1." + stage.slug + ".completed"
					flags[done] = scenario == "already-complete"
					mode := store.StoryMode
					if scenario == "free-roam" {
						mode = store.FreeRoamMode
					}
					repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines,
						State: store.CharacterScriptState{PlayMode: mode, OpeningCompleted: scenario != "opening-incomplete", Yen: 22836, Flags: flags}}}
					bridge, err := scriptruntime.NewBridge(compiler)
					if err != nil {
						t.Fatal(err)
					}
					engine, err := New(repo, bridge)
					if err != nil {
						t.Fatal(err)
					}
					now := time.Unix(1000, 0)
					engine.now = func() time.Time { return now }
					hour := .5
					y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: stage.area}, WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: 31}, ActorBounds: map[string]map[string]bool{"AKIR": {stage.bounds: scenario != "wrong-bounds"}}})
					if err != nil {
						t.Fatal(err)
					}
					declined := scenario == "missing-ride" || scenario == "free-roam" || scenario == "wrong-bounds" || scenario == "opening-incomplete" || scenario == "already-complete" || scenario == "missing-outside" && stage.slug != "nozomi-outside-guards" || scenario == "missing-inside" && stage.slug == "nozomi-rescue"
					if declined {
						if y.RuntimeEvent.Type != "declined" || len(repo.completed) != 0 {
							t.Fatal("unearned outcome", y, repo.completed)
						}
						return
					}
					advance := func(input scriptruntime.Input) {
						t.Helper()
						y, err = engine.Advance(ctx, 1, 2, 91, input)
						if err != nil {
							t.Fatal(err)
						}
					}
					if y.RuntimeEvent.Type != "options" || len(y.Options) != 2 {
						t.Fatal("missing explicit choice", y)
					}
					choice := 0
					if scenario == "leave" {
						choice = 1
					}
					advance(scriptruntime.Select(y.Options[choice].ID))
					if scenario == "leave" {
						if len(repo.completed) != 0 {
							t.Fatal("leave settled", repo.completed)
						}
						return
					}
					if stage.count > 0 {
						if y.Combat == nil || y.Combat.Ready || len(y.Combat.Actors) != stage.count {
							t.Fatal("missing original-body fight", y)
						}
						token := y.Combat.Token
						advance(scriptruntime.Continue())
						if y.Combat == nil || len(repo.completed) != 0 {
							t.Fatal("continuing won fight", y)
						}
						if scenario == "cancel" {
							advance(scriptruntime.Cancel())
							if len(repo.completed) != 0 {
								t.Fatal("cancel settled")
							}
							return
						}
						advance(scriptruntime.Input{Type: "combatReady", CombatToken: token})
						if scenario == "interrupted-retry" {
							now = now.Add(4 * time.Second)
							advance(scriptruntime.Continue())
							if y.RuntimeEvent.Type != "options" || len(repo.completed) != 0 {
								t.Fatal("interruption won", y)
							}
							advance(scriptruntime.Select(y.Options[0].ID))
							if y.Combat == nil || y.Combat.Ready || y.Combat.Token == token {
								t.Fatal("stale retry", y)
							}
							advance(scriptruntime.Input{Type: "combatInput", CombatToken: token, Combat: &scriptruntime.CombatIntent{Sequence: 1, Action: "hand"}})
							if y.Combat.Ready {
								t.Fatal("old token acquired retry")
							}
							advance(scriptruntime.Cancel())
							return
						}
						for seq := int64(1); seq < 1700 && y.Combat != nil; seq++ {
							now = now.Add(100 * time.Millisecond)
							advance(scriptruntime.Input{Type: "combatInput", CombatToken: token, Combat: &scriptruntime.CombatIntent{Sequence: seq, Guard: true, Action: "hand"}})
						}
					} else {
						for i, part := range []string{"intro", "deal", "coda"} {
							if y.RuntimeEvent.Name != "start_activity" || *y.RuntimeEvent.Arguments[0].Value != "s1.tery.nozomi-rescue-"+part+".scene" || len(repo.completed) != 0 {
								t.Fatal("missing film/early rescue", i, y, repo.completed)
							}
							if scenario == "cancel" && i == 1 {
								advance(scriptruntime.Cancel())
								if len(repo.completed) != 0 {
									t.Fatal("cancelled deal saved")
								}
								return
							}
							advance(scriptruntime.Continue())
						}
					}
					want := 1
					if stage.count == 0 {
						want = 3
					}
					if y.RuntimeEvent.Type != "complete" || len(repo.completed) != want {
						t.Fatal("missing independent outcome", y, repo.completed)
					}
					seen := false
					for _, e := range repo.completed {
						key := *e.Arguments[0].Value
						if e.Name == "set_flag" && key == done {
							seen = true
							continue
						}
						if stage.count == 0 && (e.Name == "set_flag" && key == "notebook.s1.terry-hostage-deal" || e.Name == "set_progress" && key == "story.s1.nozomi-rescue.minute") {
							continue
						}
						t.Fatal("unexpected future result/reward", e)
					}
					if !seen {
						t.Fatal("missing own receipt")
					}
				})
			}
		})
	}
}
