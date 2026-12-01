package scriptevent

import (
	"testing"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestShouldPrefilterStoryEnter(t *testing.T) {
	storyEnter := store.PublishedScriptEvent{
		ScriptSlug: "story-s1-harbor-workday-one",
		Trigger:    scriptcontent.TriggerSelector{Kind: "enter", Area: "MFSY"},
		State: store.CharacterScriptState{
			PlayMode:         "free_roam",
			OpeningCompleted: false,
		},
	}
	if !shouldPrefilterStoryEnter(storyEnter) {
		t.Fatalf("expected free_roam story-s1-* enter script to be prefiltered")
	}

	storyPreOpening := storyEnter
	storyPreOpening.State.PlayMode = "story"
	storyPreOpening.State.OpeningCompleted = false
	if !shouldPrefilterStoryEnter(storyPreOpening) {
		t.Fatalf("expected pre-opening story-s1-* enter script to be prefiltered")
	}

	storyActive := storyEnter
	storyActive.State.PlayMode = "story"
	storyActive.State.OpeningCompleted = true
	if shouldPrefilterStoryEnter(storyActive) {
		t.Fatalf("did not expect active story-s1-* enter script to be prefiltered")
	}

	nonStory := storyEnter
	nonStory.ScriptSlug = "ambient-harbor-greeting"
	if shouldPrefilterStoryEnter(nonStory) {
		t.Fatalf("did not expect non-story enter script to be prefiltered")
	}

	npcTalk := storyEnter
	npcTalk.Trigger.Kind = "npc"
	if shouldPrefilterStoryEnter(npcTalk) {
		t.Fatalf("did not expect npc trigger to be prefiltered")
	}
}
