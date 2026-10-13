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
	ID       string   `json:"id"`
	Label    string   `json:"label"`
	Buttons  []string `json:"buttons"`
	WindowMs int64    `json:"windowMs"`
}

type ChallengePrompt struct {
	ID           string `json:"id"`
	Label        string `json:"label"`
	Token        string `json:"token"`
	Button       string `json:"button,omitempty"`
	Index        int    `json:"index"`
	Count        int    `json:"count"`
	Ready        bool   `json:"ready"`
	DeadlineMs   int64  `json:"deadlineMs,omitempty"`
	ServerTimeMs int64  `json:"serverTimeMs"`
}

type challengeAttempt struct {
	definition challengeDefinition
	index      int
	ready      bool
	token      string
	deadline   time.Time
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
		if len(definition.Buttons) == 0 || definition.WindowMs <= 0 {
			return nil, fmt.Errorf("invalid challenge %s", id)
		}
		for _, button := range definition.Buttons {
			if !ValidChallengeButton(button) {
				return nil, fmt.Errorf("unknown challenge button %q", button)
			}
		}
		attempt := &challengeAttempt{definition: definition}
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
	if a.ready {
		view.Button = a.definition.Buttons[a.index]
		view.DeadlineMs = a.deadline.UnixMilli()
	}
	return view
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
