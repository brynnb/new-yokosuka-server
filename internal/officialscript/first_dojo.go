package officialscript

import (
	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptevent"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func jhd0FirstDojo() store.OfficialYarnImport {
	return store.OfficialYarnImport{
		Slug: "story-s1-jhd0-first-dojo", Title: "Fuku-san — the men in black",
		Description:   "Authored first dojo encounter: original SA1116 speech in an approximated staged lead-in, followed by the original MSKA cinematic. The server commits the investigation milestone and notebook together; no native room controller is executed.",
		Summary:       "After Ine-san's allowance, entering the dojo starts Fuku-san's account of the attack and Ryo's resolve to investigate. Once only; no reward or calendar jump.",
		NativeSources: []store.NativeSourceReference{{Role: "room-program", Locator: "disc1/SCENE/01/JHD0/MAPINFO.BIN#0x3aec8", Hash: "e3987fabdb4f66562d8274c26ee4e219a3d12046e1d3e3200cacdcf289cea0ca"}},
		SourceText: `title: Start
tags: adaptation story disc1 JHD0
---
<<if play_mode() != "story" || !opening_completed() || !flag_set("story.s1.first-allowance.completed") || flag_set("story.s1.first-dojo.completed")>>
    <<pass_trigger>>
<<endif>>
<<if !actor_in_bounds("AKIR", "s1.jhd0.first-dojo.entrance")>>
    <<pass_trigger>>
<<endif>>
<<start_activity "s1.jhd0.first-dojo.scene">>
<<set_flag "story.s1.first-dojo.completed">>
<<set_flag "notebook.s1.men-in-black">>
<<complete>>
===
`,
		Triggers: []scriptcontent.Trigger{{NodeID: "Start", Kind: "enter", Area: "JHD0", Priority: 100}},
		TestFixtures: []store.OfficialScriptTestFixture{{Name: "First visit after allowance", StartNode: "Start", Fixture: mustPreviewFixture(scriptevent.PreviewFixture{
			PlayMode: store.StoryMode, OpeningCompleted: true, Scene: "JHD0",
			Flags:       map[string]bool{"story.s1.first-allowance.completed": true},
			ActorBounds: map[string]map[string]bool{"AKIR": {"s1.jhd0.first-dojo.entrance": true}},
		})}},
	}
}
