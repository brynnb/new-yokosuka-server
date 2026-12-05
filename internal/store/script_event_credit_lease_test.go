package store

import (
	"testing"
	"time"
)

func TestStaffRollLeaseCoversNaturalPlayback(t *testing.T) {
	const roll = 16040 * time.Second / 30
	for _, slug := range []string{"story-s1-closing-credits", "story-s2-closing-credits", "story-s2-opening"} {
		lease := initialScriptEventLease(slug)
		if lease < roll+ScriptEventLeaseDuration || lease > 15*time.Minute {
			t.Fatalf("extended lease for %q (%v) does not accommodate playback and normal response grace", slug, lease)
		}
	}
	for _, slug := range []string{"story-s1-ship-sailing", "story-s1-bad-ending", "story-s2-aberdeen-pier", "other-credits"} {
		if lease := initialScriptEventLease(slug); lease != ScriptEventLeaseDuration {
			t.Errorf("ordinary event %q received lease %v", slug, lease)
		}
	}
}
