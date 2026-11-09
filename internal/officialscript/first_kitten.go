package officialscript

import (
	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptevent"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func ju00FirstKitten() store.OfficialYarnImport {
	date := "1986-12-03"
	return store.OfficialYarnImport{
		Slug: "story-s1-ju00-first-kitten", Title: "Megumi — the black car",
		Description:   "Authored story entry using original CATA1 introduction and the player's chosen food branch. Dried fish reveals Yamagishi; tofu does not. No native room controller or inventory consumption is inferred.",
		Summary:       "After the dojo, approach Yamanose shrine, meet Megumi and choose food for the kitten. Save only the clues actually heard.",
		NativeSources: []store.NativeSourceReference{{Role: "room-program", Locator: "disc1/SCENE/01/JU00/MAPINFO.BIN#0x27554", Hash: "3887bbf6e00eb152f7cca34d23841cc743ee7345a2db6b7d27e8303f6274924d"}},
		SourceText: `title: Start
tags: adaptation story disc1 JU00
---
<<if play_mode() != "story" || !opening_completed() || !flag_set("story.s1.first-dojo.completed") || flag_set("story.s1.first-kitten.completed")>>
    <<pass_trigger>>
<<endif>>
<<if !actor_in_bounds("AKIR", "s1.ju00.first-kitten.shrine")>>
    <<pass_trigger>>
<<endif>>
<<start_activity "s1.ju00.first-kitten.introduction">>
<<play_sequence "s1.ju00.first-kitten.choice.start">>
-> Dried fish
    <<play_sequence "s1.ju00.first-kitten.choice.finish">>
    <<start_activity "s1.ju00.first-kitten.fish">>
    <<set_flag "notebook.s1.yamagishi-witness">>
-> Tofu
    <<play_sequence "s1.ju00.first-kitten.choice.finish">>
    <<start_activity "s1.ju00.first-kitten.tofu">>
<<set_flag "story.s1.first-kitten.completed">>
<<set_flag "notebook.s1.black-car">>
<<record_game_day "story.s1.first-kitten.day">>
<<complete>>
===
`,
		Triggers: []scriptcontent.Trigger{{NodeID: "Start", Kind: "enter", Area: "JU00", Priority: 100}},
		TestFixtures: []store.OfficialScriptTestFixture{{Name: "Shrine after dojo", StartNode: "Start", Fixture: mustPreviewFixture(scriptevent.PreviewFixture{
			PlayMode: store.StoryMode, OpeningCompleted: true, Scene: "JU00", GameDate: &date,
			Flags:       map[string]bool{"story.s1.first-dojo.completed": true},
			ActorBounds: map[string]map[string]bool{"AKIR": {"s1.ju00.first-kitten.shrine": true}},
		})}},
	}
}
