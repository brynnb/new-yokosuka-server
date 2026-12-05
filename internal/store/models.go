package store

import (
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/kitten"
)

type Account struct {
	ID          int64     `json:"id"`
	AccountType string    `json:"accountType"`
	Role        string    `json:"role"`
	Email       string    `json:"email,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
}

type Character struct {
	ScriptStateRevision int64           `json:"scriptStateRevision"`
	StoryFlags          map[string]bool `json:"storyFlags,omitempty"`
	PlayMode            string          `json:"playMode"`
	ModeRevision        int64           `json:"modeRevision"`
	OpeningCompleted    bool            `json:"openingCompleted"`
	StoryTimeMs         int64           `json:"storyTimeMs"`
	ID                  int64           `json:"id"`
	AccountID           int64           `json:"-"`
	Name                string          `json:"name"`
	AvatarKey           string          `json:"avatarId"`
	WorldID             string          `json:"worldId"`
	X                   float64         `json:"x"`
	Y                   float64         `json:"y"`
	Z                   float64         `json:"z"`
	Yaw                 float64         `json:"yaw"`
	Experience          int64           `json:"experience"`
	CurrentHP           int             `json:"currentHp"`
	MaxHP               int             `json:"maxHp"`
	Yen                 int64           `json:"yen"`
	HKD                 int64           `json:"hkd"`
	LastLoginAt         *time.Time      `json:"lastLoginAt,omitempty"`
	TimePlayedSeconds   int64           `json:"timePlayedSeconds"`
	LocationUpdatedAt   *time.Time      `json:"locationUpdatedAt,omitempty"`
	CreatedAt           time.Time       `json:"createdAt"`

	AllowanceLastPaidDay float64       `json:"allowanceLastPaidDay"`
	Kitten               *kitten.State `json:"kitten,omitempty"`
}

type ItemDefinition struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Category    string `json:"category"`
	MaxStack    int    `json:"maxStack"`
	Usable      bool   `json:"usable"`
	EffectKind  string `json:"effectKind,omitempty"`
	EffectValue int    `json:"effectValue,omitempty"`
}

type InventoryItem struct {
	ItemDefinition
	Quantity int `json:"quantity"`
}

type CharacterState struct {
	Character Character       `json:"character"`
	Inventory []InventoryItem `json:"inventory"`
}

type Location struct {
	ScriptStateRevision *int64
	ModeRevision        int64
	StoryTimeMs         int64
	WorldID             string
	X                   float64
	Y                   float64
	Z                   float64
	Yaw                 float64
}
