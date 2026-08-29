package npcdata

import (
	"encoding/json"
	"os"
	"testing"
)

func TestGeneratedManifestLoadsWithStableRoutes(t *testing.T) {
	manifest, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(manifest.Actors) != 234 {
		t.Fatalf("actor count = %d, want 234", len(manifest.Actors))
	}
	routeIDs := make(map[string]struct{})
	variantCount := 0
	for _, actor := range manifest.Actors {
		variantCount += len(actor.ScheduleVariants)
		for _, variant := range actor.ScheduleVariants {
			for _, journey := range variant.Journeys {
				for _, operation := range journey.Operations {
					if operation.Code != 1 {
						continue
					}
					var payload struct {
						Points [][]float64 `json:"points"`
					}
					if err := json.Unmarshal(operation.Payload, &payload); err != nil {
						t.Fatal(err)
					}
					if len(payload.Points) == 0 {
						continue
					}
					if operation.RouteID == "" {
						t.Fatalf("%s route at %s has no ID", actor.InstanceID, operation.FileOffset)
					}
					if _, duplicate := routeIDs[operation.RouteID]; duplicate {
						t.Fatalf("duplicate route ID %s", operation.RouteID)
					}
					routeIDs[operation.RouteID] = struct{}{}
				}
			}
		}
	}
	if variantCount != 431 {
		t.Fatalf("variant count = %d, want 431", variantCount)
	}
	if len(routeIDs) != 1620 {
		t.Fatalf("route count = %d, want all-variant route count 1620", len(routeIDs))
	}
}

func TestGeneratedManifestMapsEverySupportedDobuitaInterior(t *testing.T) {
	manifest, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	type transition struct {
		Source struct {
			Area string `json:"area"`
		} `json:"source"`
		Destination struct {
			Area    string `json:"area"`
			WorldID string `json:"worldId"`
		} `json:"destination"`
		Supported bool `json:"supported"`
	}
	var source struct {
		D000DirectTransitions          []transition `json:"d000DirectTransitions"`
		ReverseMatchedD000Transitions  []transition `json:"reverseMatchedD000Transitions"`
		RuntimeNativeVolumeTransitions []transition `json:"runtimeNativeVolumeTransitions"`
	}
	encoded, err := os.ReadFile("../../data/source/native-map-transitions.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(encoded, &source); err != nil {
		t.Fatal(err)
	}

	candidates := make(map[string]bool)
	want := make(map[string]string)
	groups := []struct {
		transitions   []transition
		runtimeVolume bool
	}{
		{transitions: source.D000DirectTransitions},
		{transitions: source.ReverseMatchedD000Transitions},
		{transitions: source.RuntimeNativeVolumeTransitions, runtimeVolume: true},
	}
	for _, group := range groups {
		for _, record := range group.transitions {
			if record.Source.Area != "D000" || len(record.Destination.Area) != 4 ||
				record.Destination.Area == "D000" ||
				(group.runtimeVolume && record.Destination.Area[0] != 'D') {
				continue
			}
			candidates[record.Destination.Area] = true
			if !record.Supported {
				continue
			}
			if previous := want[record.Destination.Area]; previous != "" &&
				previous != record.Destination.WorldID {
				t.Fatalf(
					"source has conflicting worlds for %s: %s and %s",
					record.Destination.Area,
					previous,
					record.Destination.WorldID,
				)
			}
			want[record.Destination.Area] = record.Destination.WorldID
		}
	}
	for area := range candidates {
		got, exists := manifest.AreaWorlds[area]
		wantWorld, supported := want[area]
		if !supported && exists {
			t.Errorf("unsupported Dobuita interior %s maps to %q", area, got)
			continue
		}
		if supported && (!exists || got != wantWorld) {
			t.Errorf("supported Dobuita interior %s maps to %q, want %q", area, got, wantWorld)
		}
	}
	if got := manifest.AreaWorlds["DGCT"]; got != "arcade" {
		t.Errorf("DGCT maps to %q, want arcade", got)
	}
	if got := manifest.AreaWorlds["TATQ"]; got != "tatq" {
		t.Errorf("TATQ maps to %q, want tatq", got)
	}
	if _, exists := manifest.AreaWorlds["DMAJ"]; exists {
		t.Error("unsupported DMAJ must not have a scheduler world")
	}
}

func TestGeneratedManifestScopesInteriorAndDuplicateContextPlayback(t *testing.T) {
	manifest, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	actors := make(map[string]Actor, len(manifest.Actors))
	for _, actor := range manifest.Actors {
		actors[actor.InstanceID] = actor
	}
	assertWorlds := func(id string, want ...string) {
		t.Helper()
		actor, exists := actors[id]
		if !exists {
			t.Fatalf("actor %s is missing", id)
		}
		got := make(map[string]bool, len(actor.PlaybackWorldIDs))
		for _, worldID := range actor.PlaybackWorldIDs {
			got[worldID] = true
		}
		if len(got) != len(want) {
			t.Fatalf("%s playback worlds = %v, want %v", id, actor.PlaybackWorldIDs, want)
		}
		for _, worldID := range want {
			if !got[worldID] {
				t.Errorf("%s playback worlds omit %s: %v", id, worldID, actor.PlaybackWorldIDs)
			}
		}
	}

	assertWorlds("MRIG:39ba3f826ef5", "dpiz")
	assertWorlds("MSTA:4bf93583c2c5", "dobuita", "djaz", "dsus")
	assertWorlds("MSTA:e98275773461", "mfsy")
}
