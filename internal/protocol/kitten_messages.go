package protocol

import "github.com/brynnb/new-yokosuka-server/internal/kitten"

const (
	TypeKittenCare       = "kitten_care"
	TypeKittenCareResult = "kitten_care_result"
)

type KittenCareRequest struct {
	Header
	RequestID  string `json:"requestId"`
	Action     string `json:"action"` // "status", "name", "feed", "pet"
	NameChoice string `json:"nameChoice,omitempty"`
	FoodKey    string `json:"foodKey,omitempty"`
}

type KittenCareResult struct {
	Header
	RequestID string          `json:"requestId"`
	Action    string          `json:"action"`
	Outcome   string          `json:"outcome"`
	Message   string          `json:"message"`
	Kitten    *kitten.State   `json:"kitten,omitempty"`
	Inventory []InventoryItem `json:"inventory,omitempty"`
}
