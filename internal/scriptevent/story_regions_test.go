package scriptevent

import (
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
	"math"
	"strconv"
	"testing"
	"time"
)

func TestAuthoredHallUsesAcceptedBrowserCoordinatesAndDoesNotReplaceNativeBounds(t *testing.T) {
	for _, p := range []struct {
		x, y, z float64
		inside  bool
	}{{-16.75, 0, 1, true}, {-17.6, 0, 4.1, false}, {16.75, 0, 1, false}, {-16.75, 5, 1, false}} {
		if got := AuthoritativeActorBounds("interior", "JOMO", "AKIR", p.x, p.y, p.z, 0)["AKIR"]["s1.jomo.first-allowance.hall"]; got != p.inside {
			t.Fatalf("bounds=%v for %+v", got, p)
		}
	}
	if len(AuthoritativeActorBounds("interior", "JOMO", "AKIR", math.NaN(), 0, 1, 0)) != 0 {
		t.Fatal("nonfinite position accepted")
	}
	if len(ReviewedActorBounds("JOMO", "AKIR", -16.75, 0, 1, 0)) != 0 {
		t.Fatal("authored volume became claimed native evidence")
	}
}

func TestRaceRegionDoesNotLeakIntoThePracticeWorldWithTheSameNativeArea(t *testing.T) {
	for _, world := range []string{"ma00", "ma00race"} {
		got := AuthoritativeActorBounds(world, "MA00", "AKIR", 63, 0, 99, 0)["AKIR"]["s1.ma00.workday-one-race"]
		if got != (world == "ma00race") {
			t.Fatalf("wrong race region for world %s: %v", world, got)
		}
	}
}

func TestNozomiApproachIncludesStreetButNotUpstairsArrival(t *testing.T) {
	for _, p := range []struct {
		x, y, z float64
		inside  bool
	}{
		{101.3, 0.0724, 100.08, true},
		{100.4, 2.7724, 99.9, false},
		{101.3, 0, 100.8, false},
	} {
		if got := AuthoritativeActorBounds("dobuita", "D000", "AKIR", p.x, p.y, p.z, 0)["AKIR"]["s1.d000.nozomi-after-parlor"]; got != p.inside {
			t.Fatalf("Nozomi bounds=%v for %+v", got, p)
		}
	}
}

func TestFukuTravelAdviceExcludesDoorOpeningAlignment(t *testing.T) {
	for _, p := range []struct {
		x, y, z float64
		inside  bool
	}{
		{-21.89, 0, 0.31, false}, {-22.09458, 0, -1.100586, true},
	} {
		if got := AuthoritativeActorBounds("interior", "JOMO", "AKIR", p.x, p.y, p.z, 0)["AKIR"]["s1.jomo.fuku-travel-advice"]; got != p.inside {
			t.Fatalf("Fuku room bound=%v for %+v", got, p)
		}
	}
}

func TestPostChenHallDoesNotOverlapBedsideSleep(t *testing.T) {
	for _, p := range []struct {
		z             float64
		hall, bedtime bool
	}{{3.48, true, false}, {4.1, false, true}} {
		bounds := AuthoritativeActorBounds("interior", "JOMO", "AKIR", -17.6, 0, p.z, 0)["AKIR"]
		if bounds["s1.jomo.post-chen-home"] != p.hall || bounds["s1.jomo.hong-kong-savings"] != p.bedtime {
			t.Fatalf("unexpected hall/bedside bounds at z=%v: %+v", p.z, bounds)
		}
	}
}

func TestStoryQueriesUsePinnedCharacterAndAuthoritativeDate(t *testing.T) {
	date := CalendarDate{Year: 1986, Month: 12, Day: 3}
	state := eventState{CharacterScriptState: store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true}, facts: WorldFacts{GameDate: &date}}
	for name, want := range map[string]string{"play_mode": "story", "opening_completed": "true", "game_day": strconv.FormatInt(time.Date(1986, 12, 3, 0, 0, 0, 0, time.UTC).Unix()/86400, 10)} {
		value, err := state.resolveQuery(scriptruntime.Event{Name: name})
		if err != nil || value.Value != want {
			t.Fatalf("%s=%+v %v", name, value, err)
		}
	}
	state.facts.GameDate = nil
	if _, err := state.resolveQuery(scriptruntime.Event{Name: "game_day"}); err == nil {
		t.Fatal("missing date became guessed reward day")
	}
}

func TestOptionalStandAndStreetApproach(t *testing.T) {
	for _, c := range []struct {
		area, world, region string
		x, y, z, yaw        float64
		inside              bool
	}{
		{"MFSY", "mfsy", "s1.mfsy.mai-alley", -125, 7, 23, 0, true}, {"MFSY", "mfsy", "s1.mfsy.mai-alley", -127, 0, 23, 0, false}, {"MFSY", "mfsy", "s1.mfsy.mai-alley", -125, 0, 43, 0, false},
		{"MFSY", "mfsy", "s1.mfsy.hisaka-request", -3, 0, 105, 0, true}, {"MFSY", "mfsy", "s1.mfsy.hisaka-request", -3, 0, 105, 2, true},
		{"MFSY", "mfsy", "s1.mfsy.hisaka-request", 0, 0, 102, 0, false}, {"MFSY", "mfsy", "s1.mfsy.hisaka-request", -3, 9, 105, 0, false},
		{"D000", "dobuita", "s1.d000.drunkard", 115.48, .1, 100.05, -4, true}, {"D000", "dobuita", "s1.d000.drunkard", 115.48, .1, 100.05, 0, false},
		{"D000", "dobuita", "s1.d000.drunkard", 116, .1, 98.7, -4, false}, {"D000", "other", "s1.d000.drunkard", 115.48, .1, 100.05, -4, false},
	} {
		got := AuthoritativeActorBounds(c.world, c.area, "AKIR", c.x, c.y, c.z, c.yaw)["AKIR"][c.region]
		if got != c.inside {
			t.Errorf("at %+v got %v", c, got)
		}
	}
}
