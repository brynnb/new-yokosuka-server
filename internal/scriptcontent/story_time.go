package scriptcontent

import (
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"time"
)

// Reviewed waiting targets. Event authors select a catalog ID rather than
// accepting a browser-selected timestamp or exposing the public clock API.
//
//go:embed story_time.v1.json
var storyTimeJSON []byte

func StoryTimeSourceHash() string { return fmt.Sprintf("%x", sha256.Sum256(storyTimeJSON)) }

type StoryTimeTransition struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Hour    int    `json:"hour"`
	Minute  int    `json:"minute"`
	NextDay bool   `json:"nextDay"`
}

func StoryTimeTransitions() []StoryTimeTransition {
	var catalog struct {
		Transitions []StoryTimeTransition `json:"transitions"`
	}
	if err := json.Unmarshal(storyTimeJSON, &catalog); err != nil {
		panic(err)
	}
	return catalog.Transitions
}

func ResolveStoryTimeTransition(id string, current time.Time) (time.Time, error) {
	for _, entry := range StoryTimeTransitions() {
		if entry.ID != id {
			continue
		}
		target := time.Date(current.Year(), current.Month(), current.Day(), entry.Hour, entry.Minute, 0, 0, time.UTC)
		if entry.NextDay {
			target = target.AddDate(0, 0, 1)
		}
		if !target.After(current) {
			return time.Time{}, fmt.Errorf("waiting target %s has already passed", id)
		}
		return target, nil
	}
	return time.Time{}, fmt.Errorf("unknown Story time transition %q", id)
}
