package worldstate

import (
	"testing"
	"time"
)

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
