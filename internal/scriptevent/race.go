package scriptevent

import (
	_ "embed"
	"encoding/json"
	"errors"
	"math"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
)

//go:embed forklift_race_course.json
var forkliftRaceCourseJSON []byte

type RaceCheckpoint struct {
	X      float64 `json:"x"`
	Z      float64 `json:"z"`
	Radius float64 `json:"radius"`
}
type RaceCourse struct {
	Laps        int              `json:"laps"`
	Checkpoints []RaceCheckpoint `json:"checkpoints"`
}

func ForkliftRaceCourse() RaceCourse {
	var course RaceCourse
	if err := json.Unmarshal(forkliftRaceCourseJSON, &course); err != nil || course.Laps != 3 || len(course.Checkpoints) != 13 {
		panic("invalid forklift race course")
	}
	return course
}

type RaceDefinition struct {
	WorldID         string     `json:"worldId"`
	Vehicle         [4]float64 `json:"vehicle"`
	DurationSeconds int        `json:"durationSeconds"`
}

func (d RaceDefinition) Validate() error {
	if d.WorldID != "ma00race" || d.DurationSeconds < 60 || d.DurationSeconds > 3600 {
		return errors.New("invalid race definition")
	}
	for _, v := range d.Vehicle {
		if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > 10000 {
			return errors.New("invalid race spawn")
		}
	}
	return nil
}

type RaceView struct {
	VehicleID   string `json:"vehicleId"`
	WorldID     string `json:"worldId"`
	Lap         int    `json:"lap"`
	Laps        int    `json:"laps"`
	Checkpoint  int    `json:"checkpoint"`
	Passed      int    `json:"passed"`
	CountdownMs int64  `json:"countdownMs"`
	ElapsedMs   int64  `json:"elapsedMs"`
	RemainingMs int64  `json:"remainingMs"`
	Result      string `json:"result,omitempty"`
}
type RaceService interface {
	BeginRace(account, character, run int64, token string, d RaceDefinition, now time.Time) (RaceView, error)
	PollRace(account, character, run int64, token string, now time.Time) (RaceView, error)
	EndRace(account, character, run int64, token string)
}
type raceAttempt struct {
	service                       RaceService
	definition                    RaceDefinition
	accountID, characterID, runID int64
	token                         string
	view                          RaceView
	ready                         bool
	lastRenew                     time.Time
}

func (a *raceAttempt) respond(input scriptruntime.Input, now time.Time) (string, error) {
	if input.ChallengeToken != a.token {
		return "", nil
	}
	if !a.ready {
		if input.Type != "challengeReady" {
			return "", nil
		}
		view, err := a.service.BeginRace(a.accountID, a.characterID, a.runID, a.token, a.definition, now)
		if err != nil {
			return "", err
		}
		a.view, a.ready = view, true
		return "", nil
	}
	if input.Type != "challengePoll" {
		return "", nil
	}
	view, err := a.service.PollRace(a.accountID, a.characterID, a.runID, a.token, now)
	if err != nil {
		return "", err
	}
	if view.Result != "" && view.Result != "success" && view.Result != "failure" {
		return "", errors.New("invalid race result")
	}
	course := ForkliftRaceCourse()
	if view.Result == "success" && view.Passed != course.Laps*len(course.Checkpoints) {
		return "", errors.New("incomplete race result")
	}
	a.view = view
	return view.Result, nil
}
func (a *raceAttempt) close() {
	if a.service != nil {
		a.service.EndRace(a.accountID, a.characterID, a.runID, a.token)
		a.service = nil
	}
}
