package travelaccess

import (
	"os"
	"testing"
	"time"
)

func gameTime(hour, minute, second, nanosecond int) time.Time {
	return time.Date(1986, time.June, 9, hour, minute, second, nanosecond, time.UTC)
}

func TestUnprovenDobuitaAccessRulesAreNotPublished(t *testing.T) {
	catalog := MustLoad()
	if len(catalog.Manifest().Rules) != 0 || len(catalog.Manifest().PresentationOnlyAssociations) != 0 {
		t.Fatal("unproven physical door bindings returned")
	}
	if catalog.ControlsDestination("dcha") || catalog.ControlsDestination("dbhb") || catalog.ControlsDestination("dbyo") {
		t.Fatal("an unproven shop gate remains")
	}
}

func testRule(t *testing.T) Rule {
	t.Helper()
	data, err := os.ReadFile("testdata/access.json")
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := Load(data)
	if err != nil {
		t.Fatal(err)
	}
	rule, ok := catalog.Rule("test-shop-entry")
	if !ok {
		t.Fatal("missing synthetic test rule")
	}
	return rule
}

func TestOpeningWindowIsHalfOpenAtExactBoundaries(t *testing.T) {
	rule := testRule(t)
	tests := []struct {
		name string
		at   time.Time
		open bool
	}{
		{"immediately before opening", gameTime(7, 59, 59, 999_999_999), false},
		{"at opening", gameTime(8, 0, 0, 0), true},
		{"immediately before closing", gameTime(19, 29, 59, 999_999_999), true},
		{"at closing", gameTime(19, 30, 0, 0), false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := rule.IsOpen(test.at); got != test.open {
				t.Fatalf("IsOpen(%s) = %t, want %t", test.at, got, test.open)
			}
		})
	}
}

func TestSidebarInteriorsAreExplicitlyAlwaysAccessible(t *testing.T) {
	catalog := MustLoad()
	want := []string{"interior", "cinema", "arcade", "djaz"}
	if got := catalog.Manifest().AlwaysAccessibleInteriorWorldIDs; len(got) != len(want) {
		t.Fatalf("always-accessible interiors = %#v, want %#v", got, want)
	}
	for index, worldID := range want {
		if got := catalog.Manifest().AlwaysAccessibleInteriorWorldIDs[index]; got != worldID {
			t.Fatalf("always-accessible interiors = %#v, want %#v", catalog.Manifest().AlwaysAccessibleInteriorWorldIDs, want)
		}
		if !catalog.IsAlwaysAccessible(worldID) {
			t.Fatalf("sidebar interior %q is not always accessible", worldID)
		}
		if catalog.ControlsDestination(worldID) {
			t.Fatalf("sidebar interior %q is still access-controlled", worldID)
		}
	}

	rule := testRule(t)
	rule.Destination.WorldID = "arcade"
	if !catalog.IsRuleOpen(rule, gameTime(7, 59, 59, 0)) {
		t.Fatal("an always-accessible interior was closed by public hours")
	}
}

func TestProximityUsesTheConfiguredDoorPosition(t *testing.T) {
	rule := testRule(t)
	if !rule.WithinRange(rule.Source.Position[0]+10, rule.Source.Position[2]) {
		t.Fatal("the exact maximum interaction distance should be allowed")
	}
	if rule.WithinRange(rule.Source.Position[0]+10.001, rule.Source.Position[2]) {
		t.Fatal("an excessive distance was allowed")
	}
}
