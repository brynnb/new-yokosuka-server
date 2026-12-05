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

	s2Enter := store.PublishedScriptEvent{
		ScriptSlug: "story-s2-opening-arrival",
		Trigger:    scriptcontent.TriggerSelector{Kind: "enter", Area: "AR01"},
		State: store.CharacterScriptState{
			PlayMode:         "free_roam",
			OpeningCompleted: false,
		},
	}
	if !shouldPrefilterStoryEnter(s2Enter) {
		t.Fatalf("expected free_roam story-s2-* enter script to be prefiltered")
	}
	s2PreOpening := s2Enter
	s2PreOpening.State.PlayMode = "story"
	if !shouldPrefilterStoryEnter(s2PreOpening) {
		t.Fatalf("expected pre-opening story-s2-* enter script to be prefiltered")
	}
	s2Active := s2Enter
	s2Active.State.PlayMode = "story"
	s2Active.State.OpeningCompleted = true
	if shouldPrefilterStoryEnter(s2Active) {
		t.Fatalf("did not expect active story-s2-* enter script to be prefiltered")
	}
	s2Talk := s2Enter
	s2Talk.Trigger.Kind = "talk"
	if shouldPrefilterStoryEnter(s2Talk) {
		t.Fatalf("did not expect story-s2-* talk trigger to be prefiltered")
	}
}
