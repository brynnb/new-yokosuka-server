package officialscript

import (
	"github.com/brynnb/new-yokosuka-server/internal/dialoguestate"
	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptevent"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func jomoFirstAllowance() store.OfficialYarnImport {
	snapshot := dialoguestate.NewStory()
	day := "1986-12-03"
	return store.OfficialYarnImport{
		Slug: "story-s1-jomo-first-allowance", Title: "Ine-san's first allowance",
		Description:   "Authored Story-mode hallway trigger with the original 01KOZ presentation. It does not execute the Dreamcast room controller. The server owns one-time payment, notebook milestone and reviewed native compatibility effects.",
		Summary:       "After the opening, leaving Ryo's bedroom presents Ine-san's first allowance and commits 500 yen once. Later daily collection is separate.",
		NativeSources: []store.NativeSourceReference{{Role: "room-program", Locator: "disc1/SCENE/01/JOMO/MAPINFO.BIN#0x60fe8>0x61002>0x611b2", Hash: "4af865fbb62a06e917d6625149f4bcf77fa6a6bba19b08b8433440f96712a2b9"}},
		SourceText: `title: Start
tags: adaptation story disc1 JOMO allowance
---
<<if play_mode() != "story" || !opening_completed() || flag_set("story.s1.first-allowance.completed")>>
    <<pass_trigger>>
<<endif>>
<<if !actor_in_bounds("AKIR", "s1.jomo.first-allowance.hall")>>
    <<pass_trigger>>
<<endif>>
<<start_activity "s1.jomo.first-allowance.scene">>
<<set_native_value "2:832" 1>>
<<set_flag "story.s1.first-allowance.completed">>
<<set_flag "notebook.s1.allowance">>
<<record_game_day "story.s1.allowance.last-paid-day">>
<<grant_yen 500 "Ine-san's first allowance">>
<<complete>>
===
`,
		Triggers: []scriptcontent.Trigger{{NodeID: "Start", Kind: "enter", Area: "JOMO", Priority: 100}},
		TestFixtures: []store.OfficialScriptTestFixture{{Name: "First morning in the hallway", StartNode: "Start", Fixture: mustPreviewFixture(scriptevent.PreviewFixture{
			PlayMode: store.StoryMode, OpeningCompleted: true, Scene: "JOMO", GameDate: &day, NativeDialogue: &snapshot,
			ActorBounds: map[string]map[string]bool{"AKIR": {"s1.jomo.first-allowance.hall": true}},
		})}},
	}
}
