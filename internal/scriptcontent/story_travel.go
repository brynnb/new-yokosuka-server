package scriptcontent

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
)

// Destinations are reviewed content, never coordinates supplied by the browser.
//
//go:embed story_travel.v1.json
var storyTravelJSON []byte

type StoryDestination struct {
	ID       string     `json:"id"`
	WorldID  string     `json:"worldId"`
	Scene    int        `json:"scene"`
	Area     string     `json:"area"`
	Entry    *uint32    `json:"entry"`
	Position [3]float64 `json:"position"`
	Yaw      float64    `json:"yaw"`
}

func StoryDestinations() ([]StoryDestination, error) { return parseStoryDestinations(storyTravelJSON) }

func parseStoryDestinations(data []byte) ([]StoryDestination, error) {
	var catalog struct {
		Schema       string             `json:"schema"`
		Destinations []StoryDestination `json:"destinations"`
	}
	if err := json.Unmarshal(data, &catalog); err != nil {
		return nil, err
	}
	if catalog.Schema != "new-yokosuka-story-travel-v1" || len(catalog.Destinations) == 0 {
		return nil, fmt.Errorf("invalid Story travel catalog")
	}
	idPattern, worldPattern, areaPattern := regexp.MustCompile(`^s[12]\.[a-z0-9.-]+$`), regexp.MustCompile(`^[a-z][a-z0-9_-]*$`), regexp.MustCompile(`^[A-Z0-9]{4}$`)
	seen, areas := map[string]bool{}, map[string]string{}
	for _, d := range catalog.Destinations {
		if seen[d.ID] || !idPattern.MatchString(d.ID) || !worldPattern.MatchString(d.WorldID) || !areaPattern.MatchString(d.Area) || d.Scene < 1 || d.Scene > 4 {
			return nil, fmt.Errorf("invalid Story destination %q", d.ID)
		}
		seen[d.ID] = true
		if area, ok := areas[d.WorldID]; ok && area != d.Area {
			return nil, fmt.Errorf("conflicting Story areas for %q", d.WorldID)
		}
		areas[d.WorldID] = d.Area
		for _, v := range append(d.Position[:], d.Yaw) {
			if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > 1_000_000 {
				return nil, fmt.Errorf("invalid Story destination pose %q", d.ID)
			}
		}
	}
	return catalog.Destinations, nil
}

func ResolveStoryDestination(id string) (StoryDestination, error) {
	destinations, err := StoryDestinations()
	if err != nil {
		return StoryDestination{}, err
	}
	for _, destination := range destinations {
		if destination.ID == id {
			return destination, nil
		}
	}
	return StoryDestination{}, fmt.Errorf("unknown Story destination %q", id)
}
