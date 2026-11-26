package scriptevent

import (
	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
	"slices"
	"testing"
)

func TestOldDistrictFlashlightBranches(t *testing.T) {
	ctx, compiled, compiler := compileHarborStory(t, "old-district-night-entry")
	bridge, err := scriptruntime.NewBridge(compiler)
	if err != nil {
		t.Fatal(err)
	}
	const prefix = "s1.mfsy.old-district-"
	for _, ending := range []string{"right", "miss", "cancel reach", "cancel catch", "cancel miss"} {
		t.Run(ending, func(t *testing.T) {
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "flashlight", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Flags: map[string]bool{"story.s1.warehouse-eight-overheard.completed": true}}}}
			eng, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			hour := 19.0
			y, err := eng.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "MFSY"}, WorldFacts{GameHour: &hour, ActorBounds: map[string]map[string]bool{"AKIR": {prefix + "night-entry": true}}})
			if err != nil {
				t.Fatal(err)
			}
			afterInput := false
			var phases []string
			for steps := 0; y.RuntimeEvent.Type != "complete"; steps++ {
				if steps >= 35 || len(repo.completed) != 0 {
					t.Fatalf("stalled or settled early: %v", y.RuntimeEvent)
				}
				input := scriptruntime.Continue()
				if y.Challenge != nil {
					if y.Challenge.Ready {
						outcome := "success"
						if ending == "miss" || ending == "cancel miss" {
							outcome = "failure"
						}
						input = scriptruntime.Input{Type: "challengeResult", ChallengeToken: y.Challenge.Token, ChallengeOutcome: outcome}
						afterInput = true
					} else {
						input = scriptruntime.Input{Type: "challengeReady", ChallengeToken: y.Challenge.Token}
					}
				} else if afterInput && y.RuntimeEvent.Name == "play_sequence" {
					id := *y.RuntimeEvent.Arguments[0].Value
					phases = append(phases, id)
					if (ending == "cancel reach" && id == prefix+"reach.start") || (ending == "cancel catch" && id == prefix+"catch.start") || (ending == "cancel miss" && id == prefix+"miss.start") {
						y, err = eng.Advance(ctx, 1, 2, 91, scriptruntime.Cancel())
						if err != nil || y.RuntimeEvent.Type != "cancelled" || len(repo.completed) != 0 {
							t.Fatalf("cancellation: %#v %v", y, err)
						}
						return
					}
				} else if y.RuntimeEvent.Type == "options" {
					if ending != "miss" || len(y.Options) != 2 {
						t.Fatalf("unexpected options: %#v", y.Options)
					}
					input = scriptruntime.Select(y.Options[1].ID)
				}
				y, err = eng.Advance(ctx, 1, 2, 91, input)
				if err != nil {
					t.Fatal(err)
				}
			}
			if ending == "miss" {
				want := []string{prefix + "prompt.finish", prefix + "miss.start", prefix + "miss.finish"}
				if !slices.Equal(phases, want) || len(repo.completed) != 0 {
					t.Fatalf("miss: %v, effects %v", phases, repo.completed)
				}
			} else {
				want := []string{prefix + "prompt.finish", prefix + "reach.start", prefix + "reach.finish", prefix + "catch.start", prefix + "catch.finish"}
				if ending != "right" || !slices.Equal(phases, want) || len(repo.completed) == 0 {
					t.Fatalf("unexpected ending %s: %v, effects %v", ending, phases, repo.completed)
				}
			}
		})
	}
}
