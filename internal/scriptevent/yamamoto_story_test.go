package scriptevent

import (
	"testing"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestYamamotoStoryGatesAndSettlesOnlyOnCompletion(t *testing.T) {
	type step struct {
		id, bound, flag string
		selector        scriptcontent.TriggerSelector
		prerequisites   []string
		travel          bool
	}
	steps := []step{
		{"yamamoto-request", "s1.jd00.yamamoto-request", "story.s1.yamamoto-request.completed", scriptcontent.TriggerSelector{Kind: "enter", Area: "JD00"}, []string{"story.s1.first-dojo.completed"}, false},
		{"yamamoto-nameplate", "s1.jd00.yamamoto-nameplate", "story.s1.yamamoto-nameplate.completed", scriptcontent.TriggerSelector{Kind: "use", Area: "JD00", Object: "YAMN"}, []string{"story.s1.yamamoto-request.completed"}, false},
		{"yamamoto-escort", "s1.jd00.yamamoto-park", "story.s1.yamamoto-escort.completed", scriptcontent.TriggerSelector{Kind: "talk", Area: "JD00", Actor: "KAME"}, []string{"story.s1.yamamoto-request.completed", "story.s1.yamamoto-nameplate.completed"}, true},
	}
	for _, s := range steps {
		t.Run(s.id, func(t *testing.T) {
			ctx, compiled, compiler := compileHarborStory(t, s.id)
			for _, scenario := range []string{"complete", "cancel", "missing-prerequisite", "wrong-bounds", "free-roam", "already-complete"} {
				t.Run(scenario, func(t *testing.T) {
					flags := map[string]bool{}
					for _, key := range s.prerequisites {
						flags[key] = scenario != "missing-prerequisite"
					}
					flags[s.flag] = scenario == "already-complete"
					mode := store.StoryMode
					if scenario == "free-roam" {
						mode = store.FreeRoamMode
					}
					repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: store.CharacterScriptState{PlayMode: mode, OpeningCompleted: true, Flags: flags}}}
					bridge, err := scriptruntime.NewBridge(compiler)
					if err != nil {
						t.Fatal(err)
					}
					engine, err := New(repo, bridge)
					if err != nil {
						t.Fatal(err)
					}
					y, err := engine.Start(ctx, 1, 2, s.selector, WorldFacts{ActorBounds: map[string]map[string]bool{"AKIR": {s.bound: scenario != "wrong-bounds"}}})
					if err != nil {
						t.Fatal(err)
					}
					if scenario == "missing-prerequisite" || scenario == "wrong-bounds" || scenario == "free-roam" || scenario == "already-complete" {
						if y.RuntimeEvent.Type != "declined" || len(repo.completed) != 0 {
							t.Fatal("ineligible step", y, repo.completed)
						}
						return
					}
					for n := 0; n < 40 && y.RuntimeEvent.Type != "complete"; n++ {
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
								t.Fatal("cancelled step settled", repo.completed)
							}
							return
						}
					}
					if y.RuntimeEvent.Type != "complete" {
						t.Fatal("step did not finish", y)
					}
					var flag, travel bool
					for _, command := range repo.completed {
						if command.Name == "set_flag" && *command.Arguments[0].Value == s.flag {
							flag = true
						} else if command.Name == "travel_story" && *command.Arguments[0].Value == "s1.yamamoto.house" {
							travel = true
						} else {
							t.Fatal("unexpected effect", command)
						}
					}
					if !flag || travel != s.travel {
						t.Fatal("wrong step effects", repo.completed)
					}
				})
			}
		})
	}
}

func TestKameRemainsALogicalActorWhileHerPersonalVisualPlacementChanges(t *testing.T) {
	flags := map[string]bool{"story.s1.yamamoto-request.completed": true}
	if !storyActorPresent("KAME", store.StoryMode, flags) {
		t.Fatal("personal position must not remove the logical actor")
	}
	flags["story.s1.yamamoto-escort.completed"] = true
	if !storyActorPresent("KAME", store.StoryMode, flags) {
		t.Fatal("actor remains after escort")
	}
	if !storyActorPresent("KAME", store.FreeRoamMode, flags) {
		t.Fatal("Free roam is unaffected")
	}
}

func TestYamamotoWaitingConversationDoesNotAskRyoToLookAtHimself(t *testing.T) {
	ctx, compiled, compiler := compileHarborStory(t, "yamamoto-wait")
	repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Flags: map[string]bool{"story.s1.yamamoto-request.completed": true}}}}
	bridge, err := scriptruntime.NewBridge(compiler)
	if err != nil {
		t.Fatal(err)
	}
	engine, err := New(repo, bridge)
	if err != nil {
		t.Fatal(err)
	}
	y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "talk", Area: "JD00", Actor: "KAME"}, WorldFacts{ActorBounds: map[string]map[string]bool{"AKIR": {"s1.jd00.yamamoto-park": true}}})
	if err != nil {
		t.Fatal(err)
	}
	looked := false
	for n := 0; n < 40 && y.RuntimeEvent.Type != "complete"; n++ {
		if y.RuntimeEvent.Name == "look_at_actor" {
			if len(y.RuntimeEvent.Arguments) < 2 || *y.RuntimeEvent.Arguments[0].Value != "KAME" || *y.RuntimeEvent.Arguments[1].Value != "AKIR" {
				t.Fatalf("unexpected look target: %+v", y.RuntimeEvent)
			}
			looked = true
		}
		y, err = engine.Advance(ctx, 1, 2, 91, scriptruntime.Continue())
		if err != nil {
			t.Fatal(err)
		}
	}
	if !looked || y.RuntimeEvent.Type != "complete" || len(repo.completed) != 0 {
		t.Fatalf("invalid waiting conversation: %+v, effects %+v", y, repo.completed)
	}
}
