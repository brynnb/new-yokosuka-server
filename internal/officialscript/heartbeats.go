package officialscript

import (
	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptevent"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func heartbeatsAlley() store.OfficialYarnImport {
	hour := 19.0
	return store.OfficialYarnImport{Slug: "story-s1-heartbeats-alley", Title: "Heartbeats — the alley encounter",
		Description: "Original YQ14 introduction, beer and defensive motions; locally timed B,A prompts with saved outcomes. The second exchange reuses the first paired motion as an approximation; native recovery branching remains incomplete.",
		Summary:     "Approach Heartbeats after 19:00. The player must pass a timed challenge; movie completion or skip cannot grant entry progress. Failure offers a retry or departure.",
		NativeSources: []store.NativeSourceReference{
			{Role: "scene-package", Locator: "disc1/SCENE/01/D000/YQ14.PKS#SEQDATA1.AUTH,SEQDATA2.AUTH", Hash: "78080bd152e5fd49afc311dc721ceee8383f8fec19e453a8e915376b5d702a1e"},
			{Role: "motion-bank", Locator: "disc1/SCENE/01/YQ14/M_YQ14.BIN", Hash: "ff7984a495727a5f9c89eb82cc1fa0e8ca8f08b9510e40abe46d970965d15f6e"},
		},
		SourceText: `title: Start
---
<<if play_mode() != "story" || !opening_completed() || !flag_set("notebook.s1.sailors") || flag_set("story.s1.heartbeats-alley.completed") || game_hour() < 19>>
<<pass_trigger>>
<<endif>>
<<if !actor_in_bounds("AKIR", "s1.d000.heartbeats-alley")>>
<<pass_trigger>>
<<endif>>
<<jump Attempt>>
===
title: Attempt
---
<<start_activity "s1.heartbeats.alley.introduction">>
<<start_activity "s1.heartbeats.alley.beer">>
<<play_sequence "s1.heartbeats.alley.defense.prompt.start">>
<<start_challenge "s1.heartbeats.alley.defend">>
<<if challenge_result("s1.heartbeats.alley.defend") != "success">>
<<play_sequence "s1.heartbeats.alley.defense.failure.start">>
<<play_sequence "s1.heartbeats.alley.defense.failure.finish">>
<<jump Retry>>
<<endif>>
<<play_sequence "s1.heartbeats.alley.defense.success.start">>
<<play_sequence "s1.heartbeats.alley.defense.second-setup.start">>
<<play_sequence "s1.heartbeats.alley.defense.second-prompt.start">>
<<start_challenge "s1.heartbeats.alley.finish">>
<<if challenge_result("s1.heartbeats.alley.finish") == "success">>
<<play_sequence "s1.heartbeats.alley.defense.second-success.start">>
<<play_sequence "s1.heartbeats.alley.defense.second-success.finish">>
<<set_flag "story.s1.heartbeats-alley.completed">>
<<complete>>
<<else>>
<<play_sequence "s1.heartbeats.alley.defense.second-failure.start">>
<<play_sequence "s1.heartbeats.alley.defense.second-failure.finish">>
<<jump Retry>>
<<endif>>
===
title: Retry
---
-> Try again
    <<jump Attempt>>
-> Leave it for now
    <<complete>>
===
`,
		Triggers:     []scriptcontent.Trigger{{NodeID: "Start", Kind: "enter", Area: "D000", Priority: 100}},
		TestFixtures: []store.OfficialScriptTestFixture{{Name: "Nighttime alley preview", StartNode: "Start", Fixture: mustPreviewFixture(scriptevent.PreviewFixture{PlayMode: store.StoryMode, OpeningCompleted: true, Scene: "D000", GameHour: &hour, Flags: map[string]bool{"notebook.s1.sailors": true}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.d000.heartbeats-alley": true}}, ActivityResults: map[string]string{"s1.heartbeats.alley.defend": "success", "s1.heartbeats.alley.finish": "success"}})}},
	}
}
