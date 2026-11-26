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
	Steps    []challengeStep     `json:"steps,omitempty"`
	Scoring  *challengeScoring   `json:"scoring,omitempty"`
	Kind     string              `json:"kind,omitempty"`
	Delivery *DeliveryDefinition `json:"delivery,omitempty"`
	Race     *RaceDefinition     `json:"race,omitempty"`
}

// Optional per-prompt scoring lets a cinematic continue after a missed cue.
// Thresholds are authored content, not an assertion of the native rules.
type challengeScoring struct {
	SuccessAt int `json:"successAt"`
	PartialAt int `json:"partialAt"`
}

// Authoring metadata only; the browser executes these windows/chords. Keeping
// validation here does not make receipt time part of the gameplay decision.
type challengeStep struct {
	RecoveryButton string   `json:"recoveryButton,omitempty"`
	Buttons        []string `json:"buttons"`
	WindowMs       int64    `json:"windowMs"`
}

type ChallengePrompt struct {
	ID         string          `json:"id"`
	Label      string          `json:"label"`
	Token      string          `json:"token"`
	Count      int             `json:"count,omitempty"`
	Ready      bool            `json:"ready"`
	Kind       string          `json:"kind,omitempty"`
	Navigation *NavigationView `json:"navigation,omitempty"`
	Delivery   *DeliveryView   `json:"delivery,omitempty"`
	Race       *RaceView       `json:"race,omitempty"`
	Driving    *DrivingView    `json:"driving,omitempty"`
}

type challengeAttempt struct {
	definition challengeDefinition
	ready      bool
	token      string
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
		if definition.Kind != "navigation" && definition.Kind != "delivery" && definition.Kind != "race" && definition.Kind != "driving" && definition.Kind != "training" && len(definition.Steps) == 0 && (len(definition.Buttons) == 0 || definition.WindowMs <= 0) {
			return nil, fmt.Errorf("invalid challenge %s", id)
		}
		for _, button := range definition.Buttons {
			if !ValidChallengeButton(button) {
				return nil, fmt.Errorf("unknown challenge button %q", button)
			}
		}
		for _, step := range definition.Steps {
			if len(step.Buttons) == 0 || step.WindowMs <= 0 || (step.RecoveryButton != "" && !ValidChallengeButton(step.RecoveryButton)) {
				return nil, fmt.Errorf("invalid QTE step in %s", id)
			}
			seen := map[string]bool{}
			for _, button := range step.Buttons {
				if seen[button] || !ValidChallengeButton(button) {
					return nil, fmt.Errorf("invalid QTE chord in %s", id)
				}
				seen[button] = true
			}
		}
		if definition.Scoring != nil {
			count := len(definition.Steps)
			if count == 0 {
				count = len(definition.Buttons)
			}
			if definition.Kind != "" || definition.Scoring.PartialAt < 1 || definition.Scoring.SuccessAt <= definition.Scoring.PartialAt || definition.Scoring.SuccessAt > count {
				return nil, fmt.Errorf("invalid QTE scoring in %s", id)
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
	view := &ChallengePrompt{ID: a.definition.ID, Label: a.definition.Label, Token: a.token, Kind: a.definition.Kind, Ready: a.ready}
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
	return a.respond(input.Type, input.ChallengeToken, input.ChallengeOutcome, now)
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

// Personal QTEs and move lessons are intentionally trusted client activities.
// Receipt time is not reaction time. The enclosing event lease still bounds
// abandoned sessions and settlement still checks the account and exact attempt.
func (a *challengeAttempt) respond(kind, token, outcome string, _ time.Time) (string, error) {
	if token != a.token {
		return "", nil
	}
	if !a.ready {
		if kind != "challengeReady" {
			return "", nil
		}
		a.ready = true
		return "", nil
	}
	if kind == "challengeReady" {
		return "", nil
	}
	if kind == "challengePoll" {
		return "", nil
	}
	if kind == "continue" {
		return "", nil
	}
	if kind != "challengeResult" || (outcome != "success" && outcome != "failure" && !(outcome == "partial" && a.definition.Scoring != nil)) {
		return "", errors.New("invalid client challenge result")
	}
	return outcome, nil
}

func (active *activeEvent) challengeYield(now time.Time) Yield {
	yield := active.yield(scriptruntime.Event{Type: "challenge", Sequence: active.lastRuntimeSequence, Name: "start_challenge"})
	yield.Challenge = active.challenge.prompt(now)
	return yield
}
