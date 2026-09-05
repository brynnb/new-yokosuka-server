package realtime

import (
	"encoding/json"
	"testing"
)

func TestShenmue2ExplorationWorldAllowlist(t *testing.T) {
	var ids []string
	if err := json.Unmarshal(shenmue2ExplorationWorldJSON, &ids); err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if _, ok := validWorlds[id]; !ok {
			t.Fatalf("exploration world %q not registered", id)
		}
	}
	for _, id := range []string{"s2d2ab00", "s2d3q100", "s2d4ksh1", "s2ara0"} {
		if _, ok := validWorlds[id]; !ok {
			t.Fatalf("required world %q not registered", id)
		}
	}
	if _, ok := validWorlds["s2d3fake"]; ok {
		t.Fatal("uncatalogued world must not be accepted")
	}
}
