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
	AddDays int    `json:"addDays,omitempty"`
	MinDate string `json:"minDate,omitempty"`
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

func resolveStoryTimeTransition(entry StoryTimeTransition, current time.Time) (time.Time, error) {
	current = current.UTC()
	if entry.Hour < 0 || entry.Hour > 23 || entry.Minute < 0 || entry.Minute > 59 || entry.AddDays < 0 {
		return time.Time{}, fmt.Errorf("invalid Story time transition %q", entry.ID)
	}
	days := entry.AddDays
	if entry.NextDay && days == 0 {
		days = 1
	}
	target := time.Date(current.Year(), current.Month(), current.Day(), entry.Hour, entry.Minute, 0, 0, time.UTC).AddDate(0, 0, days)
	if entry.MinDate != "" {
		minDate, err := time.Parse("2006-01-02", entry.MinDate)
		if err != nil {
			return time.Time{}, fmt.Errorf("invalid minDate for Story time transition %q: %w", entry.ID, err)
		}
		minTarget := time.Date(minDate.Year(), minDate.Month(), minDate.Day(), entry.Hour, entry.Minute, 0, 0, time.UTC)
		if minTarget.After(target) {
			target = minTarget
		}
		// Never rewind a late save that is already on or after minDate.
		if !target.After(current) {
			target = target.AddDate(0, 0, 1)
		}
		return target, nil
	}
	if !target.After(current) {
		return time.Time{}, fmt.Errorf("waiting target %s has already passed", entry.ID)
	}
	return target, nil
}

func ResolveStoryTimeTransition(id string, current time.Time) (time.Time, error) {
	for _, entry := range StoryTimeTransitions() {
		if entry.ID != id {
			continue
		}
		return resolveStoryTimeTransition(entry, current)
	}
	return time.Time{}, fmt.Errorf("unknown Story time transition %q", id)
}
