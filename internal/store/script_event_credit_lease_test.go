package store

import (
	"testing"
	"time"
)

func TestStaffRollLeaseCoversNaturalPlayback(t *testing.T) {
	const roll = 16040 * time.Second / 30
	credits := initialScriptEventLease("story-s1-closing-credits")
	if credits < roll+ScriptEventLeaseDuration || credits > 15*time.Minute {
		t.Fatalf("staff roll lease %v does not accommodate the film and normal response grace", credits)
	}
	for _, slug := range []string{"story-s1-ship-sailing", "story-s1-bad-ending", "other-credits"} {
		if lease := initialScriptEventLease(slug); lease != ScriptEventLeaseDuration {
			t.Errorf("ordinary event %q received lease %v", slug, lease)
		}
	}
}
