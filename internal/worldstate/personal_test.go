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
	before := clock.Snapshot().GameTimeMs
	now = now.Add(30 * time.Second)
	if clock.Snapshot().GameTimeMs != before {
		t.Fatal("paused clock advanced")
	}
	clock.Resume()
	clock.Resume()
	if clock.Snapshot().GameTimeMs != before {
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
