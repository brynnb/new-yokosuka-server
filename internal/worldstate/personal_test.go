package worldstate

import (
	"testing"
	"time"
)

func TestPersonalClockKeepsOvernightSavedInstantsAndTransitions(t *testing.T) {
	for _, saved := range []time.Time{
		time.Date(1986, 12, 30, 23, 45, 0, 0, time.UTC),
		time.Date(1986, 12, 31, 0, 3, 0, 0, time.UTC),
		time.Date(1986, 12, 31, 3, 30, 0, 0, time.UTC),
		time.Date(1986, 12, 31, 5, 56, 0, 0, time.UTC),
		time.Date(1987, 1, 1, 7, 30, 0, 0, time.UTC),
	} {
		t.Run(saved.Format(time.RFC3339), func(t *testing.T) {
			clock := NewPersonalClock(saved)
			if delta := clock.Snapshot().GameTimeMs - saved.UnixMilli(); delta < -25 || delta > 100 {
				t.Fatalf("overnight restore changed saved instant by %dms", delta)
			}
			clock.Pause()
			target := saved.Add(20 * time.Minute)
			if err := clock.AdvancePersonalTime(target); err != nil {
				t.Fatal("reviewed overnight transition rejected", err)
			}
			state := clock.Snapshot()
			if delta := state.GameTimeMs - target.UnixMilli(); delta < -25 || delta > 25 || !state.Paused || state.DayStartHour != 0 || state.DayEndHour != 24 {
				t.Fatal("personal transition/24-hour interpolation changed", state)
			}
		})
	}
}

func TestPersonalClockCrossesMidnightAtTheExistingPace(t *testing.T) {
	saved := time.Date(1986, 12, 31, 23, 59, 30, 0, time.UTC)
	clock := NewPersonalClock(saved)
	now := time.Now()
	clock.SetNowForTest(func() time.Time { return now })
	before := clock.Snapshot()
	now = now.Add(4 * time.Second)
	after := clock.Snapshot()
	want := saved.Add(time.Minute)
	if delta := after.GameTimeMs - want.UnixMilli(); delta < -25 || delta > 100 || after.DayNumber != before.DayNumber+1 || after.TimeOfDay != "night" {
		t.Fatal("midnight/year rollover changed pace or skipped to morning", after)
	}
	if state, err := clock.SetGameSecond(3*3600 + 30*60); err != nil || time.UnixMilli(state.GameTimeMs).UTC().Hour() != 3 {
		t.Fatal("personal clock adjustment used waking-day bounds", state, err)
	}
}

func TestPersonalClockResumesWithoutChargingPausedTime(t *testing.T) {
	clock := NewPersonalClock(time.Date(1986, 12, 3, 8, 55, 0, 0, time.UTC))
	now := time.Now()
	clock.SetNowForTest(func() time.Time { return now })
	clock.Pause()
	clock.Pause()
	paused := clock.Snapshot()
	before := paused.GameTimeMs
	if !paused.Paused {
		t.Fatal("paused state missing from snapshot")
	}
	now = now.Add(30 * time.Second)
	snapshot := clock.Snapshot()
	if snapshot.GameTimeMs != before || snapshot.ServerTimeMs != now.UnixMilli() {
		t.Fatal("calendar must pause without freezing wall time", snapshot)
	}
	clock.Resume()
	clock.Resume()
	if snapshot := clock.Snapshot(); snapshot.GameTimeMs != before || snapshot.Paused {
		t.Fatal("resuming charged cinematic time")
	}
	now = now.Add(time.Second)
	if clock.Snapshot().GameTimeMs <= before {
		t.Fatal("resumed clock stopped permanently")
	}
}

func TestPersonalClockRestoresInstantAndPauses(t *testing.T) {
	saved := time.Date(1986, 12, 3, 23, 29, 0, 0, time.UTC)
	clock := NewPersonalClock(saved)
	start := clock.Snapshot()
	if delta := start.GameTimeMs - saved.UnixMilli(); delta < -25 || delta > 100 {
		t.Fatalf("restore delta=%d", delta)
	}
	now := time.Now()
	clock.SetNowForTest(func() time.Time { return now.Add(4 * time.Second) })
	next := clock.Snapshot()
	game := time.UnixMilli(next.GameTimeMs).UTC()
	if game.Day() != 3 || game.Hour() != 23 || game.Minute() != 30 {
		t.Fatalf("personal clock skipped bedtime instead of advancing one game minute: %v", game)
	}
	clock.Pause()
	a, b := clock.Snapshot(), clock.Snapshot()
	if a.GameTimeMs != b.GameTimeMs {
		t.Fatal("paused clock advances")
	}
	resume := NewPersonalClock(time.UnixMilli(a.GameTimeMs))
	if delta := resume.Snapshot().GameTimeMs - a.GameTimeMs; delta < -25 || delta > 100 {
		t.Fatal("offline time changed save")
	}
}

func TestPersonalTimeAdvancePreservesPauseAndResumesFromTarget(t *testing.T) {
	clock := NewPersonalClock(time.Date(1986, 12, 3, 10, 0, 0, 0, time.UTC))
	now := time.Now()
	clock.SetNowForTest(func() time.Time { return now })
	clock.Pause()
	now = now.Add(20 * time.Second)
	target := time.Date(1986, 12, 3, 19, 0, 0, 0, time.UTC)
	if err := clock.AdvancePersonalTime(target); err != nil {
		t.Fatal(err)
	}
	if delta := clock.Snapshot().GameTimeMs - target.UnixMilli(); delta < -25 || delta > 25 {
		t.Fatalf("advance delta=%d", delta)
	}
	clock.Resume()
	clock.Resume()
	if delta := clock.Snapshot().GameTimeMs - target.UnixMilli(); delta < -25 || delta > 25 {
		t.Fatalf("resume charged paused time: %d", delta)
	}
	now = now.Add(time.Second)
	if clock.Snapshot().GameTimeMs <= target.UnixMilli() {
		t.Fatal("advanced clock did not resume")
	}
}
