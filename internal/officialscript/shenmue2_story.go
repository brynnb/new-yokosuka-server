package officialscript

import (
	"crypto/sha256"
	"fmt"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptevent"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func init() {
	for _, build := range []func() store.OfficialYarnImport{
		s2Opening,
		s2BagTheft,
		s2WongChase,
		s2GuestHouse,
		s2YanTin,
		s2ManMoTemple,
		s2DaYuan,
		s2WudeJianmin,
		s2WudeZhangyu,
		s2WudeZhoushan,
		s2WudeGuixiang,
		s2ManMoChores,
		s2DaYuanEnding,
		s2ChawanSign,
		s2AiringBooks,
		s2ManMoBistro,
		s2BeverlyHillsWharf,
		s2RenOfTheHeavens,
		s2KowloonArrival,
		s2KowloonRensHideout,
		s2KowloonYuansRoom,
		s2KowloonYuandaZhu,
		s2KowloonYellowHeadRooftop,
		s2GuilinLanghuishan,
		s2GuilinPathToBailu,
		s2GuilinShenhuasHouse,
	} {
		def := build()
		catalog = append(catalog, catalogEntry{
			name:  catalogNameForStorySlug(def.Slug),
			build: build,
		})
	}
}

func authoredStorySourceHash(sourceText string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(sourceText)))
}

func s2Opening() store.OfficialYarnImport {
	const sourceText = `title: Start
tags: adaptation story disc1 AR01 AKIR
---
<<if play_mode() != "story" || !opening_completed() || !flag_set("story.s1.closing-credits.completed") || flag_set("story.s2.opening.completed") || !actor_in_bounds("AKIR", "s2.ar01.opening")>>
    <<pass_trigger>>
<<endif>>
<<start_activity "s2.ar01.opening.scene">>
<<grant_hkd 600 "Initial Hong Kong travel funds">>
<<travel_story "s2.aberdeen.workers-pier-arrival">>
<<set_flag "story.s2.opening.completed">>
<<set_flag "notebook.s2.hong-kong-arrival">>
<<complete>>
===
`
	hour := 10.0
	day := "1987-02-23"
	return store.OfficialYarnImport{
		Slug:        "story-s2-opening",
		Title:       "Arrival in Hong Kong",
		Description: "Checkpoint 2 of the Shenmue I to Shenmue II transition. Plays the Hong Kong arrival opening in AR01 after S1 closing credits. Completion or explicit skip atomically commits S2 opening completion, notebook entry, initial HKD balance (leaving Free Roam yen untouched), and arrival at Aberdeen Workers Pier (s2ar02).",
		Summary:     "Shenmue II Disc 1 opening arrival sequence in Hong Kong, seeding initial HKD and transitioning to Aberdeen Workers Pier.",
		NativeSources: []store.NativeSourceReference{{
			Role:    "authored-policy",
			Locator: "internal/officialscript/shenmue2_story.go#story-s2-opening",
			Hash:    authoredStorySourceHash(sourceText),
		}},
		SourceText: sourceText,
		Triggers: []scriptcontent.Trigger{{
			NodeID:   "Start",
			Kind:     "enter",
			Area:     "AR01",
			Priority: 980,
		}},
		TestFixtures: []store.OfficialScriptTestFixture{{
			Name:      "Eligible Hong Kong arrival stage",
			StartNode: "Start",
			Fixture: mustPreviewFixture(scriptevent.PreviewFixture{
				PlayMode:         store.StoryMode,
				OpeningCompleted: true,
				Scene:            "AR01",
				GameDate:         &day,
				GameHour:         &hour,
				Flags:            map[string]bool{"story.s1.closing-credits.completed": true},
				ActorBounds:      map[string]map[string]bool{"AKIR": {"s2.ar01.opening": true}},
			}),
		}},
	}
}

func s2BagTheft() store.OfficialYarnImport {
	const sourceText = `title: Start
tags: adaptation story disc1 AR02 AKIR
---
<<if play_mode() != "story" || !opening_completed() || !flag_set("story.s2.opening.completed") || flag_set("story.s2.bag-theft.completed") || !actor_in_bounds("AKIR", "s2.ar02.bag-theft")>>
    <<pass_trigger>>
<<endif>>
<<start_activity "s2.ar02.bag-theft.scene">>
<<set_flag "story.s2.bag-theft.completed">>
<<set_flag "notebook.s2.bag-theft">>
<<complete>>
===
`
	hour := 10.5
	day := "1987-02-23"
	return store.OfficialYarnImport{
		Slug:        "story-s2-bag-theft",
		Title:       "Stolen Bag at Workers Pier",
		Description: "Shenmue II Disc 1 Aberdeen Workers Pier bag-theft encounter after the Hong Kong arrival opening. Commits the bag-theft milestone and notebook entry on completion without wiping Free Roam inventory.",
		Summary:     "Wong steals Ryo's bag at Aberdeen Workers Pier without mutating shared Free Roam inventory.",
		NativeSources: []store.NativeSourceReference{{
			Role:    "authored-policy",
			Locator: "internal/officialscript/shenmue2_story.go#story-s2-bag-theft",
			Hash:    authoredStorySourceHash(sourceText),
		}},
		SourceText: sourceText,
		Triggers: []scriptcontent.Trigger{{
			NodeID:   "Start",
			Kind:     "enter",
			Area:     "AR02",
			Priority: 970,
		}},
		TestFixtures: []store.OfficialScriptTestFixture{{
			Name:      "Eligible Workers Pier bag theft",
			StartNode: "Start",
			Fixture: mustPreviewFixture(scriptevent.PreviewFixture{
				PlayMode:         store.StoryMode,
				OpeningCompleted: true,
				Scene:            "AR02",
				GameDate:         &day,
				GameHour:         &hour,
				Flags:            map[string]bool{"story.s2.opening.completed": true},
				ActorBounds:      map[string]map[string]bool{"AKIR": {"s2.ar02.bag-theft": true}},
			}),
		}},
	}
}

func s2WongChase() store.OfficialYarnImport {
	const sourceText = `title: Start
tags: adaptation story disc1 AR02 AKIR
---
<<if play_mode() != "story" || !opening_completed() || !flag_set("story.s2.bag-theft.completed") || flag_set("story.s2.bag-recovered.completed") || !actor_in_bounds("AKIR", "s2.ar02.wong-chase")>>
    <<pass_trigger>>
<<endif>>
<<start_activity "s2.ar02.wong-chase.scene">>
<<jump ChaseQte>>
===
title: ChaseQte
---
<<start_challenge "s2.ar02.wong-chase.qte">>
<<if challenge_result("s2.ar02.wong-chase.qte") != "success">>
    <<jump Retry>>
<<endif>>
<<set_flag "story.s2.bag-recovered.completed">>
<<set_flag "notebook.s2.bag-recovered">>
<<complete>>
===
title: Retry
---
-> Try again
    <<jump ChaseQte>>
-> Leave it for now
    <<complete>>
===
`
	hour := 11.0
	day := "1987-02-23"
	return store.OfficialYarnImport{
		Slug:        "story-s2-wong-chase",
		Title:       "Chase Wong and Recover the Bag",
		Description: "Shenmue II Disc 1 Aberdeen chase and bag recovery sequence after Wong steals Ryo's bag. Runs an interactive chase QTE with retry before committing bag-recovery completion and notebook clue atomically.",
		Summary:     "Ryo chases down Wong in Aberdeen, clears the chase QTE, and recovers his stolen bag.",
		NativeSources: []store.NativeSourceReference{{
			Role:    "authored-policy",
			Locator: "internal/officialscript/shenmue2_story.go#story-s2-wong-chase",
			Hash:    authoredStorySourceHash(sourceText),
		}},
		SourceText: sourceText,
		Triggers: []scriptcontent.Trigger{{
			NodeID:   "Start",
			Kind:     "enter",
			Area:     "AR02",
			Priority: 960,
		}},
		TestFixtures: []store.OfficialScriptTestFixture{{
			Name:      "Eligible Wong chase in Aberdeen",
			StartNode: "Start",
			Fixture: mustPreviewFixture(scriptevent.PreviewFixture{
				PlayMode:         store.StoryMode,
				OpeningCompleted: true,
				Scene:            "AR02",
				GameDate:         &day,
				GameHour:         &hour,
				Flags:            map[string]bool{"story.s2.bag-theft.completed": true},
				ActorBounds:      map[string]map[string]bool{"AKIR": {"s2.ar02.wong-chase": true}},
				ActivityResults:  map[string]string{"s2.ar02.wong-chase.qte": "success"},
			}),
		}},
	}
}

func s2GuestHouse() store.OfficialYarnImport {
	const sourceText = `title: Start
tags: adaptation story disc1 WSY0 AKIR
---
<<if play_mode() != "story" || !opening_completed() || !flag_set("story.s2.bag-recovered.completed") || flag_set("story.s2.guest-house-night.completed") || !actor_in_bounds("AKIR", "s2.wsy0.guest-house")>>
    <<pass_trigger>>
<<endif>>
<<start_activity "s2.wsy0.guest-house.scene">>
Innkeeper: A room at the Come Over Guest House is 38 Hong Kong Dollars a night. #speaker:AKIR
-> Rent a room (HK$ 38)
    <<spend_hkd 38 "Come Over Guest House room">>
    <<advance_story_time "s2.guest-house.next-morning">>
    <<travel_story "s2.wan-chai.come-over-guest-house">>
    <<set_flag "story.s2.guest-house-night.completed">>
    <<set_flag "notebook.s2.come-over-guest-house">>
    <<complete>>
-> Not right now
    <<complete>>
===
`
	hour := 20.0
	day := "1987-02-23"
	return store.OfficialYarnImport{
		Slug:        "story-s2-guest-house",
		Title:       "First Night at Come Over Guest House",
		Description: "Shenmue II Disc 1 overnight rest at Come Over Guest House (WSY0) after recovering Ryo's bag from Wong. Prompts the player to pay HK$ 38 for a room before saving guest-house completion, notebook entry, and the next-morning 08:30 clock atomically.",
		Summary:     "Ryo rents a room for HK$ 38 at Come Over Guest House in Wan Chai and wakes the next morning.",
		NativeSources: []store.NativeSourceReference{{
			Role:    "authored-policy",
			Locator: "internal/officialscript/shenmue2_story.go#story-s2-guest-house",
			Hash:    authoredStorySourceHash(sourceText),
		}},
		SourceText: sourceText,
		Triggers: []scriptcontent.Trigger{{
			NodeID:   "Start",
			Kind:     "enter",
			Area:     "WSY0",
			Priority: 950,
		}},
		TestFixtures: []store.OfficialScriptTestFixture{{
			Name:      "Eligible Come Over Guest House night",
			StartNode: "Start",
			Fixture: mustPreviewFixture(scriptevent.PreviewFixture{
				PlayMode:         store.StoryMode,
				OpeningCompleted: true,
				Scene:            "WSY0",
				HKD:              600,
				GameDate:         &day,
				GameHour:         &hour,
				Flags:            map[string]bool{"story.s2.bag-recovered.completed": true},
				ActorBounds:      map[string]map[string]bool{"AKIR": {"s2.wsy0.guest-house": true}},
				OptionSelections: []int{0},
			}),
		}},
	}
}


func s2YanTin() store.OfficialYarnImport {
	const sourceText = `title: Start
tags: adaptation story disc1 WKA0 AKIR
---
<<if play_mode() != "story" || !opening_completed() || !flag_set("story.s2.guest-house-night.completed") || flag_set("story.s2.yan-tin.completed") || !actor_in_bounds("AKIR", "s2.wka0.yan-tin")>>
    <<pass_trigger>>
<<endif>>
<<start_activity "s2.wka0.yan-tin.scene">>
<<travel_story "s2.wan-chai.man-mo-temple">>
<<set_flag "story.s2.yan-tin.completed">>
<<set_flag "notebook.s2.yan-tin">>
<<complete>>
===
`
	hour := 9.0
	day := "1987-02-24"
	return store.OfficialYarnImport{
		Slug:        "story-s2-yan-tin",
		Title:       "Yan Tin Apartments",
		Description: "Shenmue II Disc 1 Yan Tin Apartments inquiry (WKA0) after the first night at Come Over Guest House. Atomically commits Yan Tin completion, notebook entry, and travel to Man Mo Temple (s2wb01).",
		Summary:     "Ryo investigates Yan Tin Apartments in Wan Chai and heads to Man Mo Temple.",
		NativeSources: []store.NativeSourceReference{{
			Role:    "authored-policy",
			Locator: "internal/officialscript/shenmue2_story.go#story-s2-yan-tin",
			Hash:    authoredStorySourceHash(sourceText),
		}},
		SourceText: sourceText,
		Triggers: []scriptcontent.Trigger{{
			NodeID:   "Start",
			Kind:     "enter",
			Area:     "WKA0",
			Priority: 940,
		}},
		TestFixtures: []store.OfficialScriptTestFixture{{
			Name:      "Eligible Yan Tin Apartments stage",
			StartNode: "Start",
			Fixture: mustPreviewFixture(scriptevent.PreviewFixture{
				PlayMode:         store.StoryMode,
				OpeningCompleted: true,
				Scene:            "WKA0",
				GameDate:         &day,
				GameHour:         &hour,
				Flags:            map[string]bool{"story.s2.guest-house-night.completed": true},
				ActorBounds:      map[string]map[string]bool{"AKIR": {"s2.wka0.yan-tin": true}},
			}),
		}},
	}
}

func s2ManMoTemple() store.OfficialYarnImport {
	const sourceText = `title: Start
tags: adaptation story disc1 WB01 AKIR
---
<<if play_mode() != "story" || !opening_completed() || !flag_set("story.s2.yan-tin.completed") || flag_set("story.s2.man-mo-temple.completed") || !actor_in_bounds("AKIR", "s2.wb01.man-mo-temple")>>
    <<pass_trigger>>
<<endif>>
<<start_activity "s2.wb01.man-mo-temple.scene">>
<<travel_story "s2.wan-chai.da-yuan">>
<<set_flag "story.s2.man-mo-temple.completed">>
<<set_flag "notebook.s2.man-mo-temple">>
<<complete>>
===
`
	hour := 10.0
	day := "1987-02-24"
	return store.OfficialYarnImport{
		Slug:        "story-s2-man-mo-temple",
		Title:       "Man Mo Temple",
		Description: "Shenmue II Disc 1 Man Mo Temple visit (WB01) after investigating Yan Tin Apartments. Atomically commits Man Mo Temple completion, notebook entry, and travel to Da Yuan Apartments (s2wta0).",
		Summary:     "Ryo visits Man Mo Temple in Wan Chai and follows the lead to Da Yuan Apartments.",
		NativeSources: []store.NativeSourceReference{{
			Role:    "authored-policy",
			Locator: "internal/officialscript/shenmue2_story.go#story-s2-man-mo-temple",
			Hash:    authoredStorySourceHash(sourceText),
		}},
		SourceText: sourceText,
		Triggers: []scriptcontent.Trigger{{
			NodeID:   "Start",
			Kind:     "enter",
			Area:     "WB01",
			Priority: 930,
		}},
		TestFixtures: []store.OfficialScriptTestFixture{{
			Name:      "Eligible Man Mo Temple stage",
			StartNode: "Start",
			Fixture: mustPreviewFixture(scriptevent.PreviewFixture{
				PlayMode:         store.StoryMode,
				OpeningCompleted: true,
				Scene:            "WB01",
				GameDate:         &day,
				GameHour:         &hour,
				Flags:            map[string]bool{"story.s2.yan-tin.completed": true},
				ActorBounds:      map[string]map[string]bool{"AKIR": {"s2.wb01.man-mo-temple": true}},
			}),
		}},
	}
}

func s2DaYuan() store.OfficialYarnImport {
	const sourceText = `title: Start
tags: adaptation story disc1 WTA0 AKIR
---
<<if play_mode() != "story" || !opening_completed() || !flag_set("story.s2.man-mo-temple.completed") || flag_set("story.s2.da-yuan.completed") || !actor_in_bounds("AKIR", "s2.wta0.da-yuan")>>
    <<pass_trigger>>
<<endif>>
<<start_activity "s2.wta0.da-yuan.scene">>
<<travel_story "s2.wan-chai.south-carmain">>
<<set_flag "story.s2.da-yuan.completed">>
<<set_flag "notebook.s2.da-yuan">>
<<complete>>
===
`
	hour := 11.0
	day := "1987-02-24"
	return store.OfficialYarnImport{
		Slug:        "story-s2-da-yuan",
		Title:       "Da Yuan Apartments",
		Description: "Shenmue II Disc 1 Da Yuan Apartments visit (WTA0) after Man Mo Temple. Atomically commits Da Yuan Apartments completion, notebook entry, and travel to South Carmain Quarter (s2wk00).",
		Summary:     "Ryo reaches Da Yuan Apartments in Wan Chai and heads to South Carmain Quarter to learn the Four Wude.",
		NativeSources: []store.NativeSourceReference{{
			Role:    "authored-policy",
			Locator: "internal/officialscript/shenmue2_story.go#story-s2-da-yuan",
			Hash:    authoredStorySourceHash(sourceText),
		}},
		SourceText: sourceText,
		Triggers: []scriptcontent.Trigger{{
			NodeID:   "Start",
			Kind:     "enter",
			Area:     "WTA0",
			Priority: 920,
		}},
		TestFixtures: []store.OfficialScriptTestFixture{{
			Name:      "Eligible Da Yuan Apartments stage",
			StartNode: "Start",
			Fixture: mustPreviewFixture(scriptevent.PreviewFixture{
				PlayMode:         store.StoryMode,
				OpeningCompleted: true,
				Scene:            "WTA0",
				GameDate:         &day,
				GameHour:         &hour,
				Flags:            map[string]bool{"story.s2.man-mo-temple.completed": true},
				ActorBounds:      map[string]map[string]bool{"AKIR": {"s2.wta0.da-yuan": true}},
			}),
		}},
	}
}

type s2LinearStageSpec struct {
	slug          string
	title         string
	description   string
	summary       string
	fixtureName   string
	discTag       string
	area          string
	bounds        string
	activity      string
	prereqFlag    string
	completedFlag string
	notebookFlag  string
	travelDest    string
	priority      int
	day           string
	hour          float64
}

func buildS2LinearStage(spec s2LinearStageSpec) store.OfficialYarnImport {
	travelLine := ""
	if spec.travelDest != "" {
		travelLine = fmt.Sprintf("<<travel_story %q>>\n", spec.travelDest)
	}
	sourceText := fmt.Sprintf(`title: Start
tags: adaptation story %s %s AKIR
---
<<if play_mode() != "story" || !opening_completed() || !flag_set(%q) || flag_set(%q) || !actor_in_bounds("AKIR", %q)>>
    <<pass_trigger>>
<<endif>>
<<start_activity %q>>
%s<<set_flag %q>>
<<set_flag %q>>
<<complete>>
===
`, spec.discTag, spec.area, spec.prereqFlag, spec.completedFlag, spec.bounds, spec.activity, travelLine, spec.completedFlag, spec.notebookFlag)
	hour := spec.hour
	day := spec.day
	return store.OfficialYarnImport{
		Slug:        spec.slug,
		Title:       spec.title,
		Description: spec.description,
		Summary:     spec.summary,
		NativeSources: []store.NativeSourceReference{{
			Role:    "authored-policy",
			Locator: "internal/officialscript/shenmue2_story.go#" + spec.slug,
			Hash:    authoredStorySourceHash(sourceText),
		}},
		SourceText: sourceText,
		Triggers: []scriptcontent.Trigger{{
			NodeID:   "Start",
			Kind:     "enter",
			Area:     spec.area,
			Priority: spec.priority,
		}},
		TestFixtures: []store.OfficialScriptTestFixture{{
			Name:      spec.fixtureName,
			StartNode: "Start",
			Fixture: mustPreviewFixture(scriptevent.PreviewFixture{
				PlayMode:         store.StoryMode,
				OpeningCompleted: true,
				Scene:            spec.area,
				GameDate:         &day,
				GameHour:         &hour,
				Flags:            map[string]bool{spec.prereqFlag: true},
				ActorBounds:      map[string]map[string]bool{"AKIR": {spec.bounds: true}},
			}),
		}},
	}
}

func s2WudeJianmin() store.OfficialYarnImport {
	const sourceText = `title: Start
tags: adaptation story disc1 WK00 AKIR
---
<<if play_mode() != "story" || !opening_completed() || !flag_set("story.s2.da-yuan.completed") || flag_set("story.s2.wude-jianmin.completed") || !actor_in_bounds("AKIR", "s2.wk00.wude-jianmin")>>
    <<pass_trigger>>
<<endif>>
<<start_activity "s2.wk00.wude-jianmin.scene">>
-> Spar with Master Jianmin
    <<jump Spar>>
-> Leave it for now
    <<complete>>
===
title: Spar
---
<<start_combat "s2.d1.wude-jianmin.spar">>
<<if combat_result("s2.d1.wude-jianmin.spar") != "success">>
    <<jump Retry>>
<<endif>>
<<travel_story "s2.wan-chai.lucky-charm">>
<<set_flag "story.s2.wude-jianmin.completed">>
<<set_flag "notebook.s2.wude-jianmin">>
<<complete>>
===
title: Retry
---
-> Try again
    <<jump Spar>>
-> Leave it for now
    <<complete>>
===
`
	hour := 12.0
	day := "1987-02-24"
	return store.OfficialYarnImport{
		Slug:        "story-s2-wude-jianmin",
		Title:       "Wude: Jianmin (GON)",
		Description: "Shenmue II Disc 1 Wude lesson with Jianmin in South Carmain Quarter (WK00). Offers an interactive sparring match with retry before atomically committing completion, notebook entry, and travel to Lucky Charm Quarter (s2wn00).",
		Summary:     "Ryo spars with Master Jianmin to learn the first Wude in South Carmain Quarter and heads to Lucky Charm Quarter.",
		NativeSources: []store.NativeSourceReference{{
			Role:    "authored-policy",
			Locator: "internal/officialscript/shenmue2_story.go#story-s2-wude-jianmin",
			Hash:    authoredStorySourceHash(sourceText),
		}},
		SourceText: sourceText,
		Triggers: []scriptcontent.Trigger{{
			NodeID:   "Start",
			Kind:     "enter",
			Area:     "WK00",
			Priority: 910,
		}},
		TestFixtures: []store.OfficialScriptTestFixture{{
			Name:      "Eligible Wude Jianmin stage",
			StartNode: "Start",
			Fixture: mustPreviewFixture(scriptevent.PreviewFixture{
				PlayMode:         store.StoryMode,
				OpeningCompleted: true,
				Scene:            "WK00",
				GameDate:         &day,
				GameHour:         &hour,
				Flags:            map[string]bool{"story.s2.da-yuan.completed": true},
				ActorBounds:      map[string]map[string]bool{"AKIR": {"s2.wk00.wude-jianmin": true}},
				ActivityResults:  map[string]string{"s2.d1.wude-jianmin.spar": "success"},
				OptionSelections: []int{0},
			}),
		}},
	}
}

func s2WudeZhangyu() store.OfficialYarnImport {
	return buildS2LinearStage(s2LinearStageSpec{
		slug:          "story-s2-wude-zhangyu",
		title:         "Wude: Zhangyu (DAN)",
		description:   "Shenmue II Disc 1 Wude lesson with Zhangyu in Lucky Charm Quarter (WN00). Atomically commits completion, notebook entry, and travel to Golden Shopping Mall (s2wesm).",
		summary:       "Ryo learns the second Wude from Zhangyu in Lucky Charm Quarter and heads to Golden Shopping Mall.",
		fixtureName:   "Eligible Wude Zhangyu stage",
		discTag:       "disc1",
		area:          "WN00",
		bounds:        "s2.wn00.wude-zhangyu",
		activity:      "s2.wn00.wude-zhangyu.scene",
		prereqFlag:    "story.s2.wude-jianmin.completed",
		completedFlag: "story.s2.wude-zhangyu.completed",
		notebookFlag:  "notebook.s2.wude-zhangyu",
		travelDest:    "s2.wan-chai.golden-mall",
		priority:      900,
		day:           "1987-02-24",
		hour:          13.0,
	})
}

func s2WudeZhoushan() store.OfficialYarnImport {
	return buildS2LinearStage(s2LinearStageSpec{
		slug:          "story-s2-wude-zhoushan",
		title:         "Wude: Zhoushan (YI)",
		description:   "Shenmue II Disc 1 Wude lesson with Zhoushan in Golden Shopping Mall (WESM). Atomically commits completion, notebook entry, and travel back to South Carmain Quarter (s2wk00).",
		summary:       "Ryo learns the third Wude from Zhoushan in Golden Shopping Mall and returns to South Carmain Quarter.",
		fixtureName:   "Eligible Wude Zhoushan stage",
		discTag:       "disc1",
		area:          "WESM",
		bounds:        "s2.wesm.wude-zhoushan",
		activity:      "s2.wesm.wude-zhoushan.scene",
		prereqFlag:    "story.s2.wude-zhangyu.completed",
		completedFlag: "story.s2.wude-zhoushan.completed",
		notebookFlag:  "notebook.s2.wude-zhoushan",
		travelDest:    "s2.wan-chai.south-carmain",
		priority:      890,
		day:           "1987-02-24",
		hour:          14.0,
	})
}

func s2WudeGuixiang() store.OfficialYarnImport {
	return buildS2LinearStage(s2LinearStageSpec{
		slug:          "story-s2-wude-guixiang",
		title:         "Wude: Guixiang (JIE)",
		description:   "Shenmue II Disc 1 Wude lesson with Guixiang in South Carmain Quarter (WK00). Atomically commits completion, notebook entry, and travel to Man Mo Temple (s2wb01).",
		summary:       "Ryo learns the final Wude from Guixiang in South Carmain Quarter and returns to Man Mo Temple.",
		fixtureName:   "Eligible Wude Guixiang stage",
		discTag:       "disc1",
		area:          "WK00",
		bounds:        "s2.wk00.wude-guixiang",
		activity:      "s2.wk00.wude-guixiang.scene",
		prereqFlag:    "story.s2.wude-zhoushan.completed",
		completedFlag: "story.s2.wude-guixiang.completed",
		notebookFlag:  "notebook.s2.wude-guixiang",
		travelDest:    "s2.wan-chai.man-mo-temple",
		priority:      880,
		day:           "1987-02-24",
		hour:          15.0,
	})
}

func s2ManMoChores() store.OfficialYarnImport {
	return buildS2LinearStage(s2LinearStageSpec{
		slug:          "story-s2-man-mo-chores",
		title:         "Man Mo Temple Chores",
		description:   "Shenmue II Disc 1 Man Mo Temple chores (WB01) after learning the Four Wude. Atomically commits completion, notebook entry, and travel to Da Yuan Apartments (s2wta0).",
		summary:       "Ryo completes his temple chores at Man Mo Temple and returns to Da Yuan Apartments.",
		fixtureName:   "Eligible Man Mo Temple chores stage",
		discTag:       "disc1",
		area:          "WB01",
		bounds:        "s2.wb01.man-mo-chores",
		activity:      "s2.wb01.man-mo-chores.scene",
		prereqFlag:    "story.s2.wude-guixiang.completed",
		completedFlag: "story.s2.man-mo-chores.completed",
		notebookFlag:  "notebook.s2.man-mo-chores",
		travelDest:    "s2.wan-chai.da-yuan",
		priority:      870,
		day:           "1987-02-24",
		hour:          16.0,
	})
}

func s2DaYuanEnding() store.OfficialYarnImport {
	return buildS2LinearStage(s2LinearStageSpec{
		slug:          "story-s2-da-yuan-ending",
		title:         "Da Yuan Apartments (Disc 1 Climax)",
		description:   "Shenmue II Disc 1 finale at Da Yuan Apartments (WTA0) after Man Mo Temple chores. Atomically commits completion, notebook entry, and travel to Wise Men's Quarter (s2wt00).",
		summary:       "Ryo concludes the Disc 1 Hong Kong arc at Da Yuan Apartments and heads to Wise Men's Quarter.",
		fixtureName:   "Eligible Da Yuan ending stage",
		discTag:       "disc1",
		area:          "WTA0",
		bounds:        "s2.wta0.da-yuan-ending",
		activity:      "s2.wta0.da-yuan-ending.scene",
		prereqFlag:    "story.s2.man-mo-chores.completed",
		completedFlag: "story.s2.da-yuan-ending.completed",
		notebookFlag:  "notebook.s2.da-yuan-ending",
		travelDest:    "s2.wan-chai.wise-mens",
		priority:      860,
		day:           "1987-02-24",
		hour:          18.0,
	})
}

func s2ChawanSign() store.OfficialYarnImport {
	return buildS2LinearStage(s2LinearStageSpec{
		slug:          "story-s2-chawan-sign",
		title:         "The Chawan Sign",
		description:   "Shenmue II Disc 2 Chawan Sign investigation in Wise Men's Quarter (WT00). Atomically commits completion, notebook entry, and travel to Scarlet Hills — Airing Books (s2d2wbbk).",
		summary:       "Ryo uses the Chawan Sign in Wise Men's Quarter and continues to Scarlet Hills.",
		fixtureName:   "Eligible Chawan Sign stage",
		discTag:       "disc2",
		area:          "WT00",
		bounds:        "s2.wt00.chawan-sign",
		activity:      "s2.wt00.chawan-sign.scene",
		prereqFlag:    "story.s2.da-yuan-ending.completed",
		completedFlag: "story.s2.chawan-sign.completed",
		notebookFlag:  "notebook.s2.chawan-sign",
		travelDest:    "s2.wan-chai.airing-books",
		priority:      850,
		day:           "1987-02-25",
		hour:          10.0,
	})
}

func s2AiringBooks() store.OfficialYarnImport {
	const sourceText = `title: Start
tags: adaptation story disc2 WBBK AKIR
---
<<if play_mode() != "story" || !opening_completed() || !flag_set("story.s2.chawan-sign.completed") || flag_set("story.s2.airing-books.completed") || !actor_in_bounds("AKIR", "s2.d2wbbk.airing-books")>>
    <<pass_trigger>>
<<endif>>
<<start_activity "s2.d2wbbk.airing-books.scene">>
Xiuying: You have worked hard today, Ryo. Is there something you wished to ask? #speaker:AKIR
-> Ask Xiuying about Yuanda Zhu
    Xiuying: Yuanda Zhu is a dangerous name to chase in Hong Kong. Be careful who you trust. #speaker:AKIR
-> Ask about the Four Wude
    Xiuying: The Wude are not merely words. Carry them with you wherever your search leads. #speaker:AKIR
<<travel_story "s2.wan-chai.man-mo-bistro">>
<<set_flag "story.s2.airing-books.completed">>
<<set_flag "notebook.s2.airing-books">>
<<complete>>
===
`
	hour := 12.0
	day := "1987-02-25"
	return store.OfficialYarnImport{
		Slug:        "story-s2-airing-books",
		Title:       "Airing Books at Scarlet Hills",
		Description: "Shenmue II Disc 2 Scarlet Hills airing books sequence (WBBK) with an interactive conversation choice with Xiuying. Atomically commits completion, notebook entry, and travel to Man Mo Bistro (s2d2tofb).",
		Summary:     "Ryo helps air books at Scarlet Hills, speaks with Xiuying, and follows the next lead to Man Mo Bistro.",
		NativeSources: []store.NativeSourceReference{{
			Role:    "authored-policy",
			Locator: "internal/officialscript/shenmue2_story.go#story-s2-airing-books",
			Hash:    authoredStorySourceHash(sourceText),
		}},
		SourceText: sourceText,
		Triggers: []scriptcontent.Trigger{{
			NodeID:   "Start",
			Kind:     "enter",
			Area:     "WBBK",
			Priority: 840,
		}},
		TestFixtures: []store.OfficialScriptTestFixture{{
			Name:      "Eligible Airing Books stage",
			StartNode: "Start",
			Fixture: mustPreviewFixture(scriptevent.PreviewFixture{
				PlayMode:         store.StoryMode,
				OpeningCompleted: true,
				Scene:            "WBBK",
				GameDate:         &day,
				GameHour:         &hour,
				Flags:            map[string]bool{"story.s2.chawan-sign.completed": true},
				ActorBounds:      map[string]map[string]bool{"AKIR": {"s2.d2wbbk.airing-books": true}},
				OptionSelections: []int{0},
			}),
		}},
	}
}

func s2ManMoBistro() store.OfficialYarnImport {
	return buildS2LinearStage(s2LinearStageSpec{
		slug:          "story-s2-man-mo-bistro",
		title:         "Man Mo Bistro",
		description:   "Shenmue II Disc 2 Man Mo Bistro encounter (TOFB). Atomically commits completion, notebook entry, and travel to Beverly Hills Wharf (s2d2ab00).",
		summary:       "Ryo visits Man Mo Bistro and tracks the Heavens to Beverly Hills Wharf.",
		fixtureName:   "Eligible Man Mo Bistro stage",
		discTag:       "disc2",
		area:          "TOFB",
		bounds:        "s2.d2tofb.man-mo-bistro",
		activity:      "s2.d2tofb.man-mo-bistro.scene",
		prereqFlag:    "story.s2.airing-books.completed",
		completedFlag: "story.s2.man-mo-bistro.completed",
		notebookFlag:  "notebook.s2.man-mo-bistro",
		travelDest:    "s2.aberdeen.beverly-hills-wharf",
		priority:      830,
		day:           "1987-02-25",
		hour:          14.0,
	})
}

func s2BeverlyHillsWharf() store.OfficialYarnImport {
	const sourceText = `title: Start
tags: adaptation story disc2 AB00 AKIR
---
<<if play_mode() != "story" || !opening_completed() || !flag_set("story.s2.man-mo-bistro.completed") || flag_set("story.s2.beverly-hills-wharf.completed") || !actor_in_bounds("AKIR", "s2.d2ab00.beverly-hills-wharf")>>
    <<pass_trigger>>
<<endif>>
<<start_activity "s2.d2ab00.beverly-hills-wharf.scene">>
<<jump WharfQte>>
===
title: WharfQte
---
<<start_challenge "s2.d2.wharf-chase.qte">>
<<if challenge_result("s2.d2.wharf-chase.qte") != "success">>
    <<jump WharfQteRetry>>
<<endif>>
<<jump WharfFight>>
===
title: WharfQteRetry
---
-> Try again
    <<jump WharfQte>>
-> Leave it for now
    <<complete>>
===
title: WharfFight
---
<<start_combat "s2.d2.wharf-ambush">>
<<if combat_result("s2.d2.wharf-ambush") != "success">>
    <<jump WharfFightRetry>>
<<endif>>
<<travel_story "s2.aberdeen.fortunes-pier-d2">>
<<set_flag "story.s2.beverly-hills-wharf.completed">>
<<set_flag "notebook.s2.beverly-hills-wharf">>
<<complete>>
===
title: WharfFightRetry
---
-> Try again
    <<jump WharfFight>>
-> Leave it for now
    <<complete>>
===
`
	hour := 16.0
	day := "1987-02-25"
	return store.OfficialYarnImport{
		Slug:        "story-s2-beverly-hills-wharf",
		Title:       "Beverly Hills Wharf",
		Description: "Shenmue II Disc 2 Beverly Hills Wharf encounter (AB00). Runs a chase QTE followed by a wharf ambush combat encounter (both with retry) before atomically committing completion, notebook entry, and travel to Fortune's Pier (s2d2ak00).",
		Summary:     "Ryo clears the Beverly Hills Wharf chase QTE and ambush fight before heading to Fortune's Pier to meet Ren.",
		NativeSources: []store.NativeSourceReference{{
			Role:    "authored-policy",
			Locator: "internal/officialscript/shenmue2_story.go#story-s2-beverly-hills-wharf",
			Hash:    authoredStorySourceHash(sourceText),
		}},
		SourceText: sourceText,
		Triggers: []scriptcontent.Trigger{{
			NodeID:   "Start",
			Kind:     "enter",
			Area:     "AB00",
			Priority: 820,
		}},
		TestFixtures: []store.OfficialScriptTestFixture{{
			Name:      "Eligible Beverly Hills Wharf stage",
			StartNode: "Start",
			Fixture: mustPreviewFixture(scriptevent.PreviewFixture{
				PlayMode:         store.StoryMode,
				OpeningCompleted: true,
				Scene:            "AB00",
				GameDate:         &day,
				GameHour:         &hour,
				Flags:            map[string]bool{"story.s2.man-mo-bistro.completed": true},
				ActorBounds:      map[string]map[string]bool{"AKIR": {"s2.d2ab00.beverly-hills-wharf": true}},
				ActivityResults: map[string]string{
					"s2.d2.wharf-chase.qte": "success",
					"s2.d2.wharf-ambush":    "success",
				},
			}),
		}},
	}
}

func s2RenOfTheHeavens() store.OfficialYarnImport {
	return buildS2LinearStage(s2LinearStageSpec{
		slug:          "story-s2-ren-of-the-heavens",
		title:         "Ren of the Heavens",
		description:   "Shenmue II Disc 2 Fortune's Pier finale with Ren of the Heavens (AK00). Atomically commits completion, notebook entry, and travel to Thousand White Quarter in Kowloon (s2d3q100).",
		summary:       "Ryo teams up with Ren of the Heavens at Fortune's Pier and departs for Kowloon.",
		fixtureName:   "Eligible Ren of the Heavens stage",
		discTag:       "disc2",
		area:          "AK00",
		bounds:        "s2.d2ak00.ren-of-the-heavens",
		activity:      "s2.d2ak00.ren-of-the-heavens.scene",
		prereqFlag:    "story.s2.beverly-hills-wharf.completed",
		completedFlag: "story.s2.ren-of-the-heavens.completed",
		notebookFlag:  "notebook.s2.ren-of-the-heavens",
		travelDest:    "s2.kowloon.arrival",
		priority:      810,
		day:           "1987-02-25",
		hour:          18.0,
	})
}

func s2KowloonArrival() store.OfficialYarnImport {
	return buildS2LinearStage(s2LinearStageSpec{
		slug:          "story-s2-kowloon-arrival",
		title:         "Arrival in Kowloon",
		description:   "Shenmue II Disc 3 arrival in Kowloon at Thousand White Quarter (Q100). Atomically commits completion, notebook entry, and travel to Ren's Hideout (s2d3qrr0).",
		summary:       "Ryo arrives in Kowloon's Thousand White Quarter and heads to Ren's Hideout.",
		fixtureName:   "Eligible Kowloon arrival stage",
		discTag:       "disc3",
		area:          "Q100",
		bounds:        "s2.d3q100.kowloon-arrival",
		activity:      "s2.d3q100.kowloon-arrival.scene",
		prereqFlag:    "story.s2.ren-of-the-heavens.completed",
		completedFlag: "story.s2.kowloon-arrival.completed",
		notebookFlag:  "notebook.s2.kowloon-arrival",
		travelDest:    "s2.kowloon.rens-hideout",
		priority:      800,
		day:           "1987-02-26",
		hour:          10.0,
	})
}

func s2KowloonRensHideout() store.OfficialYarnImport {
	const sourceText = `title: Start
tags: adaptation story disc3 QRR0 AKIR
---
<<if play_mode() != "story" || !opening_completed() || !flag_set("story.s2.kowloon-arrival.completed") || flag_set("story.s2.kowloon-rens-hideout.completed") || !actor_in_bounds("AKIR", "s2.d3qrr0.kowloon-rens-hideout")>>
    <<pass_trigger>>
<<endif>>
<<start_activity "s2.d3qrr0.kowloon-rens-hideout.scene">>
Ren: If we're going after Yuanda Zhu in Kowloon, you'd better move with me. Ready? #speaker:AKIR
-> Team up with Ren to find Yuanda Zhu
    <<travel_story "s2.kowloon.yuans-room">>
    <<set_flag "story.s2.kowloon-rens-hideout.completed">>
    <<set_flag "notebook.s2.kowloon-rens-hideout">>
    <<complete>>
-> Wait a moment
    <<complete>>
===
`
	hour := 12.0
	day := "1987-02-26"
	return store.OfficialYarnImport{
		Slug:        "story-s2-kowloon-rens-hideout",
		Title:       "Ren's Hideout in Kowloon",
		Description: "Shenmue II Disc 3 planning at Ren's Hideout in Kowloon (QRR0) with an interactive choice to team up with Ren. Atomically commits completion, notebook entry, and travel to Yuan's Room (s2d3qedj).",
		Summary:     "Ryo meets Ren at his Kowloon hideout, agrees to team up, and tracks down Yuan's Room.",
		NativeSources: []store.NativeSourceReference{{
			Role:    "authored-policy",
			Locator: "internal/officialscript/shenmue2_story.go#story-s2-kowloon-rens-hideout",
			Hash:    authoredStorySourceHash(sourceText),
		}},
		SourceText: sourceText,
		Triggers: []scriptcontent.Trigger{{
			NodeID:   "Start",
			Kind:     "enter",
			Area:     "QRR0",
			Priority: 790,
		}},
		TestFixtures: []store.OfficialScriptTestFixture{{
			Name:      "Eligible Kowloon Ren's Hideout stage",
			StartNode: "Start",
			Fixture: mustPreviewFixture(scriptevent.PreviewFixture{
				PlayMode:         store.StoryMode,
				OpeningCompleted: true,
				Scene:            "QRR0",
				GameDate:         &day,
				GameHour:         &hour,
				Flags:            map[string]bool{"story.s2.kowloon-arrival.completed": true},
				ActorBounds:      map[string]map[string]bool{"AKIR": {"s2.d3qrr0.kowloon-rens-hideout": true}},
				OptionSelections: []int{0},
			}),
		}},
	}
}

func s2KowloonYuansRoom() store.OfficialYarnImport {
	return buildS2LinearStage(s2LinearStageSpec{
		slug:          "story-s2-kowloon-yuans-room",
		title:         "Yuan's Room",
		description:   "Shenmue II Disc 3 investigation of Yuan's Room in Kowloon (QEDJ). Atomically commits completion, notebook entry, and travel to Yuanda Zhu's Room at Five Stars Corp. (s2d3qdkj).",
		summary:       "Ryo investigates Yuan's Room in Kowloon and uncovers Yuanda Zhu's location at Five Stars Corp.",
		fixtureName:   "Eligible Kowloon Yuan's Room stage",
		discTag:       "disc3",
		area:          "QEDJ",
		bounds:        "s2.d3qedj.kowloon-yuans-room",
		activity:      "s2.d3qedj.kowloon-yuans-room.scene",
		prereqFlag:    "story.s2.kowloon-rens-hideout.completed",
		completedFlag: "story.s2.kowloon-yuans-room.completed",
		notebookFlag:  "notebook.s2.kowloon-yuans-room",
		travelDest:    "s2.kowloon.yuanda-zhu",
		priority:      780,
		day:           "1987-02-26",
		hour:          14.0,
	})
}

func s2KowloonYuandaZhu() store.OfficialYarnImport {
	return buildS2LinearStage(s2LinearStageSpec{
		slug:          "story-s2-kowloon-yuanda-zhu",
		title:         "Yuanda Zhu at Five Stars Corp.",
		description:   "Shenmue II Disc 3 meeting with Yuanda Zhu at Five Stars Corp. (QDKJ). Atomically commits completion, notebook entry, and travel to the Yellow Head Building Rooftop (s2d3qfrr).",
		summary:       "Ryo meets Yuanda Zhu at Five Stars Corp. before the showdown atop the Yellow Head Building.",
		fixtureName:   "Eligible Kowloon Yuanda Zhu stage",
		discTag:       "disc3",
		area:          "QDKJ",
		bounds:        "s2.d3qdkj.kowloon-yuanda-zhu",
		activity:      "s2.d3qdkj.kowloon-yuanda-zhu.scene",
		prereqFlag:    "story.s2.kowloon-yuans-room.completed",
		completedFlag: "story.s2.kowloon-yuanda-zhu.completed",
		notebookFlag:  "notebook.s2.kowloon-yuanda-zhu",
		travelDest:    "s2.kowloon.yellow-head-rooftop",
		priority:      770,
		day:           "1987-02-26",
		hour:          16.0,
	})
}

func s2KowloonYellowHeadRooftop() store.OfficialYarnImport {
	const sourceText = `title: Start
tags: adaptation story disc3 QFRR AKIR
---
<<if play_mode() != "story" || !opening_completed() || !flag_set("story.s2.kowloon-yuanda-zhu.completed") || flag_set("story.s2.kowloon-yellow-head-rooftop.completed") || !actor_in_bounds("AKIR", "s2.d3qfrr.kowloon-yellow-head-rooftop")>>
    <<pass_trigger>>
<<endif>>
<<start_activity "s2.d3qfrr.kowloon-yellow-head-rooftop.scene">>
<<jump RooftopFight>>
===
title: RooftopFight
---
<<start_combat "s2.d3.yellow-head-rooftop">>
<<if combat_result("s2.d3.yellow-head-rooftop") != "success">>
    <<jump RooftopFightRetry>>
<<endif>>
<<jump RooftopQte>>
===
title: RooftopFightRetry
---
-> Try again
    <<jump RooftopFight>>
-> Leave it for now
    <<complete>>
===
title: RooftopQte
---
<<start_challenge "s2.d3.yellow-head-rooftop.qte">>
<<if challenge_result("s2.d3.yellow-head-rooftop.qte") != "success">>
    <<jump RooftopQteRetry>>
<<endif>>
<<travel_story "s2.guilin.langhuishan">>
<<set_flag "story.s2.kowloon-yellow-head-rooftop.completed">>
<<set_flag "notebook.s2.kowloon-yellow-head-rooftop">>
<<complete>>
===
title: RooftopQteRetry
---
-> Try again
    <<jump RooftopQte>>
-> Leave it for now
    <<complete>>
===
`
	hour := 18.0
	day := "1987-02-26"
	return store.OfficialYarnImport{
		Slug:        "story-s2-kowloon-yellow-head-rooftop",
		Title:       "Yellow Head Building Rooftop",
		Description: "Shenmue II Disc 3 climax atop the Yellow Head Building Rooftop in Kowloon (QFRR). Runs the rooftop combat encounter followed by the rooftop QTE (both with retry) before atomically committing completion, notebook entry, and travel to Langhuishan in Guilin (s2d4krh1).",
		Summary:     "Ryo fights atop the Yellow Head Building, clears the rooftop QTE, and travels to Guilin.",
		NativeSources: []store.NativeSourceReference{{
			Role:    "authored-policy",
			Locator: "internal/officialscript/shenmue2_story.go#story-s2-kowloon-yellow-head-rooftop",
			Hash:    authoredStorySourceHash(sourceText),
		}},
		SourceText: sourceText,
		Triggers: []scriptcontent.Trigger{{
			NodeID:   "Start",
			Kind:     "enter",
			Area:     "QFRR",
			Priority: 760,
		}},
		TestFixtures: []store.OfficialScriptTestFixture{{
			Name:      "Eligible Kowloon Yellow Head Rooftop stage",
			StartNode: "Start",
			Fixture: mustPreviewFixture(scriptevent.PreviewFixture{
				PlayMode:         store.StoryMode,
				OpeningCompleted: true,
				Scene:            "QFRR",
				GameDate:         &day,
				GameHour:         &hour,
				Flags:            map[string]bool{"story.s2.kowloon-yuanda-zhu.completed": true},
				ActorBounds:      map[string]map[string]bool{"AKIR": {"s2.d3qfrr.kowloon-yellow-head-rooftop": true}},
				ActivityResults: map[string]string{
					"s2.d3.yellow-head-rooftop":     "success",
					"s2.d3.yellow-head-rooftop.qte": "success",
				},
			}),
		}},
	}
}

func s2GuilinLanghuishan() store.OfficialYarnImport {
	return buildS2LinearStage(s2LinearStageSpec{
		slug:          "story-s2-guilin-langhuishan",
		title:         "Arrival in Guilin (Langhuishan)",
		description:   "Shenmue II Disc 4 arrival in Guilin at Langhuishan (KRH1). Atomically commits completion, notebook entry, and travel to the Path Through a Wood toward Bailu Village (s2d4kww1).",
		summary:       "Ryo arrives in Guilin at Langhuishan and sets out along the mountain path toward Bailu Village.",
		fixtureName:   "Eligible Guilin Langhuishan stage",
		discTag:       "disc4",
		area:          "KRH1",
		bounds:        "s2.d4krh1.guilin-langhuishan",
		activity:      "s2.d4krh1.guilin-langhuishan.scene",
		prereqFlag:    "story.s2.kowloon-yellow-head-rooftop.completed",
		completedFlag: "story.s2.guilin-langhuishan.completed",
		notebookFlag:  "notebook.s2.guilin-langhuishan",
		travelDest:    "s2.guilin.path-to-bailu",
		priority:      750,
		day:           "1987-02-27",
		hour:          10.0,
	})
}

func s2GuilinPathToBailu() store.OfficialYarnImport {
	return buildS2LinearStage(s2LinearStageSpec{
		slug:          "story-s2-guilin-path-to-bailu",
		title:         "Path to Bailu Village",
		description:   "Shenmue II Disc 4 journey along the Path Through a Wood in Guilin (KWW1). Atomically commits completion, notebook entry, and travel to Shenhua's House (s2d4ksh1).",
		summary:       "Ryo and Shenhua travel along the wooded mountain path to Shenhua's House.",
		fixtureName:   "Eligible Guilin Path to Bailu stage",
		discTag:       "disc4",
		area:          "KWW1",
		bounds:        "s2.d4kww1.guilin-path-to-bailu",
		activity:      "s2.d4kww1.guilin-path-to-bailu.scene",
		prereqFlag:    "story.s2.guilin-langhuishan.completed",
		completedFlag: "story.s2.guilin-path-to-bailu.completed",
		notebookFlag:  "notebook.s2.guilin-path-to-bailu",
		travelDest:    "s2.guilin.shenhuas-house",
		priority:      740,
		day:           "1987-02-27",
		hour:          13.0,
	})
}

func s2GuilinShenhuasHouse() store.OfficialYarnImport {
	const sourceText = `title: Start
tags: adaptation story disc4 KSH1 AKIR
---
<<if play_mode() != "story" || !opening_completed() || !flag_set("story.s2.guilin-path-to-bailu.completed") || flag_set("story.s2.guilin-shenhuas-house.completed") || !actor_in_bounds("AKIR", "s2.d4ksh1.guilin-shenhuas-house")>>
    <<pass_trigger>>
<<endif>>
<<start_activity "s2.d4ksh1.guilin-shenhuas-house.scene">>
Shenhua: Welcome to my home, Ryo. #speaker:AKIR
-> Ask about the poem
    Shenhua: It is an old verse my father taught me about the dragon and the phoenix. #speaker:AKIR
-> Show the Phoenix Mirror
    Shenhua: That mirror... it looks just like the one in my father's stories. #speaker:AKIR
<<travel_story "s2.guilin.shenhuas-house">>
<<set_flag "story.s2.guilin-shenhuas-house.completed">>
<<set_flag "notebook.s2.guilin-shenhuas-house">>
<<complete>>
===
`
	hour := 16.0
	day := "1987-02-27"
	return store.OfficialYarnImport{
		Slug:        "story-s2-guilin-shenhuas-house",
		Title:       "Shenhua's House",
		Description: "Shenmue II Disc 4 finale at Shenhua's House in Guilin (KSH1) with an interactive conversation choice with Shenhua. Atomically commits completion and notebook entry while remaining in s2d4ksh1.",
		Summary:     "Ryo reaches Shenhua's House in Guilin, speaks with Shenhua, and completes the Shenmue II four-disc story arc.",
		NativeSources: []store.NativeSourceReference{{
			Role:    "authored-policy",
			Locator: "internal/officialscript/shenmue2_story.go#story-s2-guilin-shenhuas-house",
			Hash:    authoredStorySourceHash(sourceText),
		}},
		SourceText: sourceText,
		Triggers: []scriptcontent.Trigger{{
			NodeID:   "Start",
			Kind:     "enter",
			Area:     "KSH1",
			Priority: 730,
		}},
		TestFixtures: []store.OfficialScriptTestFixture{{
			Name:      "Eligible Guilin Shenhua's House stage",
			StartNode: "Start",
			Fixture: mustPreviewFixture(scriptevent.PreviewFixture{
				PlayMode:         store.StoryMode,
				OpeningCompleted: true,
				Scene:            "KSH1",
				GameDate:         &day,
				GameHour:         &hour,
				Flags:            map[string]bool{"story.s2.guilin-path-to-bailu.completed": true},
				ActorBounds:      map[string]map[string]bool{"AKIR": {"s2.d4ksh1.guilin-shenhuas-house": true}},
				OptionSelections: []int{0},
			}),
		}},
	}
}
