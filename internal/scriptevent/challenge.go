package scriptevent

import (
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
)

//go:embed challenges.json
var challengeJSON []byte

var ErrStaleChallengeInput = errors.New("challenge input no longer belongs to an active prompt")

func ValidChallengeButton(code string) bool {
	var catalog struct{ ButtonCodes []string }
	if json.Unmarshal(challengeJSON, &catalog) != nil {
		return false
	}
	for _, allowed := range catalog.ButtonCodes {
		if code == allowed {
			return true
		}
	}
	return false
}

type challengeDefinition struct {
	ID       string              `json:"id"`
	Label    string              `json:"label"`
	Buttons  []string            `json:"buttons"`
	WindowMs int64               `json:"windowMs"`
	Kind     string              `json:"kind,omitempty"`
	Delivery *DeliveryDefinition `json:"delivery,omitempty"`
	Race     *RaceDefinition     `json:"race,omitempty"`
}

type ChallengePrompt struct {
	ID           string          `json:"id"`
	Label        string          `json:"label"`
	Token        string          `json:"token"`
	Button       string          `json:"button,omitempty"`
	Index        int             `json:"index"`
	Count        int             `json:"count"`
	Ready        bool            `json:"ready"`
	DeadlineMs   int64           `json:"deadlineMs,omitempty"`
	ServerTimeMs int64           `json:"serverTimeMs"`
	Navigation   *NavigationView `json:"navigation,omitempty"`
	Delivery     *DeliveryView   `json:"delivery,omitempty"`
	Race         *RaceView       `json:"race,omitempty"`
	Driving      *DrivingView    `json:"driving,omitempty"`
}

type challengeAttempt struct {
	definition challengeDefinition
	index      int
	ready      bool
	token      string
	deadline   time.Time
	navigation *navigationAttempt
	delivery   *deliveryAttempt
	race       *raceAttempt
	driving    *drivingAttempt
}

func newChallenge(id string) (*challengeAttempt, error) {
	var catalog struct {
		Challenges []challengeDefinition `json:"challenges"`
	}
	if err := json.Unmarshal(challengeJSON, &catalog); err != nil {
		return nil, err
	}
	for _, definition := range catalog.Challenges {
		if definition.ID != id {
			continue
		}
		if definition.Kind != "navigation" && definition.Kind != "delivery" && definition.Kind != "race" && definition.Kind != "driving" && (len(definition.Buttons) == 0 || definition.WindowMs <= 0) {
			return nil, fmt.Errorf("invalid challenge %s", id)
		}
		for _, button := range definition.Buttons {
			if !ValidChallengeButton(button) {
				return nil, fmt.Errorf("unknown challenge button %q", button)
			}
		}
		attempt := &challengeAttempt{definition: definition}
		if definition.Kind == "driving" {
			driving, err := newDriving(id)
			if err != nil {
				return nil, err
			}
			attempt.driving = driving
		}
		if definition.Kind == "race" {
			if definition.Race == nil {
				return nil, errors.New("missing race definition")
			}
			if err := definition.Race.Validate(); err != nil {
				return nil, err
			}
			course := ForkliftRaceCourse()
			attempt.race = &raceAttempt{definition: *definition.Race, view: RaceView{WorldID: definition.Race.WorldID, Lap: 1, Laps: course.Laps}}
		}
		if definition.Kind == "delivery" {
			if definition.Delivery == nil {
				return nil, errors.New("missing delivery definition")
			}
			if err := definition.Delivery.Validate(); err != nil {
				return nil, err
			}
			attempt.delivery = &deliveryAttempt{definition: *definition.Delivery, view: DeliveryView{WorldID: definition.Delivery.WorldID, Required: definition.Delivery.Count, DropMin: definition.Delivery.DropMin, DropMax: definition.Delivery.DropMax}}
		}
		if definition.Kind == "navigation" {
			navigation, err := newNavigation(id)
			if err != nil {
				return nil, err
			}
			attempt.navigation = navigation
		}
		if err := attempt.nextToken(); err != nil {
			return nil, err
		}
		return attempt, nil
	}
	return nil, fmt.Errorf("unknown story challenge %q", id)
}

func (a *challengeAttempt) nextToken() error {
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return err
	}
	a.token = hex.EncodeToString(bytes[:])
	return nil
}

func (a *challengeAttempt) prompt(now time.Time) *ChallengePrompt {
	view := &ChallengePrompt{ID: a.definition.ID, Label: a.definition.Label, Token: a.token, Index: a.index, Count: len(a.definition.Buttons), Ready: a.ready, ServerTimeMs: now.UnixMilli()}
	if a.driving != nil {
		view.Ready = a.driving.ready
		view.Count = len(a.driving.definition.Checkpoints)
		view.Driving = a.driving.view(now)
		return view
	}
	if a.race != nil {
		view.Ready = a.race.ready
		view.Count = a.race.view.Laps
		copy := a.race.view
		view.Race = &copy
		return view
	}
	if a.delivery != nil {
		view.Ready = a.delivery.ready
		view.Count = a.delivery.definition.Count
		copy := a.delivery.view
		view.Delivery = &copy
		return view
	}
	if a.navigation != nil {
		view.Ready = a.navigation.ready
		view.Count = 1
		view.Navigation = a.navigation.view(now)
		return view
	}
	if a.ready {
		view.Button = a.definition.Buttons[a.index]
		view.DeadlineMs = a.deadline.UnixMilli()
	}
	return view
}

func (a *challengeAttempt) respondInput(input scriptruntime.Input, now time.Time) (string, error) {
	if input.ChallengeToken != a.token {
		return "", nil
	}
	if a.driving != nil {
		return a.driving.respond(input, now)
	}
	if a.race != nil {
		return a.race.respond(input, now)
	}
	if a.delivery != nil {
		return a.delivery.respond(input, now)
	}
	if a.navigation != nil {
		return a.navigation.respond(input, now)
	}
	if input.Type == "challengeMove" {
		return "", ErrInvalidNavigationInput
	}
	return a.respond(input.Type, input.ChallengeToken, input.Button, now)
}

func (a *challengeAttempt) close() {
	if a == nil {
		return
	}
	if a.delivery != nil {
		a.delivery.close()
	}
	if a.race != nil {
		a.race.close()
	}
}

// Only server receipt time decides a response window. An old prompt token is
// a harmless retry/stale callback; it cannot answer a newer prompt.
func (a *challengeAttempt) respond(kind, token, button string, now time.Time) (string, error) {
	if token != a.token {
		return "", nil
	}
	if !a.ready {
		if kind != "challengeReady" {
			return "", nil
		}
		a.ready = true
		a.deadline = now.Add(time.Duration(a.definition.WindowMs) * time.Millisecond)
		return "", nil
	}
	if kind == "challengeReady" {
		return "", nil
	}
	if now.After(a.deadline) {
		return "failure", nil
	}
	if kind == "challengePoll" {
		return "", nil
	}
	if kind != "challengeInput" {
		return "", nil
	}
	if button != a.definition.Buttons[a.index] {
		return "failure", nil
	}
	a.index++
	if a.index == len(a.definition.Buttons) {
		return "success", nil
	}
	if err := a.nextToken(); err != nil {
		return "", err
	}
	a.deadline = now.Add(time.Duration(a.definition.WindowMs) * time.Millisecond)
	return "", nil
}

func (active *activeEvent) challengeYield(now time.Time) Yield {
	yield := active.yield(scriptruntime.Event{Type: "challenge", Sequence: active.lastRuntimeSequence, Name: "start_challenge"})
	yield.Challenge = active.challenge.prompt(now)
	return yield
}
