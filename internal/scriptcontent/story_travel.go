package scriptcontent

import (
	_ "embed"
	"encoding/json"
	"fmt"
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

func ResolveStoryDestination(id string) (StoryDestination, error) {
	var catalog struct {
		Destinations []StoryDestination `json:"destinations"`
	}
	if err := json.Unmarshal(storyTravelJSON, &catalog); err != nil {
		return StoryDestination{}, err
	}
	for _, destination := range catalog.Destinations {
		if destination.ID == id {
			return destination, nil
		}
	}
	return StoryDestination{}, fmt.Errorf("unknown Story destination %q", id)
}
