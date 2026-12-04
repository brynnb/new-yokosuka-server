package kitten

import (
	"testing"
	"time"
)

func TestNameChoicesAndSasukeRejection(t *testing.T) {
	choices := NameChoices()
	if len(choices) != 4 {
		t.Fatalf("expected 4 naming choices, got %d", len(choices))
	}
	for _, tc := range []struct {
		input    string
		wantKey  string
		accepted bool
	}{
		{"Mimi", "mimi", true},
		{"mimiko", "mimi", true},
		{"Chibi", "chibi", true},
		{"Tama", "tama", true},
		{"Sasuke", "sasuke", false},
	} {
		got, ok := LookupNameChoice(tc.input)
		if !ok {
			t.Fatalf("LookupNameChoice(%q) not found", tc.input)
		}
		if got.Key != tc.wantKey || got.Accepted != tc.accepted {
			t.Fatalf("LookupNameChoice(%q) = %+v, want key=%q accepted=%v", tc.input, got, tc.wantKey, tc.accepted)
		}
	}
	if _, ok := LookupNameChoice("Pochi"); ok {
		t.Fatal("expected unknown name choice to be rejected")
	}
}

func TestFoodCatalogAndPoints(t *testing.T) {
	wantPoints := map[string]int{
		"kitten_sliced_fish": 120,
		"kitten_canned_tuna": 45,
		"kitten_squid_legs":  35,
		"kitten_salami":      30,
		"kitten_milk":        25,
		"kitten_dried_fish":  15,
	}
	for key, points := range wantPoints {
		food, ok := LookupFood(key)
		if !ok {
			t.Fatalf("LookupFood(%q) missing", key)
		}
		if food.CarePoints != points {
			t.Fatalf("food %q carePoints = %d, want %d", key, food.CarePoints, points)
		}
	}
	if _, ok := LookupFood("fried_tofu"); ok {
		t.Fatal("fried_tofu should not be a valid kitten food")
	}
}

func TestDeriveStateDayRolloverAndAffection(t *testing.T) {
	day1 := time.Date(1986, 12, 3, 10, 0, 0, 0, time.UTC).UnixMilli()
	day2 := time.Date(1986, 12, 4, 9, 0, 0, 0, time.UTC).UnixMilli()
	day1Index := GameDayFromStoryTimeMs(day1)

	flags := map[string]bool{
		FlagNameTama: true,
	}
	progress := map[string]float64{
		ProgressCareFeedings: 1,
		ProgressCarePoints:   120,
		ProgressLastFedDay:   float64(day1Index),
	}

	sameDay := DeriveState(flags, progress, day1)
	if sameDay.Name != "Tama" || sameDay.CareCount != 1 || sameDay.CarePoints != 120 {
		t.Fatalf("unexpected same-day state: %+v", sameDay)
	}
	if !sameDay.FedToday || sameDay.Hungry {
		t.Fatalf("expected fed today and not hungry on day 1: %+v", sameDay)
	}
	if sameDay.AffectionTier != "friendly" {
		t.Fatalf("expected friendly tier at 120 pts, got %q", sameDay.AffectionTier)
	}

	nextDay := DeriveState(flags, progress, day2)
	if nextDay.FedToday || !nextDay.Hungry {
		t.Fatalf("expected hunger reset on day rollover: %+v", nextDay)
	}
	if nextDay.LastFedDay != day1Index || nextDay.CurrentDay != day1Index+1 {
		t.Fatalf("unexpected day indices on rollover: %+v", nextDay)
	}
}

func TestIsNearShrine(t *testing.T) {
	if !IsNearShrine("yamanose", 34.7, 38.5) {
		t.Fatal("expected position at shrine kitten to be near shrine")
	}
	if !IsNearShrine("JU00", 35.0, 39.0) {
		t.Fatal("expected JU00 area code near shrine to be accepted")
	}
	if IsNearShrine("dobuita", 34.7, 38.5) {
		t.Fatal("expected other world to be rejected")
	}
	if IsNearShrine("yamanose", 0, 0) {
		t.Fatal("expected far Yamanose position to be rejected")
	}
}
