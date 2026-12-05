package scriptcontent

import (
	"testing"
	"time"
)

func TestResolveStoryTimeTransitionMonotonicVoyageJumps(t *testing.T) {
	// Normal S1 completion date jumps forward to the Hong Kong arrival minDate.
	normalSave := time.Date(1986, time.December, 28, 15, 0, 0, 0, time.UTC)
	got, err := ResolveStoryTimeTransition("s2.opening.hong-kong-arrival", normalSave)
	if err != nil {
		t.Fatalf("ResolveStoryTimeTransition(normalSave) failed: %v", err)
	}
	wantNormal := time.Date(1987, time.February, 23, 10, 0, 0, 0, time.UTC)
	if !got.Equal(wantNormal) {
		t.Fatalf("normalSave jump = %s, want %s", got.Format(time.RFC3339), wantNormal.Format(time.RFC3339))
	}

	// A late S1 save already past minDate must NEVER rewind.
	lateSave := time.Date(1987, time.March, 10, 14, 30, 0, 0, time.UTC)
	gotLate, err := ResolveStoryTimeTransition("s2.opening.hong-kong-arrival", lateSave)
	if err != nil {
		t.Fatalf("ResolveStoryTimeTransition(lateSave) failed: %v", err)
	}
	wantLate := time.Date(1987, time.March, 11, 10, 0, 0, 0, time.UTC)
	if !gotLate.Equal(wantLate) || !gotLate.After(lateSave) {
		t.Fatalf("lateSave jump = %s, want monotonic %s", gotLate.Format(time.RFC3339), wantLate.Format(time.RFC3339))
	}
}

func TestResolveStoryTimeTransitionAddDaysAndMinDateEdgeCases(t *testing.T) {
	// Multi-day voyage jump exceeding minDate uses current + addDays.
	multiDay := StoryTimeTransition{ID: "s2.voyage.five-days", Hour: 9, Minute: 0, AddDays: 5, MinDate: "1987-02-23"}
	current := time.Date(1987, time.February, 20, 18, 0, 0, 0, time.UTC)
	got, err := resolveStoryTimeTransition(multiDay, current)
	if err != nil {
		t.Fatalf("multiDay jump failed: %v", err)
	}
	want := time.Date(1987, time.February, 25, 9, 0, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("multiDay jump = %s, want %s", got.Format(time.RFC3339), want.Format(time.RFC3339))
	}

	// Same-day minDate with addDays=0: before target hour lands same day, after target hour advances one day without rewinding.
	floorOnly := StoryTimeTransition{ID: "s2.voyage.floor", Hour: 10, Minute: 0, MinDate: "1987-02-23"}
	earlySameDay := time.Date(1987, time.February, 23, 8, 0, 0, 0, time.UTC)
	gotEarly, err := resolveStoryTimeTransition(floorOnly, earlySameDay)
	if err != nil || !gotEarly.Equal(time.Date(1987, time.February, 23, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("earlySameDay = %s, err=%v", gotEarly.Format(time.RFC3339), err)
	}
	lateSameDay := time.Date(1987, time.February, 23, 15, 0, 0, 0, time.UTC)
	gotLate, err := resolveStoryTimeTransition(floorOnly, lateSameDay)
	if err != nil || !gotLate.Equal(time.Date(1987, time.February, 24, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("lateSameDay = %s, err=%v", gotLate.Format(time.RFC3339), err)
	}

	// Come Over Guest House overnight rest advances to 08:30 the next morning.
	guestHouseNight := time.Date(1987, time.February, 23, 21, 15, 0, 0, time.UTC)
	gotMorning, err := ResolveStoryTimeTransition("s2.guest-house.next-morning", guestHouseNight)
	if err != nil {
		t.Fatalf("ResolveStoryTimeTransition(s2.guest-house.next-morning) failed: %v", err)
	}
	wantMorning := time.Date(1987, time.February, 24, 8, 30, 0, 0, time.UTC)
	if !gotMorning.Equal(wantMorning) {
		t.Fatalf("guest house morning = %s, want %s", gotMorning.Format(time.RFC3339), wantMorning.Format(time.RFC3339))
	}

	// Existing same-day waits still reject when the target hour has passed.
	if _, err := ResolveStoryTimeTransition("s1.wait.lunch", time.Date(1986, time.December, 3, 12, 0, 0, 0, time.UTC)); err == nil {
		t.Fatal("expected passed S1 same-day wait to fail")
	}

	// Invalid minDate and negative addDays fail closed.
	if _, err := resolveStoryTimeTransition(StoryTimeTransition{ID: "bad-date", Hour: 10, MinDate: "not-a-date"}, current); err == nil {
		t.Fatal("expected invalid minDate to fail")
	}
	if _, err := resolveStoryTimeTransition(StoryTimeTransition{ID: "bad-days", Hour: 10, AddDays: -2}, current); err == nil {
		t.Fatal("expected negative addDays to fail")
	}
}
