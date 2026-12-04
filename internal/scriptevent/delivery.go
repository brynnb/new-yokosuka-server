package scriptevent

import (
	"errors"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"math"
	"time"
)

// DeliveryLeg defines a single pickup-to-dropoff route leg for a forklift shift.
// Multi-leg shifts (such as Day 5's alternating standard and red-marked crates)
// cycle through Legs in order as crates are delivered.
type DeliveryLeg struct {
	Pickup      [3]float64   `json:"pickup"`
	PickupLabel string       `json:"pickupLabel,omitempty"`
	DropMin     [3]float64   `json:"dropMin"`
	DropMax     [3]float64   `json:"dropMax"`
	DropLabel   string       `json:"dropLabel,omitempty"`
	CrateStyle  string       `json:"crateStyle,omitempty"`
	Waypoints   [][2]float64 `json:"waypoints,omitempty"`
}

// Delivery is a gameplay challenge backed by the existing vehicle/cargo hub.
// It exposes observations, never a writable quest state or a wage payment API.
type DeliveryDefinition struct {
	WorldID         string        `json:"worldId"`
	Vehicle         [4]float64    `json:"vehicle"` // x, y, z, yaw
	Pickup          [3]float64    `json:"pickup"`
	PickupLabel     string        `json:"pickupLabel,omitempty"`
	DropMin         [3]float64    `json:"dropMin"`
	DropMax         [3]float64    `json:"dropMax"`
	DropLabel       string        `json:"dropLabel,omitempty"`
	CrateStyle      string        `json:"crateStyle,omitempty"`
	Waypoints       [][2]float64  `json:"waypoints,omitempty"`
	Legs            []DeliveryLeg `json:"legs,omitempty"`
	Count           int           `json:"count"`
	DurationSeconds int           `json:"durationSeconds"`
}

func (d DeliveryDefinition) TotalLegs() int {
	if len(d.Legs) > 0 {
		return len(d.Legs)
	}
	return 1
}

func (d DeliveryDefinition) LegForIndex(index int) DeliveryLeg {
	if len(d.Legs) > 0 {
		if index < 0 {
			index = 0
		}
		leg := d.Legs[index%len(d.Legs)]
		if leg.CrateStyle == "" {
			leg.CrateStyle = "standard"
		}
		return leg
	}
	style := d.CrateStyle
	if style == "" {
		style = "standard"
	}
	return DeliveryLeg{
		Pickup:      d.Pickup,
		PickupLabel: d.PickupLabel,
		DropMin:     d.DropMin,
		DropMax:     d.DropMax,
		DropLabel:   d.DropLabel,
		CrateStyle:  style,
		Waypoints:   d.Waypoints,
	}
}

func validateDeliveryLeg(leg DeliveryLeg) error {
	for _, value := range append(append(append([]float64{}, leg.Pickup[:]...), leg.DropMin[:]...), leg.DropMax[:]...) {
		if math.IsNaN(value) || math.IsInf(value, 0) || math.Abs(value) > 10000 {
			return errors.New("invalid delivery coordinate")
		}
	}
	for _, wp := range leg.Waypoints {
		for _, value := range wp {
			if math.IsNaN(value) || math.IsInf(value, 0) || math.Abs(value) > 10000 {
				return errors.New("invalid delivery waypoint")
			}
		}
	}
	for i := 0; i < 3; i++ {
		if leg.DropMin[i] >= leg.DropMax[i] {
			return errors.New("invalid delivery destination")
		}
	}
	// A pickup inside the destination would turn the job into a free reward.
	distance := 0.0
	for _, i := range []int{0, 2} {
		delta := math.Max(leg.DropMin[i]-leg.Pickup[i], math.Max(0, leg.Pickup[i]-leg.DropMax[i]))
		distance += delta * delta
	}
	if distance < 64 {
		return errors.New("delivery pickup must be at least eight metres from destination")
	}
	return nil
}

func (d DeliveryDefinition) Validate() error {
	if d.WorldID == "" || d.Count < 1 || d.Count > 30 || d.DurationSeconds < 30 || d.DurationSeconds > 3600 {
		return errors.New("invalid delivery definition")
	}
	for _, value := range d.Vehicle {
		if math.IsNaN(value) || math.IsInf(value, 0) || math.Abs(value) > 10000 {
			return errors.New("invalid delivery coordinate")
		}
	}
	if len(d.Legs) > 0 {
		for _, leg := range d.Legs {
			if err := validateDeliveryLeg(leg); err != nil {
				return err
			}
		}
		return nil
	}
	return validateDeliveryLeg(d.LegForIndex(0))
}

type DeliveryView struct {
	VehicleID       string       `json:"vehicleId"`
	CargoID         string       `json:"cargoId"`
	WorldID         string       `json:"worldId"`
	Delivered       int          `json:"delivered"`
	Required        int          `json:"required"`
	Pickup          [3]float64   `json:"pickup"`
	PickupLabel     string       `json:"pickupLabel,omitempty"`
	DropMin         [3]float64   `json:"dropMin"`
	DropMax         [3]float64   `json:"dropMax"`
	DropLabel       string       `json:"dropLabel,omitempty"`
	CrateStyle      string       `json:"crateStyle,omitempty"`
	ActiveLegIndex  int          `json:"activeLegIndex"`
	TotalLegs       int          `json:"totalLegs"`
	Waypoints       [][2]float64 `json:"waypoints,omitempty"`
	CrateInZone     bool         `json:"crateInZone"`
	CrateCarrying   bool         `json:"crateCarrying"`
	CrateSettlingMs int64        `json:"crateSettlingMs,omitempty"`
	RemainingMs     int64        `json:"remainingMs"`
	Result          string       `json:"result,omitempty"`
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
