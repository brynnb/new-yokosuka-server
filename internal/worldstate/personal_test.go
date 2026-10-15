package worldstate

import (
	"testing"
	"time"
)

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
	if game.Day() != 4 || game.Hour() != 8 || game.Minute() != 30 {
		t.Fatalf("waking-day rollover: %v", game)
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
