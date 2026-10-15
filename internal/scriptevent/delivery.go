package scriptevent

import (
	"errors"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"math"
	"time"
)

// Delivery is a gameplay challenge backed by the existing vehicle/cargo hub.
// It exposes observations, never a writable quest state or a wage payment API.
type DeliveryDefinition struct {
	WorldID         string     `json:"worldId"`
	Vehicle         [4]float64 `json:"vehicle"` // x, y, z, yaw
	Pickup          [3]float64 `json:"pickup"`
	DropMin         [3]float64 `json:"dropMin"`
	DropMax         [3]float64 `json:"dropMax"`
	Count           int        `json:"count"`
	DurationSeconds int        `json:"durationSeconds"`
}

func (d DeliveryDefinition) Validate() error {
	if d.WorldID == "" || d.Count < 1 || d.Count > 30 || d.DurationSeconds < 30 || d.DurationSeconds > 3600 {
		return errors.New("invalid delivery definition")
	}
	for _, value := range append(append(append(append([]float64{}, d.Vehicle[:]...), d.Pickup[:]...), d.DropMin[:]...), d.DropMax[:]...) {
		if math.IsNaN(value) || math.IsInf(value, 0) || math.Abs(value) > 10000 {
			return errors.New("invalid delivery coordinate")
		}
	}
	for i := 0; i < 3; i++ {
		if d.DropMin[i] >= d.DropMax[i] {
			return errors.New("invalid delivery destination")
		}
	}
	// A pickup inside the destination would turn the job into a free reward.
	distance := 0.0
	for _, i := range []int{0, 2} {
		delta := math.Max(d.DropMin[i]-d.Pickup[i], math.Max(0, d.Pickup[i]-d.DropMax[i]))
		distance += delta * delta
	}
	if distance < 64 {
		return errors.New("delivery pickup must be at least eight metres from destination")
	}
	return nil
}

type DeliveryView struct {
	VehicleID   string     `json:"vehicleId"`
	CargoID     string     `json:"cargoId"`
	WorldID     string     `json:"worldId"`
	Delivered   int        `json:"delivered"`
	Required    int        `json:"required"`
	DropMin     [3]float64 `json:"dropMin"`
	DropMax     [3]float64 `json:"dropMax"`
	RemainingMs int64      `json:"remainingMs"`
	Result      string     `json:"result,omitempty"`
}

// The token identifies the exact attempt. Ending an old attempt must never
// remove the entities or observations belonging to its replacement.
type DeliveryService interface {
	BeginDelivery(accountID, characterID, runID int64, token string, definition DeliveryDefinition, now time.Time) (DeliveryView, error)
	PollDelivery(accountID, characterID, runID int64, token string, now time.Time) (DeliveryView, error)
	EndDelivery(accountID, characterID, runID int64, token string)
}

type deliveryAttempt struct {
	service                       DeliveryService
	definition                    DeliveryDefinition
	accountID, characterID, runID int64
	token                         string
	view                          DeliveryView
	ready                         bool
	lastRenew                     time.Time
}

func (a *deliveryAttempt) respond(input scriptruntime.Input, now time.Time) (string, error) {
	if input.ChallengeToken != a.token {
		return "", nil
	}
	if !a.ready {
		if input.Type != "challengeReady" {
			return "", nil
		}
		view, err := a.service.BeginDelivery(a.accountID, a.characterID, a.runID, a.token, a.definition, now)
		if err != nil {
			return "", err
		}
		a.view = view
		a.ready = true
		return "", nil
	}
	if input.Type != "challengePoll" {
		return "", nil
	}
	view, err := a.service.PollDelivery(a.accountID, a.characterID, a.runID, a.token, now)
	if err != nil {
		return "", err
	}
	a.view = view
	if view.Result != "" && view.Result != "success" && view.Result != "failure" {
		return "", errors.New("invalid delivery result")
	}
	if view.Result == "success" && view.Delivered != a.definition.Count {
		return "", errors.New("incomplete delivery result")
	}
	return view.Result, nil
}
func (a *deliveryAttempt) close() {
	if a.service != nil {
		a.service.EndDelivery(a.accountID, a.characterID, a.runID, a.token)
		a.service = nil
	}
}
