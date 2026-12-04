package kitten

import (
	"math"
	"strings"
)

const (
	FlagFirstKittenCompleted = "story.s1.first-kitten.completed"
	FlagNameCompleted        = "story.s1.kitten-name.completed"
	FlagNameMimi             = "story.s1.kitten-name.mimi"
	FlagNameChibi            = "story.s1.kitten-name.chibi"
	FlagNameTama             = "story.s1.kitten-name.tama"
	FlagNameSasukeRejected   = "story.s1.kitten-name.sasuke-rejected"
	FlagHealedCompleted      = "story.s1.kitten-healed.completed"
	FlagMissingCompleted     = "story.s1.kitten-missing.completed"
	FlagFoundCompleted       = "story.s1.kitten-found.completed"
	FlagAdoptedCompleted     = "story.s1.kitten-adopted.completed"

	ProgressCareFeedings = "story.s1.kitten-care.feedings"
	ProgressCarePoints   = "story.s1.kitten-care.points"
	ProgressLastFedDay   = "story.s1.kitten-care.last-day"

	// Yamanose shrine kitten bounds center (browser coordinates from authored-story-objects.json).
	ShrineWorldID  = "yamanose"
	ShrineAreaCode = "JU00"
	ShrineCenterX  = 34.75
	ShrineCenterZ  = 38.5
	ShrineMaxDist  = 12.0

	millisPerDay = 86_400_000
)

type NameChoice struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	FlagKey  string `json:"flagKey"`
	Accepted bool   `json:"accepted"`
	Reaction string `json:"reaction"`
}

type FoodItem struct {
	Key        string `json:"key"`
	Name       string `json:"name"`
	CarePoints int    `json:"carePoints"`
	PriceYen   int    `json:"priceYen"`
	Source     string `json:"source"`
}

// State represents a character's persisted Yamanose shrine kitten-care state.
type State struct {
	Name               string `json:"name,omitempty"`
	NameRejectedSasuke bool   `json:"nameRejectedSasuke,omitempty"`
	CareCount          int    `json:"careCount"`
	CarePoints         int    `json:"carePoints"`
	LastFedDay         int64  `json:"lastFedDay"`
	CurrentDay         int64  `json:"currentDay,omitempty"`
	FedToday           bool   `json:"fedToday"`
	Hungry             bool   `json:"hungry"`
	Healed             bool   `json:"healed,omitempty"`
	Adopted            bool   `json:"adopted,omitempty"`
	AffectionTier      string `json:"affectionTier"`
}

var nameChoices = []NameChoice{
	{
		Key:      "mimi",
		Label:    "Mimi",
		FlagKey:  FlagNameMimi,
		Accepted: true,
		Reaction: "Mimi! Because her ears are so cute.",
	},
	{
		Key:      "chibi",
		Label:    "Chibi",
		FlagKey:  FlagNameChibi,
		Accepted: true,
		Reaction: "Chibi! It suits such a little kitten.",
	},
	{
		Key:      "tama",
		Label:    "Tama",
		FlagKey:  FlagNameTama,
		Accepted: true,
		Reaction: "Tama! My sister used to have a cat named Tama here too.",
	},
	{
		Key:      "sasuke",
		Label:    "Sasuke",
		FlagKey:  FlagNameSasukeRejected,
		Accepted: false,
		Reaction: "No way, that's a boy's name! The kitty's a girl.",
	},
}

var foodCatalog = []FoodItem{
	{Key: "kitten_sliced_fish", Name: "Sliced Fish", CarePoints: 120, PriceYen: 500, Source: "Tomato Convenience Store"},
	{Key: "kitten_canned_tuna", Name: "Canned Tuna", CarePoints: 45, PriceYen: 180, Source: "Tomato Convenience Store"},
	{Key: "kitten_squid_legs", Name: "Squid Legs", CarePoints: 35, PriceYen: 150, Source: "Abe Store"},
	{Key: "kitten_salami", Name: "Salami", CarePoints: 30, PriceYen: 200, Source: "Abe Store"},
	{Key: "kitten_milk", Name: "Milk", CarePoints: 25, PriceYen: 100, Source: "Tomato Convenience Store / Hazuki Kitchen"},
	{Key: "kitten_dried_fish", Name: "Dried Fish", CarePoints: 15, PriceYen: 300, Source: "Tomato Convenience Store / Hazuki Kitchen"},
}

func NameChoices() []NameChoice {
	out := make([]NameChoice, len(nameChoices))
	copy(out, nameChoices)
	return out
}

func LookupNameChoice(raw string) (NameChoice, bool) {
	normalized := strings.ToLower(strings.TrimSpace(raw))
	if normalized == "mimiko" {
		normalized = "mimi"
	}
	for _, choice := range nameChoices {
		if choice.Key == normalized {
			return choice, true
		}
	}
	return NameChoice{}, false
}

func Foods() []FoodItem {
	out := make([]FoodItem, len(foodCatalog))
	copy(out, foodCatalog)
	return out
}

func LookupFood(key string) (FoodItem, bool) {
	normalized := strings.ToLower(strings.TrimSpace(key))
	for _, item := range foodCatalog {
		if item.Key == normalized {
			return item, true
		}
	}
	return FoodItem{}, false
}

// GameDayFromStoryTimeMs converts personal Story time (UTC milliseconds) into
// the integer personal game day index used by Yarn's record_game_day.
func GameDayFromStoryTimeMs(storyTimeMs int64) int64 {
	if storyTimeMs <= 0 {
		return 0
	}
	return storyTimeMs / millisPerDay
}

// AffectionTierForPoints maps Shenmue's JU00 kitten-care points to a readable tier.
func AffectionTierForPoints(points int) string {
	switch {
	case points >= 500:
		return "devoted"
	case points >= 120:
		return "friendly"
	case points >= 30:
		return "warming_up"
	default:
		return "shy"
	}
}

// DeriveState builds the character's kitten-care state from persisted story flags,
// story progress counters, and current personal story time.
func DeriveState(flags map[string]bool, progress map[string]float64, storyTimeMs int64) State {
	state := State{}
	if flags != nil {
		switch {
		case flags[FlagNameMimi]:
			state.Name = "Mimi"
		case flags[FlagNameChibi]:
			state.Name = "Chibi"
		case flags[FlagNameTama]:
			state.Name = "Tama"
		}
		state.NameRejectedSasuke = flags[FlagNameSasukeRejected]
		state.Healed = flags[FlagHealedCompleted]
		state.Adopted = flags[FlagAdoptedCompleted]
	}
	if progress != nil {
		if v := int(math.Round(progress[ProgressCareFeedings])); v > 0 {
			state.CareCount = v
		}
		if v := int(math.Round(progress[ProgressCarePoints])); v > 0 {
			state.CarePoints = v
		}
		if v := int64(math.Round(progress[ProgressLastFedDay])); v > 0 {
			state.LastFedDay = v
		}
	}
	state.CurrentDay = GameDayFromStoryTimeMs(storyTimeMs)
	state.FedToday = state.LastFedDay > 0 && state.CurrentDay > 0 && state.LastFedDay >= state.CurrentDay
	state.Hungry = !state.Adopted && !state.FedToday
	state.AffectionTier = AffectionTierForPoints(state.CarePoints)
	return state
}

// IsNearShrine reports whether a world position is within interaction distance
// of the Yamanose shrine kitten.
func IsNearShrine(worldID string, x, z float64) bool {
	if !strings.EqualFold(worldID, ShrineWorldID) && !strings.EqualFold(worldID, ShrineAreaCode) {
		return false
	}
	return math.Hypot(x-ShrineCenterX, z-ShrineCenterZ) <= ShrineMaxDist
}
