package scriptevent

import (
	_ "embed"
	"encoding/json"
	"fmt"
)

//go:embed story_regions.json
var storyRegionsJSON []byte

type storyRegion struct {
	ID      string     `json:"id"`
	WorldID string     `json:"worldId"`
	Area    string     `json:"area"`
	Actor   string     `json:"actor"`
	Min     [3]float64 `json:"min"`
	Max     [3]float64 `json:"max"`
}

var storyRegions = func() []storyRegion {
	var catalog struct {
		Schema  string        `json:"schema"`
		Regions []storyRegion `json:"regions"`
	}
	if err := json.Unmarshal(storyRegionsJSON, &catalog); err != nil {
		panic(err)
	}
	if catalog.Schema != "new-yokosuka-story-regions-v1" {
		panic("unsupported story region schema")
	}
	seen := map[string]bool{}
	for _, region := range catalog.Regions {
		if region.ID == "" || region.Area == "" || region.Actor == "" || seen[region.ID] {
			panic("invalid or duplicate authored story region")
		}
		seen[region.ID] = true
		for axis := 0; axis < 3; axis++ {
			if !finite(region.Min[axis]) || !finite(region.Max[axis]) || region.Min[axis] >= region.Max[axis] {
				panic(fmt.Sprintf("invalid bounds for story region %s", region.ID))
			}
		}
	}
	return catalog.Regions
}()

// Authored regions use browser world coordinates, unlike the mirrored native
// interaction records. The client only requests evaluation; this position is
// the presence already accepted by the server, not coordinates in the request.
func addStoryActorBounds(result map[string]map[string]bool, worldID, area, actor string, x, y, z float64) {
	for _, region := range storyRegions {
		if region.Area != area || region.Actor != actor {
			continue
		}
		// Scripts are selected by native area, which can span several browser
		// worlds. A catalogued sibling-world region is known to be outside,
		// rather than missing authoritative data for the candidate guard.
		inside := region.WorldID == "" || region.WorldID == worldID
		for axis, value := range [3]float64{x, y, z} {
			inside = inside && value >= region.Min[axis] && value <= region.Max[axis]
		}
		if result[actor] == nil {
			result[actor] = map[string]bool{}
		}
		result[actor][region.ID] = inside
	}
}
