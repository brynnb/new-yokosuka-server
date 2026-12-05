package officialscript

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptevent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestShenmue2StorySliceRegionsAndWorldIsolation(t *testing.T) {
	cases := []struct {
		name   string
		world  string
		area   string
		x, y, z float64
		region string
		want   bool
	}{
		{"s2ar01_inside", "s2ar01", "AR01", 0, 0, 0, "s2.ar01.opening", true},
		{"s2ar01_outside_pos", "s2ar01", "AR01", 30, 0, 0, "s2.ar01.opening", false},
		{"s2ar01_wrong_world", "s2d2ar01", "AR01", 0, 0, 0, "s2.ar01.opening", false},
		{"s2ar02_bag_theft_inside", "s2ar02", "AR02", 0, 0, 0, "s2.ar02.bag-theft", true},
		{"s2ar02_wong_chase_inside", "s2ar02", "AR02", 0, 0, 0, "s2.ar02.wong-chase", true},
		{"s2ar02_sibling_world_isolated", "s2d2ar02", "AR02", 0, 0, 0, "s2.ar02.bag-theft", false},
		{"s2wsy0_guest_house_inside", "s2wsy0", "WSY0", 0, 0, 0, "s2.wsy0.guest-house", true},
		{"s2wsy0_sibling_world_isolated", "s2d2wsy0", "WSY0", 0, 0, 0, "s2.wsy0.guest-house", false},
		{"s2wka0_yan_tin_inside", "s2wka0", "WKA0", -66.5, 102.55, 300.8, "s2.wka0.yan-tin", true},
		{"s2wka0_yan_tin_outside", "s2wka0", "WKA0", 20, 102.55, 300.8, "s2.wka0.yan-tin", false},
		{"s2wka0_sibling_world_isolated", "s2d2wka0", "WKA0", -66.5, 102.55, 300.8, "s2.wka0.yan-tin", false},
		{"s2wb01_man_mo_temple_inside", "s2wb01", "WB01", -337, 127, 257.5, "s2.wb01.man-mo-temple", true},
		{"s2wb01_man_mo_temple_outside", "s2wb01", "WB01", -250, 127, 257.5, "s2.wb01.man-mo-temple", false},
		{"s2wb01_sibling_world_isolated", "s2d2wb01", "WB01", -337, 127, 257.5, "s2.wb01.man-mo-temple", false},
		{"s2wta0_da_yuan_inside", "s2wta0", "WTA0", -245.75, 108.66, 228.6, "s2.wta0.da-yuan", true},
		{"s2wta0_da_yuan_outside", "s2wta0", "WTA0", -150, 108.66, 228.6, "s2.wta0.da-yuan", false},
		{"s2wta0_sibling_world_isolated", "s2d2wta0", "WTA0", -245.75, 108.66, 228.6, "s2.wta0.da-yuan", false},
		{"s2wk00_wude_jianmin_inside", "s2wk00", "WK00", -148.7, 102.25, 184.1, "s2.wk00.wude-jianmin", true},
		{"s2wk00_wude_jianmin_outside", "s2wk00", "WK00", -50, 102.25, 184.1, "s2.wk00.wude-jianmin", false},
		{"s2wk00_sibling_world_isolated", "s2d2wk00", "WK00", -148.7, 102.25, 184.1, "s2.wk00.wude-jianmin", false},
		{"s2wn00_wude_zhangyu_inside", "s2wn00", "WN00", -205.2, 104.5, 214.2, "s2.wn00.wude-zhangyu", true},
		{"s2wn00_wude_zhangyu_outside", "s2wn00", "WN00", -100, 104.5, 214.2, "s2.wn00.wude-zhangyu", false},
		{"s2wn00_sibling_world_isolated", "s2d2wn00", "WN00", -205.2, 104.5, 214.2, "s2.wn00.wude-zhangyu", false},
		{"s2wesm_wude_zhoushan_inside", "s2wesm", "WESM", -150.4, 102.15, 96.2, "s2.wesm.wude-zhoushan", true},
		{"s2wesm_wude_zhoushan_outside", "s2wesm", "WESM", -50, 102.15, 96.2, "s2.wesm.wude-zhoushan", false},
		{"s2wesm_sibling_world_isolated", "s2d2wesm", "WESM", -150.4, 102.15, 96.2, "s2.wesm.wude-zhoushan", false},
		{"s2wk00_wude_guixiang_inside", "s2wk00", "WK00", -148.7, 102.25, 184.1, "s2.wk00.wude-guixiang", true},
		{"s2wb01_man_mo_chores_inside", "s2wb01", "WB01", -337, 127, 257.5, "s2.wb01.man-mo-chores", true},
		{"s2wta0_da_yuan_ending_inside", "s2wta0", "WTA0", -245.75, 108.66, 228.6, "s2.wta0.da-yuan-ending", true},
		{"s2wt00_chawan_sign_inside", "s2wt00", "WT00", -164.1, 104.5, 271.5, "s2.wt00.chawan-sign", true},
		{"s2wt00_chawan_sign_outside", "s2wt00", "WT00", -50, 104.5, 271.5, "s2.wt00.chawan-sign", false},
		{"s2wt00_sibling_world_isolated", "s2d2wt00", "WT00", -164.1, 104.5, 271.5, "s2.wt00.chawan-sign", false},
		{"s2d2wbbk_airing_books_inside", "s2d2wbbk", "WBBK", -290.215, 116.85, 280.737, "s2.d2wbbk.airing-books", true},
		{"s2d2wbbk_airing_books_outside", "s2d2wbbk", "WBBK", -150, 116.85, 280.737, "s2.d2wbbk.airing-books", false},
		{"s2d2wbbk_sibling_world_isolated", "s2wbbk", "WBBK", -290.215, 116.85, 280.737, "s2.d2wbbk.airing-books", false},
		{"s2d2tofb_man_mo_bistro_inside", "s2d2tofb", "TOFB", -176.6, 102.25, 205.7, "s2.d2tofb.man-mo-bistro", true},
		{"s2d2tofb_man_mo_bistro_outside", "s2d2tofb", "TOFB", -50, 102.25, 205.7, "s2.d2tofb.man-mo-bistro", false},
		{"s2d2tofb_sibling_world_isolated", "s2tofb", "TOFB", -176.6, 102.25, 205.7, "s2.d2tofb.man-mo-bistro", false},
		{"s2d2ab00_beverly_hills_wharf_inside", "s2d2ab00", "AB00", -263.737, 100, 470.045, "s2.d2ab00.beverly-hills-wharf", true},
		{"s2d2ab00_beverly_hills_wharf_outside", "s2d2ab00", "AB00", -150, 100, 470.045, "s2.d2ab00.beverly-hills-wharf", false},
		{"s2d2ab00_sibling_world_isolated", "s2d4ab00", "AB00", -263.737, 100, 470.045, "s2.d2ab00.beverly-hills-wharf", false},
		{"s2d2ak00_ren_of_the_heavens_inside", "s2d2ak00", "AK00", -241.632, 100.102, 298, "s2.d2ak00.ren-of-the-heavens", true},
		{"s2d2ak00_ren_of_the_heavens_outside", "s2d2ak00", "AK00", -120, 100.102, 298, "s2.d2ak00.ren-of-the-heavens", false},
		{"s2d2ak00_sibling_world_isolated", "s2ak00", "AK00", -241.632, 100.102, 298, "s2.d2ak00.ren-of-the-heavens", false},
		{"s2d3q100_kowloon_arrival_inside", "s2d3q100", "Q100", -213.177, 100, 206.991, "s2.d3q100.kowloon-arrival", true},
		{"s2d3q100_kowloon_arrival_outside", "s2d3q100", "Q100", -100, 100, 206.991, "s2.d3q100.kowloon-arrival", false},
		{"s2d3q100_sibling_world_isolated", "s2q100", "Q100", -213.177, 100, 206.991, "s2.d3q100.kowloon-arrival", false},
		{"s2d3qrr0_rens_hideout_inside", "s2d3qrr0", "QRR0", -104.322, 89.275, 149.72, "s2.d3qrr0.kowloon-rens-hideout", true},
		{"s2d3qrr0_rens_hideout_outside", "s2d3qrr0", "QRR0", 0, 89.275, 149.72, "s2.d3qrr0.kowloon-rens-hideout", false},
		{"s2d3qrr0_sibling_world_isolated", "s2qrr0", "QRR0", -104.322, 89.275, 149.72, "s2.d3qrr0.kowloon-rens-hideout", false},
		{"s2d3qedj_yuans_room_inside", "s2d3qedj", "QEDJ", -251.97, 114.4, 63, "s2.d3qedj.kowloon-yuans-room", true},
		{"s2d3qedj_yuans_room_outside", "s2d3qedj", "QEDJ", -100, 114.4, 63, "s2.d3qedj.kowloon-yuans-room", false},
		{"s2d3qedj_sibling_world_isolated", "s2qedj", "QEDJ", -251.97, 114.4, 63, "s2.d3qedj.kowloon-yuans-room", false},
		{"s2d3qdkj_yuanda_zhu_inside", "s2d3qdkj", "QDKJ", -171.896, 136, 71.192, "s2.d3qdkj.kowloon-yuanda-zhu", true},
		{"s2d3qdkj_yuanda_zhu_outside", "s2d3qdkj", "QDKJ", -50, 136, 71.192, "s2.d3qdkj.kowloon-yuanda-zhu", false},
		{"s2d3qdkj_sibling_world_isolated", "s2qdkj", "QDKJ", -171.896, 136, 71.192, "s2.d3qdkj.kowloon-yuanda-zhu", false},
		{"s2d3qfrr_yellow_head_rooftop_inside", "s2d3qfrr", "QFRR", -264.9, 241.3, 137.07, "s2.d3qfrr.kowloon-yellow-head-rooftop", true},
		{"s2d3qfrr_yellow_head_rooftop_outside", "s2d3qfrr", "QFRR", -150, 241.3, 137.07, "s2.d3qfrr.kowloon-yellow-head-rooftop", false},
		{"s2d3qfrr_sibling_world_isolated", "s2qfrr", "QFRR", -264.9, 241.3, 137.07, "s2.d3qfrr.kowloon-yellow-head-rooftop", false},
		{"s2d4krh1_langhuishan_inside", "s2d4krh1", "KRH1", -1428.175, 100.581, 808.588, "s2.d4krh1.guilin-langhuishan", true},
		{"s2d4krh1_langhuishan_outside", "s2d4krh1", "KRH1", -1300, 100.581, 808.588, "s2.d4krh1.guilin-langhuishan", false},
		{"s2d4krh1_sibling_world_isolated", "s2krh1", "KRH1", -1428.175, 100.581, 808.588, "s2.d4krh1.guilin-langhuishan", false},
		{"s2d4kww1_path_to_bailu_inside", "s2d4kww1", "KWW1", -83.969, 99.5, 225.884, "s2.d4kww1.guilin-path-to-bailu", true},
		{"s2d4kww1_path_to_bailu_outside", "s2d4kww1", "KWW1", 20, 99.5, 225.884, "s2.d4kww1.guilin-path-to-bailu", false},
		{"s2d4kww1_sibling_world_isolated", "s2kww1", "KWW1", -83.969, 99.5, 225.884, "s2.d4kww1.guilin-path-to-bailu", false},
		{"s2d4ksh1_shenhuas_house_inside", "s2d4ksh1", "KSH1", -213.801, 91.685, 231.166, "s2.d4ksh1.guilin-shenhuas-house", true},
		{"s2d4ksh1_shenhuas_house_outside", "s2d4ksh1", "KSH1", -100, 91.685, 231.166, "s2.d4ksh1.guilin-shenhuas-house", false},
		{"s2d4ksh1_sibling_world_isolated", "s2ksh1", "KSH1", -213.801, 91.685, 231.166, "s2.d4ksh1.guilin-shenhuas-house", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			facts := scriptevent.AuthoritativeActorBounds(tc.world, tc.area, "AKIR", tc.x, tc.y, tc.z, 0)
			got, known := facts["AKIR"][tc.region]
			if !known || got != tc.want {
				t.Fatalf("AuthoritativeActorBounds(%s,%s)[%s] = (%v, known=%v), want (%v, known=true)", tc.world, tc.area, tc.region, got, known, tc.want)
			}
		})
	}
}

func TestShenmue2StorySliceCompilesAndPreviewsCleanly(t *testing.T) {
	compilerPath := os.Getenv("NEW_YOKOSUKA_YARN_COMPILER")
	if compilerPath == "" {
		t.Skip("Yarn compiler required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	compiler, err := scriptcontent.NewProcessCompiler(compilerPath)
	if err != nil {
		t.Fatal(err)
	}
	bridge, err := scriptruntime.NewBridge(compilerPath)
	if err != nil {
		t.Fatal(err)
	}
	runner, err := scriptevent.NewPreviewRunner(bridge)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"closing-credits",
		"s2-opening",
		"s2-bag-theft",
		"s2-wong-chase",
		"s2-guest-house",
		"s2-yan-tin",
		"s2-man-mo-temple",
		"s2-da-yuan",
		"s2-wude-jianmin",
		"s2-wude-zhangyu",
		"s2-wude-zhoushan",
		"s2-wude-guixiang",
		"s2-man-mo-chores",
		"s2-da-yuan-ending",
		"s2-chawan-sign",
		"s2-airing-books",
		"s2-man-mo-bistro",
		"s2-beverly-hills-wharf",
		"s2-ren-of-the-heavens",
		"s2-kowloon-arrival",
		"s2-kowloon-rens-hideout",
		"s2-kowloon-yuans-room",
		"s2-kowloon-yuanda-zhu",
		"s2-kowloon-yellow-head-rooftop",
		"s2-guilin-langhuishan",
		"s2-guilin-path-to-bailu",
		"s2-guilin-shenhuas-house",
	} {
		t.Run(name, func(t *testing.T) {
			def, ok := Lookup(name)
			if !ok {
				t.Fatalf("missing official script %q", name)
			}
			compiled, err := compiler.Compile(ctx, def.Slug+".yarn", def.SourceText)
			if err != nil || !compiled.Valid {
				t.Fatalf("compile %s failed: err=%v diagnostics=%+v", def.Slug, err, compiled.Diagnostics)
			}
			if len(def.TestFixtures) == 0 {
				t.Fatalf("expected at least one preview fixture for %s", def.Slug)
			}
			for _, fixture := range def.TestFixtures {
				var state scriptevent.PreviewFixture
				if err := json.Unmarshal(fixture.Fixture, &state); err != nil {
					t.Fatal(err)
				}
				result, err := runner.Preview(ctx, scriptevent.PreviewRequest{
					Program:   compiled.Program,
					StartNode: fixture.StartNode,
					Lines:     compiled.Lines,
					Fixture:   state,
				})
				if err != nil {
					t.Fatalf("preview %s/%s failed: %v", def.Slug, fixture.Name, err)
				}
				if result.Outcome != "complete" {
					t.Fatalf("preview %s/%s outcome = %q, want complete", def.Slug, fixture.Name, result.Outcome)
				}
			}
		})
	}
}

type sliceMemoryRepo struct {
	scripts   []store.PublishedScriptEvent
	state     store.CharacterScriptState
	worldID   string
	clock     time.Time
	nextRunID int64
	cancelled int
	lastRun   []store.ScriptEffect
}

func (r *sliceMemoryRepo) cloneState() store.CharacterScriptState {
	copyState := r.state
	copyState.Flags = maps.Clone(r.state.Flags)
	if copyState.Flags == nil {
		copyState.Flags = map[string]bool{}
	}
	copyState.Progress = maps.Clone(r.state.Progress)
	if copyState.Progress == nil {
		copyState.Progress = map[string]float64{}
	}
	copyState.Inventory = maps.Clone(r.state.Inventory)
	if copyState.Inventory == nil {
		copyState.Inventory = map[string]int{}
	}
	return copyState
}

func (r *sliceMemoryRepo) StartPublishedScriptEventExcluding(_ context.Context, accountID, characterID int64, selector scriptcontent.TriggerSelector, excluded []int64) (store.PublishedScriptEvent, error) {
	var candidates []store.PublishedScriptEvent
	for _, s := range r.scripts {
		if s.Trigger.Kind != selector.Kind || s.Trigger.Area != selector.Area {
			continue
		}
		if slices.Contains(excluded, s.VersionID) {
			continue
		}
		candidates = append(candidates, s)
	}
	if len(candidates) == 0 {
		return store.PublishedScriptEvent{}, store.ErrNotFound
	}
	r.nextRunID++
	chosen := candidates[0]
	chosen.RunID = r.nextRunID
	chosen.AccountID = accountID
	chosen.CharacterID = characterID
	chosen.LeaseToken = "lease"
	chosen.State = r.cloneState()
	return chosen, nil
}

func (r *sliceMemoryRepo) RenewScriptEvent(context.Context, int64, string) (time.Time, error) {
	return time.Now().Add(time.Minute), nil
}

func (r *sliceMemoryRepo) CancelScriptEvent(context.Context, int64, string) error {
	r.cancelled++
	return nil
}

func (r *sliceMemoryRepo) FailScriptEvent(context.Context, int64, string, string, string) error {
	return nil
}

func (r *sliceMemoryRepo) PassScriptEvent(context.Context, int64, string, int64, []store.ScriptEffect) (int64, error) {
	return r.state.Revision, nil
}

func (r *sliceMemoryRepo) RecordScriptEventStep(context.Context, int64, string, store.ScriptEventTraceStep) error {
	return nil
}

func (r *sliceMemoryRepo) CompleteScriptEvent(_ context.Context, _ int64, _ string, _ int64, effects []store.ScriptEffect) (int64, error) {
	r.lastRun = slices.Clone(effects)
	for _, effect := range effects {
		switch effect.Name {
		case "set_flag":
			r.state.Flags[*effect.Arguments[0].Value] = true
		case "clear_flag":
			delete(r.state.Flags, *effect.Arguments[0].Value)
		case "grant_hkd":
			amount, err := strconv.ParseInt(*effect.Arguments[0].Value, 10, 64)
			if err != nil {
				return 0, err
			}
			r.state.HKD += amount
		case "spend_hkd":
			amount, err := strconv.ParseInt(*effect.Arguments[0].Value, 10, 64)
			if err != nil {
				return 0, err
			}
			r.state.HKD -= amount
		case "travel_story":
			dest, err := scriptcontent.ResolveStoryDestination(*effect.Arguments[0].Value)
			if err != nil {
				return 0, err
			}
			r.worldID = dest.WorldID
		case "set_story_clock":
			parsed, err := time.Parse(time.RFC3339, *effect.Arguments[0].Value)
			if err != nil {
				return 0, err
			}
			r.clock = parsed
		}
	}
	r.state.Revision++
	return r.state.Revision, nil
}

func TestShenmue2StorySliceFullChainCancelRetryAndFreeRoamIsolation(t *testing.T) {
	compilerPath := os.Getenv("NEW_YOKOSUKA_YARN_COMPILER")
	if compilerPath == "" {
		t.Skip("Yarn compiler required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	compiler, err := scriptcontent.NewProcessCompiler(compilerPath)
	if err != nil {
		t.Fatal(err)
	}
	bridge, err := scriptruntime.NewBridge(compilerPath)
	if err != nil {
		t.Fatal(err)
	}

	catalogOrder := []string{
		"closing-credits",
		"s2-opening",
		"s2-bag-theft",
		"s2-wong-chase",
		"s2-guest-house",
		"s2-yan-tin",
		"s2-man-mo-temple",
		"s2-da-yuan",
		"s2-wude-jianmin",
		"s2-wude-zhangyu",
		"s2-wude-zhoushan",
		"s2-wude-guixiang",
		"s2-man-mo-chores",
		"s2-da-yuan-ending",
		"s2-chawan-sign",
		"s2-airing-books",
		"s2-man-mo-bistro",
		"s2-beverly-hills-wharf",
		"s2-ren-of-the-heavens",
		"s2-kowloon-arrival",
		"s2-kowloon-rens-hideout",
		"s2-kowloon-yuans-room",
		"s2-kowloon-yuanda-zhu",
		"s2-kowloon-yellow-head-rooftop",
		"s2-guilin-langhuishan",
		"s2-guilin-path-to-bailu",
		"s2-guilin-shenhuas-house",
	}
	var published []store.PublishedScriptEvent
	for idx, name := range catalogOrder {
		def, ok := Lookup(name)
		if !ok {
			t.Fatalf("missing catalog script %q", name)
		}
		compiled, err := compiler.Compile(ctx, def.Slug+".yarn", def.SourceText)
		if err != nil || !compiled.Valid {
			t.Fatalf("compile %s: err=%v diagnostics=%+v", def.Slug, err, compiled.Diagnostics)
		}
		published = append(published, store.PublishedScriptEvent{
			ScriptID:   int64(idx + 1),
			VersionID:  int64(100 + idx),
			ScriptSlug: def.Slug,
			EntryNode:  "Start",
			Trigger: scriptcontent.TriggerSelector{
				Kind: def.Triggers[0].Kind,
				Area: def.Triggers[0].Area,
			},
			Program: compiled.Program,
			Lines:   compiled.Lines,
		})
	}

	makeFacts := func(world, area string, clock time.Time, x, y, z float64) scriptevent.WorldFacts {
		date := scriptevent.CalendarDate{Year: clock.Year(), Month: int(clock.Month()), Day: clock.Day()}
		hour := float64(clock.Hour()) + float64(clock.Minute())/60.0
		return scriptevent.WorldFacts{
			GameDate:    &date,
			GameHour:    &hour,
			ActorBounds: scriptevent.AuthoritativeActorBounds(world, area, "AKIR", x, y, z, 0),
		}
	}

	// 1. Free Roam isolation: none of the 5 scripts may fire or mutate yen/HKD/inventory/flags.
	t.Run("free_roam_isolation", func(t *testing.T) {
		repo := &sliceMemoryRepo{
			scripts: published,
			worldID: "s1-voyage",
			clock:   time.Date(1986, 12, 28, 10, 0, 0, 0, time.UTC),
			state: store.CharacterScriptState{
				PlayMode:         store.FreeRoamMode,
				OpeningCompleted: true,
				Yen:              22836,
				HKD:              0,
				Inventory:        map[string]int{"letter_of_introduction": 1, "capsule_toy": 2},
				Flags: map[string]bool{
					"story.s1.departure.completed":         true,
					"story.s1.closing-credits.completed":   true,
					"story.s2.opening.completed":           true,
					"story.s2.bag-theft.completed":         true,
					"story.s2.bag-recovered.completed":     true,
					"story.s2.guest-house-night.completed": true,
					"story.s2.yan-tin.completed":           true,
					"story.s2.man-mo-temple.completed":     true,
					"story.s2.da-yuan.completed":           true,
					"story.s2.wude-jianmin.completed":      true,
					"story.s2.wude-zhangyu.completed":      true,
					"story.s2.wude-zhoushan.completed":     true,
					"story.s2.wude-guixiang.completed":     true,
					"story.s2.man-mo-chores.completed":     true,
					"story.s2.da-yuan-ending.completed":    true,
					"story.s2.chawan-sign.completed":       true,
					"story.s2.airing-books.completed":      true,
					"story.s2.man-mo-bistro.completed":     true,
					"story.s2.beverly-hills-wharf.completed": true,
				},
			},
		}
		engine, err := scriptevent.New(repo, bridge)
		if err != nil {
			t.Fatal(err)
		}
		for _, probe := range []struct {
			world, area string
			x, y, z     float64
		}{
			{"s1-voyage", "MEND", 0.742, 6.278, 31.292},
			{"s2ar01", "AR01", 0, 0, 0},
			{"s2ar02", "AR02", 0, 0, 0},
			{"s2wsy0", "WSY0", 0, 0, 0},
			{"s2wka0", "WKA0", -66.5, 102.55, 300.8},
			{"s2wb01", "WB01", -337, 127, 257.5},
			{"s2wta0", "WTA0", -245.75, 108.66, 228.6},
			{"s2wk00", "WK00", -148.7, 102.25, 184.1},
			{"s2wn00", "WN00", -205.2, 104.5, 214.2},
			{"s2wesm", "WESM", -150.4, 102.15, 96.2},
			{"s2wt00", "WT00", -164.1, 104.5, 271.5},
			{"s2d2wbbk", "WBBK", -290.215, 116.85, 280.737},
			{"s2d2tofb", "TOFB", -176.6, 102.25, 205.7},
			{"s2d2ab00", "AB00", -263.737, 100, 470.045},
			{"s2d2ak00", "AK00", -241.632, 100.102, 298},
			{"s2d3q100", "Q100", -213.177, 100, 206.991},
			{"s2d3qrr0", "QRR0", -104.322, 89.275, 149.72},
			{"s2d3qedj", "QEDJ", -251.97, 114.4, 63},
			{"s2d3qdkj", "QDKJ", -171.896, 136, 71.192},
			{"s2d3qfrr", "QFRR", -264.9, 241.3, 137.07},
			{"s2d4krh1", "KRH1", -1428.175, 100.581, 808.588},
			{"s2d4kww1", "KWW1", -83.969, 99.5, 225.884},
			{"s2d4ksh1", "KSH1", -213.801, 91.685, 231.166},
		} {
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: probe.area}, makeFacts(probe.world, probe.area, repo.clock, probe.x, probe.y, probe.z))
			if err != nil {
				t.Fatal(err)
			}
			if y.RuntimeEvent.Type != "declined" {
				t.Fatalf("Free Roam admitted %s/%s: %+v", probe.world, probe.area, y)
			}
		}
		if repo.state.Yen != 22836 || repo.state.HKD != 0 || repo.state.Inventory["capsule_toy"] != 2 {
			t.Fatalf("Free Roam state mutated: %+v", repo.state)
		}
	})

	// 2. Full two-checkpoint S1 -> S2 -> Disc 1 Hong Kong chain with cancel/retry at every stage.
	t.Run("full_chain_with_cancel_and_retry", func(t *testing.T) {
		repo := &sliceMemoryRepo{
			scripts: published,
			worldID: "s1-voyage",
			clock:   time.Date(1986, 12, 28, 10, 0, 0, 0, time.UTC),
			state: store.CharacterScriptState{
				PlayMode:         store.StoryMode,
				OpeningCompleted: true,
				Yen:              22836,
				HKD:              0,
				Inventory:        map[string]int{"letter_of_introduction": 1, "nozomi_amulet": 1, "capsule_toy": 2},
				Flags:            map[string]bool{"story.s1.departure.completed": true},
			},
		}
		engine, err := scriptevent.New(repo, bridge)
		if err != nil {
			t.Fatal(err)
		}

		// Out-of-order check: AR01 opening cannot start before closing credits complete.
		y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "AR01"}, makeFacts("s2ar01", "AR01", repo.clock, 0, 0, 0))
		if err != nil || y.RuntimeEvent.Type != "declined" {
			t.Fatalf("expected AR01 opening to be declined before credits: y=%+v err=%v", y, err)
		}

		runStageWithCancelAndRetry := func(area, world string, x, yPos, z float64, wantSlug, wantActivity string) scriptevent.Yield {
			t.Helper()
			prevRevision := repo.state.Revision
			prevWorld := repo.worldID
			prevClock := repo.clock
			prevHKD := repo.state.HKD
			prevFlags := maps.Clone(repo.state.Flags)

			// First attempt: start then cancel (Escape).
			startYield, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: area}, makeFacts(world, area, repo.clock, x, yPos, z))
			if err != nil {
				t.Fatalf("%s start failed: %v", wantSlug, err)
			}
			if startYield.ScriptSlug != wantSlug || startYield.RuntimeEvent.Name != "start_activity" || *startYield.RuntimeEvent.Arguments[0].Value != wantActivity {
				t.Fatalf("unexpected start for %s: slug=%s event=%+v", wantSlug, startYield.ScriptSlug, startYield.RuntimeEvent)
			}
			if _, err := engine.Advance(ctx, 1, 2, startYield.RunID, scriptruntime.Cancel()); err != nil {
				t.Fatalf("%s cancel failed: %v", wantSlug, err)
			}
			if repo.state.Revision != prevRevision || repo.worldID != prevWorld || !repo.clock.Equal(prevClock) || repo.state.HKD != prevHKD || !maps.Equal(repo.state.Flags, prevFlags) {
				t.Fatalf("%s cancel mutated state: world=%s clock=%s hkd=%d flags=%v", wantSlug, repo.worldID, repo.clock, repo.state.HKD, repo.state.Flags)
			}

			// Retry: start then drive through activity, dialogue choices, QTEs, and combats to completion.
			curYield, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: area}, makeFacts(world, area, repo.clock, x, yPos, z))
			if err != nil {
				t.Fatalf("%s retry start failed: %v", wantSlug, err)
			}
			if curYield.ScriptSlug != wantSlug || curYield.RuntimeEvent.Name != "start_activity" || *curYield.RuntimeEvent.Arguments[0].Value != wantActivity {
				t.Fatalf("unexpected retry for %s: slug=%s event=%+v", wantSlug, curYield.ScriptSlug, curYield.RuntimeEvent)
			}
			curYield, err = engine.Advance(ctx, 1, 2, curYield.RunID, scriptruntime.Continue())
			if err != nil {
				t.Fatalf("%s advance after activity failed: %v", wantSlug, err)
			}
			for step := 0; step < 64 && curYield.RuntimeEvent.Type != "complete"; step++ {
				var input scriptruntime.Input
				switch {
				case curYield.Challenge != nil:
					if !curYield.Challenge.Ready {
						input = scriptruntime.Input{Type: "challengeReady", ChallengeToken: curYield.Challenge.Token}
					} else {
						input = scriptruntime.Input{Type: "challengeResult", ChallengeToken: curYield.Challenge.Token, ChallengeOutcome: "success"}
					}
				case curYield.Combat != nil:
					if !curYield.Combat.Ready {
						input = scriptruntime.Input{Type: "combatReady", CombatToken: curYield.Combat.Token}
					} else {
						input = scriptruntime.Input{Type: "combatResult", CombatToken: curYield.Combat.Token, Combat: &scriptruntime.CombatResult{Outcome: "success"}}
					}
				case curYield.RuntimeEvent.Type == "options":
					if len(curYield.Options) == 0 {
						t.Fatalf("%s yielded empty options: %+v", wantSlug, curYield)
					}
					input = scriptruntime.Select(curYield.Options[0].ID)
				default:
					input = scriptruntime.Continue()
				}
				curYield, err = engine.Advance(ctx, 1, 2, curYield.RunID, input)
				if err != nil {
					t.Fatalf("%s interactive step %d failed: %v", wantSlug, step, err)
				}
			}
			if curYield.RuntimeEvent.Type != "complete" {
				t.Fatalf("%s did not complete: %+v", wantSlug, curYield)
			}
			return curYield
		}

		// Stage 1: Checkpoint 1 — S1 closing credits -> monotonic date jump + travel to s2ar01.
		runStageWithCancelAndRetry("MEND", "s1-voyage", 0.742, 6.278, 31.292, "story-s1-closing-credits", "s1.voyage.closing-credits.scene")
		if !repo.state.Flags["story.s1.closing-credits.completed"] {
			t.Fatal("missing story.s1.closing-credits.completed")
		}
		if repo.worldID != "s2ar01" {
			t.Fatalf("world after credits = %q, want s2ar01", repo.worldID)
		}
		if want := time.Date(1987, 2, 23, 10, 0, 0, 0, time.UTC); !repo.clock.Equal(want) {
			t.Fatalf("clock after credits = %s, want %s", repo.clock.Format(time.RFC3339), want.Format(time.RFC3339))
		}
		if repo.state.HKD != 0 || repo.state.Yen != 22836 {
			t.Fatalf("credits unexpectedly modified currency: yen=%d hkd=%d", repo.state.Yen, repo.state.HKD)
		}

		// Stage 2: Checkpoint 2 — S2 opening in s2ar01 -> seed HKD (yen untouched) + notebook + travel to s2ar02.
		runStageWithCancelAndRetry("AR01", "s2ar01", 0, 0, 0, "story-s2-opening", "s2.ar01.opening.scene")
		if !repo.state.Flags["story.s2.opening.completed"] || !repo.state.Flags["notebook.s2.hong-kong-arrival"] {
			t.Fatalf("missing S2 opening flags: %v", repo.state.Flags)
		}
		if repo.state.HKD != 600 || repo.state.Yen != 22836 {
			t.Fatalf("currency after S2 opening = yen:%d hkd:%d, want yen:22836 hkd:600", repo.state.Yen, repo.state.HKD)
		}
		if repo.worldID != "s2ar02" {
			t.Fatalf("world after S2 opening = %q, want s2ar02", repo.worldID)
		}

		// Stage 3: Bag theft in s2ar02 -> sets flag + notebook without wiping Free Roam inventory.
		runStageWithCancelAndRetry("AR02", "s2ar02", 0, 0, 0, "story-s2-bag-theft", "s2.ar02.bag-theft.scene")
		if !repo.state.Flags["story.s2.bag-theft.completed"] || !repo.state.Flags["notebook.s2.bag-theft"] {
			t.Fatalf("missing bag-theft flags: %v", repo.state.Flags)
		}
		if repo.state.Inventory["letter_of_introduction"] != 1 || repo.state.Inventory["nozomi_amulet"] != 1 || repo.state.Inventory["capsule_toy"] != 2 {
			t.Fatalf("bag theft wiped inventory: %v", repo.state.Inventory)
		}

		// Stage 4: Wong chase in s2ar02 -> sets bag-recovered + notebook.
		runStageWithCancelAndRetry("AR02", "s2ar02", 0, 0, 0, "story-s2-wong-chase", "s2.ar02.wong-chase.scene")
		if !repo.state.Flags["story.s2.bag-recovered.completed"] || !repo.state.Flags["notebook.s2.bag-recovered"] {
			t.Fatalf("missing bag-recovered flags: %v", repo.state.Flags)
		}

		// Stage 5: Come Over Guest House in s2wsy0 -> spends HK$ 38 + sets guest-house-night + notebook + next morning 08:30 clock.
		repo.clock = time.Date(1987, 2, 23, 21, 0, 0, 0, time.UTC)
		runStageWithCancelAndRetry("WSY0", "s2wsy0", 0, 0, 0, "story-s2-guest-house", "s2.wsy0.guest-house.scene")
		if !repo.state.Flags["story.s2.guest-house-night.completed"] || !repo.state.Flags["notebook.s2.come-over-guest-house"] {
			t.Fatalf("missing guest-house flags: %v", repo.state.Flags)
		}
		if repo.state.HKD != 562 || repo.state.Yen != 22836 {
			t.Fatalf("currency after guest house = yen:%d hkd:%d, want yen:22836 hkd:562", repo.state.Yen, repo.state.HKD)
		}
		if want := time.Date(1987, 2, 24, 8, 30, 0, 0, time.UTC); !repo.clock.Equal(want) {
			t.Fatalf("clock after guest house = %s, want %s", repo.clock.Format(time.RFC3339), want.Format(time.RFC3339))
		}
		if repo.worldID != "s2wsy0" {
			t.Fatalf("world after guest house = %q, want s2wsy0", repo.worldID)
		}

		// Out-of-order check: Man Mo Temple and Da Yuan cannot start before Yan Tin completes.
		if y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "WB01"}, makeFacts("s2wb01", "WB01", repo.clock, -337, 127, 257.5)); err != nil || y.RuntimeEvent.Type != "declined" {
			t.Fatalf("expected WB01 Man Mo Temple to be declined before Yan Tin: y=%+v err=%v", y, err)
		}
		if y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "WTA0"}, makeFacts("s2wta0", "WTA0", repo.clock, -245.75, 108.66, 228.6)); err != nil || y.RuntimeEvent.Type != "declined" {
			t.Fatalf("expected WTA0 Da Yuan to be declined before Man Mo Temple: y=%+v err=%v", y, err)
		}

		// Stage 6: Yan Tin Apartments in s2wka0 -> sets yan-tin + notebook + travels to s2wb01.
		runStageWithCancelAndRetry("WKA0", "s2wka0", -66.5, 102.55, 300.8, "story-s2-yan-tin", "s2.wka0.yan-tin.scene")
		if !repo.state.Flags["story.s2.yan-tin.completed"] || !repo.state.Flags["notebook.s2.yan-tin"] {
			t.Fatalf("missing yan-tin flags: %v", repo.state.Flags)
		}
		if repo.worldID != "s2wb01" {
			t.Fatalf("world after yan-tin = %q, want s2wb01", repo.worldID)
		}
		if repo.state.Yen != 22836 || repo.state.HKD != 562 || repo.state.Inventory["letter_of_introduction"] != 1 || repo.state.Inventory["nozomi_amulet"] != 1 || repo.state.Inventory["capsule_toy"] != 2 {
			t.Fatalf("yan-tin unexpectedly mutated currency or inventory: yen=%d hkd=%d inv=%v", repo.state.Yen, repo.state.HKD, repo.state.Inventory)
		}

		// Stage 7: Man Mo Temple in s2wb01 -> sets man-mo-temple + notebook + travels to s2wta0.
		runStageWithCancelAndRetry("WB01", "s2wb01", -337, 127, 257.5, "story-s2-man-mo-temple", "s2.wb01.man-mo-temple.scene")
		if !repo.state.Flags["story.s2.man-mo-temple.completed"] || !repo.state.Flags["notebook.s2.man-mo-temple"] {
			t.Fatalf("missing man-mo-temple flags: %v", repo.state.Flags)
		}
		if repo.worldID != "s2wta0" {
			t.Fatalf("world after man-mo-temple = %q, want s2wta0", repo.worldID)
		}
		if repo.state.Yen != 22836 || repo.state.HKD != 562 || repo.state.Inventory["letter_of_introduction"] != 1 || repo.state.Inventory["nozomi_amulet"] != 1 || repo.state.Inventory["capsule_toy"] != 2 {
			t.Fatalf("man-mo-temple unexpectedly mutated currency or inventory: yen=%d hkd=%d inv=%v", repo.state.Yen, repo.state.HKD, repo.state.Inventory)
		}

		// Out-of-order check: Wude Jianmin cannot start before Da Yuan completes.
		if y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "WK00"}, makeFacts("s2wk00", "WK00", repo.clock, -148.7, 102.25, 184.1)); err != nil || y.RuntimeEvent.Type != "declined" {
			t.Fatalf("expected WK00 Wude Jianmin to be declined before Da Yuan: y=%+v err=%v", y, err)
		}

		// Stage 8: Da Yuan Apartments in s2wta0 -> sets da-yuan + notebook + travels to s2wk00.
		runStageWithCancelAndRetry("WTA0", "s2wta0", -245.75, 108.66, 228.6, "story-s2-da-yuan", "s2.wta0.da-yuan.scene")
		if !repo.state.Flags["story.s2.da-yuan.completed"] || !repo.state.Flags["notebook.s2.da-yuan"] {
			t.Fatalf("missing da-yuan flags: %v", repo.state.Flags)
		}
		if repo.worldID != "s2wk00" {
			t.Fatalf("world after da-yuan = %q, want s2wk00", repo.worldID)
		}
		if repo.state.Yen != 22836 || repo.state.HKD != 562 || repo.state.Inventory["letter_of_introduction"] != 1 || repo.state.Inventory["nozomi_amulet"] != 1 || repo.state.Inventory["capsule_toy"] != 2 {
			t.Fatalf("da-yuan unexpectedly mutated currency or inventory: yen=%d hkd=%d inv=%v", repo.state.Yen, repo.state.HKD, repo.state.Inventory)
		}

		// Stages 9–19: Complete Disc 1 Hong Kong arc + Disc 2 Hong Kong arc through Ren of the Heavens.
		linearStages := []struct {
			stage         int
			area          string
			world         string
			x, y, z       float64
			slug          string
			activity      string
			completedFlag string
			notebookFlag  string
			wantWorld     string
		}{
			{9, "WK00", "s2wk00", -148.7, 102.25, 184.1, "story-s2-wude-jianmin", "s2.wk00.wude-jianmin.scene", "story.s2.wude-jianmin.completed", "notebook.s2.wude-jianmin", "s2wn00"},
			{10, "WN00", "s2wn00", -205.2, 104.5, 214.2, "story-s2-wude-zhangyu", "s2.wn00.wude-zhangyu.scene", "story.s2.wude-zhangyu.completed", "notebook.s2.wude-zhangyu", "s2wesm"},
			{11, "WESM", "s2wesm", -150.4, 102.15, 96.2, "story-s2-wude-zhoushan", "s2.wesm.wude-zhoushan.scene", "story.s2.wude-zhoushan.completed", "notebook.s2.wude-zhoushan", "s2wk00"},
			{12, "WK00", "s2wk00", -148.7, 102.25, 184.1, "story-s2-wude-guixiang", "s2.wk00.wude-guixiang.scene", "story.s2.wude-guixiang.completed", "notebook.s2.wude-guixiang", "s2wb01"},
			{13, "WB01", "s2wb01", -337, 127, 257.5, "story-s2-man-mo-chores", "s2.wb01.man-mo-chores.scene", "story.s2.man-mo-chores.completed", "notebook.s2.man-mo-chores", "s2wta0"},
			{14, "WTA0", "s2wta0", -245.75, 108.66, 228.6, "story-s2-da-yuan-ending", "s2.wta0.da-yuan-ending.scene", "story.s2.da-yuan-ending.completed", "notebook.s2.da-yuan-ending", "s2wt00"},
			{15, "WT00", "s2wt00", -164.1, 104.5, 271.5, "story-s2-chawan-sign", "s2.wt00.chawan-sign.scene", "story.s2.chawan-sign.completed", "notebook.s2.chawan-sign", "s2d2wbbk"},
			{16, "WBBK", "s2d2wbbk", -290.215, 116.85, 280.737, "story-s2-airing-books", "s2.d2wbbk.airing-books.scene", "story.s2.airing-books.completed", "notebook.s2.airing-books", "s2d2tofb"},
			{17, "TOFB", "s2d2tofb", -176.6, 102.25, 205.7, "story-s2-man-mo-bistro", "s2.d2tofb.man-mo-bistro.scene", "story.s2.man-mo-bistro.completed", "notebook.s2.man-mo-bistro", "s2d2ab00"},
			{18, "AB00", "s2d2ab00", -263.737, 100, 470.045, "story-s2-beverly-hills-wharf", "s2.d2ab00.beverly-hills-wharf.scene", "story.s2.beverly-hills-wharf.completed", "notebook.s2.beverly-hills-wharf", "s2d2ak00"},
			{19, "AK00", "s2d2ak00", -241.632, 100.102, 298, "story-s2-ren-of-the-heavens", "s2.d2ak00.ren-of-the-heavens.scene", "story.s2.ren-of-the-heavens.completed", "notebook.s2.ren-of-the-heavens", "s2d3q100"},
			{20, "Q100", "s2d3q100", -213.177, 100, 206.991, "story-s2-kowloon-arrival", "s2.d3q100.kowloon-arrival.scene", "story.s2.kowloon-arrival.completed", "notebook.s2.kowloon-arrival", "s2d3qrr0"},
			{21, "QRR0", "s2d3qrr0", -104.322, 89.275, 149.72, "story-s2-kowloon-rens-hideout", "s2.d3qrr0.kowloon-rens-hideout.scene", "story.s2.kowloon-rens-hideout.completed", "notebook.s2.kowloon-rens-hideout", "s2d3qedj"},
			{22, "QEDJ", "s2d3qedj", -251.97, 114.4, 63, "story-s2-kowloon-yuans-room", "s2.d3qedj.kowloon-yuans-room.scene", "story.s2.kowloon-yuans-room.completed", "notebook.s2.kowloon-yuans-room", "s2d3qdkj"},
			{23, "QDKJ", "s2d3qdkj", -171.896, 136, 71.192, "story-s2-kowloon-yuanda-zhu", "s2.d3qdkj.kowloon-yuanda-zhu.scene", "story.s2.kowloon-yuanda-zhu.completed", "notebook.s2.kowloon-yuanda-zhu", "s2d3qfrr"},
			{24, "QFRR", "s2d3qfrr", -264.9, 241.3, 137.07, "story-s2-kowloon-yellow-head-rooftop", "s2.d3qfrr.kowloon-yellow-head-rooftop.scene", "story.s2.kowloon-yellow-head-rooftop.completed", "notebook.s2.kowloon-yellow-head-rooftop", "s2d4krh1"},
			{25, "KRH1", "s2d4krh1", -1428.175, 100.581, 808.588, "story-s2-guilin-langhuishan", "s2.d4krh1.guilin-langhuishan.scene", "story.s2.guilin-langhuishan.completed", "notebook.s2.guilin-langhuishan", "s2d4kww1"},
			{26, "KWW1", "s2d4kww1", -83.969, 99.5, 225.884, "story-s2-guilin-path-to-bailu", "s2.d4kww1.guilin-path-to-bailu.scene", "story.s2.guilin-path-to-bailu.completed", "notebook.s2.guilin-path-to-bailu", "s2d4ksh1"},
			{27, "KSH1", "s2d4ksh1", -213.801, 91.685, 231.166, "story-s2-guilin-shenhuas-house", "s2.d4ksh1.guilin-shenhuas-house.scene", "story.s2.guilin-shenhuas-house.completed", "notebook.s2.guilin-shenhuas-house", "s2d4ksh1"},
		}
		for idx, st := range linearStages {
			// Verify the next stage cannot trigger out of order before the current stage completes.
			if idx+1 < len(linearStages) {
				next := linearStages[idx+1]
				if y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: next.area}, makeFacts(next.world, next.area, repo.clock, next.x, next.y, next.z)); err != nil || y.RuntimeEvent.Type != "declined" {
					t.Fatalf("expected Stage %d (%s) to be declined before Stage %d completes: y=%+v err=%v", next.stage, next.slug, st.stage, y, err)
				}
			}

			runStageWithCancelAndRetry(st.area, st.world, st.x, st.y, st.z, st.slug, st.activity)
			if !repo.state.Flags[st.completedFlag] || !repo.state.Flags[st.notebookFlag] {
				t.Fatalf("Stage %d (%s) missing flags (%s, %s): %v", st.stage, st.slug, st.completedFlag, st.notebookFlag, repo.state.Flags)
			}
			if repo.worldID != st.wantWorld {
				t.Fatalf("world after Stage %d (%s) = %q, want %q", st.stage, st.slug, repo.worldID, st.wantWorld)
			}
			if repo.state.Yen != 22836 || repo.state.HKD != 562 || repo.state.Inventory["letter_of_introduction"] != 1 || repo.state.Inventory["nozomi_amulet"] != 1 || repo.state.Inventory["capsule_toy"] != 2 {
				t.Fatalf("Stage %d (%s) unexpectedly mutated currency or inventory: yen=%d hkd=%d inv=%v", st.stage, st.slug, repo.state.Yen, repo.state.HKD, repo.state.Inventory)
			}
		}

		// Re-entering any completed stage must be declined.
		for _, probe := range []struct {
			world, area string
			x, y, z     float64
		}{
			{"s1-voyage", "MEND", 0.742, 6.278, 31.292},
			{"s2ar01", "AR01", 0, 0, 0},
			{"s2ar02", "AR02", 0, 0, 0},
			{"s2wsy0", "WSY0", 0, 0, 0},
			{"s2wka0", "WKA0", -66.5, 102.55, 300.8},
			{"s2wb01", "WB01", -337, 127, 257.5},
			{"s2wta0", "WTA0", -245.75, 108.66, 228.6},
			{"s2wk00", "WK00", -148.7, 102.25, 184.1},
			{"s2wn00", "WN00", -205.2, 104.5, 214.2},
			{"s2wesm", "WESM", -150.4, 102.15, 96.2},
			{"s2wt00", "WT00", -164.1, 104.5, 271.5},
			{"s2d2wbbk", "WBBK", -290.215, 116.85, 280.737},
			{"s2d2tofb", "TOFB", -176.6, 102.25, 205.7},
			{"s2d2ab00", "AB00", -263.737, 100, 470.045},
			{"s2d2ak00", "AK00", -241.632, 100.102, 298},
			{"s2d3q100", "Q100", -213.177, 100, 206.991},
			{"s2d3qrr0", "QRR0", -104.322, 89.275, 149.72},
			{"s2d3qedj", "QEDJ", -251.97, 114.4, 63},
			{"s2d3qdkj", "QDKJ", -171.896, 136, 71.192},
			{"s2d3qfrr", "QFRR", -264.9, 241.3, 137.07},
			{"s2d4krh1", "KRH1", -1428.175, 100.581, 808.588},
			{"s2d4kww1", "KWW1", -83.969, 99.5, 225.884},
			{"s2d4ksh1", "KSH1", -213.801, 91.685, 231.166},
		} {
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: probe.area}, makeFacts(probe.world, probe.area, repo.clock, probe.x, probe.y, probe.z))
			if err != nil || y.RuntimeEvent.Type != "declined" {
				t.Fatalf("completed stage %s/%s re-triggered: y=%+v err=%v", probe.world, probe.area, y, err)
			}
		}
	})
}

func TestShenmue2InteractiveGameplayBeatsPreview(t *testing.T) {
	compilerPath := os.Getenv("NEW_YOKOSUKA_YARN_COMPILER")
	if compilerPath == "" {
		t.Skip("Yarn compiler required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	compiler, err := scriptcontent.NewProcessCompiler(compilerPath)
	if err != nil {
		t.Fatal(err)
	}
	bridge, err := scriptruntime.NewBridge(compilerPath)
	if err != nil {
		t.Fatal(err)
	}
	runner, err := scriptevent.NewPreviewRunner(bridge)
	if err != nil {
		t.Fatal(err)
	}

	runPreview := func(t *testing.T, catalogName string, mutate func(*scriptevent.PreviewFixture)) scriptevent.PreviewResult {
		t.Helper()
		def, ok := Lookup(catalogName)
		if !ok {
			t.Fatalf("missing official script %q", catalogName)
		}
		compiled, err := compiler.Compile(ctx, def.Slug+".yarn", def.SourceText)
		if err != nil || !compiled.Valid {
			t.Fatalf("compile %s failed: err=%v diagnostics=%+v", def.Slug, err, compiled.Diagnostics)
		}
		var state scriptevent.PreviewFixture
		if err := json.Unmarshal(def.TestFixtures[0].Fixture, &state); err != nil {
			t.Fatal(err)
		}
		if mutate != nil {
			mutate(&state)
		}
		result, err := runner.Preview(ctx, scriptevent.PreviewRequest{
			Program:   compiled.Program,
			StartNode: def.TestFixtures[0].StartNode,
			Lines:     compiled.Lines,
			Fixture:   state,
		})
		if err != nil {
			t.Fatalf("preview %s failed: %v", def.Slug, err)
		}
		if result.Outcome != "complete" {
			t.Fatalf("preview %s outcome = %q, want complete", def.Slug, result.Outcome)
		}
		return result
	}

	t.Run("wong_chase_qte_failure_and_success", func(t *testing.T) {
		failRes := runPreview(t, "s2-wong-chase", func(f *scriptevent.PreviewFixture) {
			f.ActivityResults = map[string]string{"s2.ar02.wong-chase.qte": "failure"}
			f.OptionSelections = []int{1} // Leave it for now
		})
		if failRes.State.Flags["story.s2.bag-recovered.completed"] || failRes.State.Flags["notebook.s2.bag-recovered"] {
			t.Fatalf("failed QTE unexpectedly set completion flags: %v", failRes.State.Flags)
		}

		winRes := runPreview(t, "s2-wong-chase", nil)
		if !winRes.State.Flags["story.s2.bag-recovered.completed"] || !winRes.State.Flags["notebook.s2.bag-recovered"] {
			t.Fatalf("successful QTE missing flags: %v", winRes.State.Flags)
		}
	})

	t.Run("guest_house_spend_hkd_and_decline", func(t *testing.T) {
		declineRes := runPreview(t, "s2-guest-house", func(f *scriptevent.PreviewFixture) {
			f.OptionSelections = []int{1} // Not right now
		})
		if declineRes.State.HKD != 600 || declineRes.State.Flags["story.s2.guest-house-night.completed"] {
			t.Fatalf("declining room mutated state: hkd=%d flags=%v", declineRes.State.HKD, declineRes.State.Flags)
		}

		rentRes := runPreview(t, "s2-guest-house", nil)
		if rentRes.State.HKD != 562 {
			t.Fatalf("HKD after renting room = %d, want 562", rentRes.State.HKD)
		}
		if !rentRes.State.Flags["story.s2.guest-house-night.completed"] || !rentRes.State.Flags["notebook.s2.come-over-guest-house"] {
			t.Fatalf("renting room missing flags: %v", rentRes.State.Flags)
		}
	})

	t.Run("wude_jianmin_spar_choices_and_combat", func(t *testing.T) {
		leaveRes := runPreview(t, "s2-wude-jianmin", func(f *scriptevent.PreviewFixture) {
			f.OptionSelections = []int{1} // Leave it for now
		})
		if leaveRes.State.Flags["story.s2.wude-jianmin.completed"] {
			t.Fatalf("leaving before spar set completion flag: %v", leaveRes.State.Flags)
		}

		lossRes := runPreview(t, "s2-wude-jianmin", func(f *scriptevent.PreviewFixture) {
			f.ActivityResults = map[string]string{"s2.d1.wude-jianmin.spar": "failure"}
			f.OptionSelections = []int{0, 1} // Spar -> Leave after loss
		})
		if lossRes.State.Flags["story.s2.wude-jianmin.completed"] {
			t.Fatalf("failed spar set completion flag: %v", lossRes.State.Flags)
		}

		winRes := runPreview(t, "s2-wude-jianmin", nil)
		if !winRes.State.Flags["story.s2.wude-jianmin.completed"] || !winRes.State.Flags["notebook.s2.wude-jianmin"] {
			t.Fatalf("successful spar missing flags: %v", winRes.State.Flags)
		}
	})

	t.Run("airing_books_both_dialogue_choices_converge", func(t *testing.T) {
		for _, choice := range []int{0, 1} {
			res := runPreview(t, "s2-airing-books", func(f *scriptevent.PreviewFixture) {
				f.OptionSelections = []int{choice}
			})
			if !res.State.Flags["story.s2.airing-books.completed"] || !res.State.Flags["notebook.s2.airing-books"] {
				t.Fatalf("airing-books choice %d missing flags: %v", choice, res.State.Flags)
			}
		}
	})

	t.Run("beverly_hills_wharf_qte_and_combat", func(t *testing.T) {
		qteFail := runPreview(t, "s2-beverly-hills-wharf", func(f *scriptevent.PreviewFixture) {
			f.ActivityResults = map[string]string{"s2.d2.wharf-chase.qte": "failure", "s2.d2.wharf-ambush": "success"}
			f.OptionSelections = []int{1}
		})
		if qteFail.State.Flags["story.s2.beverly-hills-wharf.completed"] {
			t.Fatalf("wharf QTE failure set completion flag: %v", qteFail.State.Flags)
		}

		fightFail := runPreview(t, "s2-beverly-hills-wharf", func(f *scriptevent.PreviewFixture) {
			f.ActivityResults = map[string]string{"s2.d2.wharf-chase.qte": "success", "s2.d2.wharf-ambush": "failure"}
			f.OptionSelections = []int{1}
		})
		if fightFail.State.Flags["story.s2.beverly-hills-wharf.completed"] {
			t.Fatalf("wharf combat failure set completion flag: %v", fightFail.State.Flags)
		}

		winRes := runPreview(t, "s2-beverly-hills-wharf", nil)
		if !winRes.State.Flags["story.s2.beverly-hills-wharf.completed"] || !winRes.State.Flags["notebook.s2.beverly-hills-wharf"] {
			t.Fatalf("wharf success missing flags: %v", winRes.State.Flags)
		}
	})

	t.Run("kowloon_rens_hideout_team_up_or_wait", func(t *testing.T) {
		waitRes := runPreview(t, "s2-kowloon-rens-hideout", func(f *scriptevent.PreviewFixture) {
			f.OptionSelections = []int{1} // Wait a moment
		})
		if waitRes.State.Flags["story.s2.kowloon-rens-hideout.completed"] {
			t.Fatalf("waiting at Ren's hideout set completion flag: %v", waitRes.State.Flags)
		}

		teamUpRes := runPreview(t, "s2-kowloon-rens-hideout", nil)
		if !teamUpRes.State.Flags["story.s2.kowloon-rens-hideout.completed"] || !teamUpRes.State.Flags["notebook.s2.kowloon-rens-hideout"] {
			t.Fatalf("teaming up with Ren missing flags: %v", teamUpRes.State.Flags)
		}
	})

	t.Run("kowloon_yellow_head_rooftop_combat_and_qte", func(t *testing.T) {
		fightFail := runPreview(t, "s2-kowloon-yellow-head-rooftop", func(f *scriptevent.PreviewFixture) {
			f.ActivityResults = map[string]string{"s2.d3.yellow-head-rooftop": "failure", "s2.d3.yellow-head-rooftop.qte": "success"}
			f.OptionSelections = []int{1}
		})
		if fightFail.State.Flags["story.s2.kowloon-yellow-head-rooftop.completed"] {
			t.Fatalf("rooftop fight failure set completion flag: %v", fightFail.State.Flags)
		}

		qteFail := runPreview(t, "s2-kowloon-yellow-head-rooftop", func(f *scriptevent.PreviewFixture) {
			f.ActivityResults = map[string]string{"s2.d3.yellow-head-rooftop": "success", "s2.d3.yellow-head-rooftop.qte": "failure"}
			f.OptionSelections = []int{1}
		})
		if qteFail.State.Flags["story.s2.kowloon-yellow-head-rooftop.completed"] {
			t.Fatalf("rooftop QTE failure set completion flag: %v", qteFail.State.Flags)
		}

		winRes := runPreview(t, "s2-kowloon-yellow-head-rooftop", nil)
		if !winRes.State.Flags["story.s2.kowloon-yellow-head-rooftop.completed"] || !winRes.State.Flags["notebook.s2.kowloon-yellow-head-rooftop"] {
			t.Fatalf("rooftop success missing flags: %v", winRes.State.Flags)
		}
	})

	t.Run("guilin_shenhuas_house_both_dialogue_choices_converge", func(t *testing.T) {
		for _, choice := range []int{0, 1} {
			res := runPreview(t, "s2-guilin-shenhuas-house", func(f *scriptevent.PreviewFixture) {
				f.OptionSelections = []int{choice}
			})
			if !res.State.Flags["story.s2.guilin-shenhuas-house.completed"] || !res.State.Flags["notebook.s2.guilin-shenhuas-house"] {
				t.Fatalf("shenhuas-house choice %d missing flags: %v", choice, res.State.Flags)
			}
		}
	})
}
