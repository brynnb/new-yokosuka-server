package scriptevent

// Personal Story fights are intentionally client-simulated. This owner checks
// the current attempt and allowed result, never hits, health, movement or AI.
// Results stay provisional until the enclosing Yarn transaction settles.
import (
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
)

//go:embed combats.json
var combatJSON []byte
var ErrInvalidCombatInput = errors.New("invalid combat response")
var ErrStaleCombatInput = errors.New("combat response has no matching attempt")

type combatDefinition struct {
	ID, Label string
	TimeoutMs int64
	Outcomes  []string
}
type CombatView struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Token       string `json:"token"`
	Ready       bool   `json:"ready"`
	RemainingMs int64  `json:"remainingMs"`
}
type combatAttempt struct {
	definition                  combatDefinition
	token                       string
	ready                       bool
	created, started, lastRenew time.Time
}

func newCombat(id string) (*combatAttempt, error) {
	var catalog struct {
		Schema     string
		Encounters []combatDefinition
	}
	if err := json.Unmarshal(combatJSON, &catalog); err != nil {
		return nil, err
	}
	if catalog.Schema != "new-yokosuka-story-combat-results-v1" {
		return nil, errors.New("unsupported combat contract")
	}
	for _, def := range catalog.Encounters {
		if def.ID != id {
			continue
		}
		if def.TimeoutMs <= 0 || def.TimeoutMs > 3600000 || len(def.Outcomes) == 0 {
			return nil, fmt.Errorf("invalid combat contract %s", id)
		}
		var nonce [16]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			return nil, err
		}
		return &combatAttempt{definition: def, token: hex.EncodeToString(nonce[:])}, nil
	}
	return nil, fmt.Errorf("unknown combat %q", id)
}
func ValidateCombatResult(result *scriptruntime.CombatResult) bool {
	return result != nil && slices.Contains([]string{"success", "defeated", "practiced", "failure"}, result.Outcome)
}
func (a *combatAttempt) respond(input scriptruntime.Input, now time.Time) (string, error) {
	// Ordinary dialogue acknowledgements cannot finish a fight. Preserve the
	// generic event continuation contract, including its bounded expiry.
	if input.Type == "continue" {
		if a.ready && now.Sub(a.started).Milliseconds() > a.definition.TimeoutMs {
			return "failure", nil
		}
		return "", nil
	}
	if input.CombatToken != a.token {
		return "", nil // A delayed response for an older attempt cannot touch this one.
	}
	if input.Type != "combatReady" && input.Type != "combatPoll" && input.Type != "combatResult" {
		return "", ErrInvalidCombatInput
	}
	if input.Type == "combatResult" {
		if !a.ready || !ValidateCombatResult(input.Combat) || !slices.Contains(a.definition.Outcomes, input.Combat.Outcome) {
			return "", ErrInvalidCombatInput
		}
	} else if input.Combat != nil {
		return "", ErrInvalidCombatInput
	}
	if a.ready && now.Sub(a.started).Milliseconds() > a.definition.TimeoutMs || !a.ready && now.Sub(a.created) > 2*time.Minute {
		return "failure", nil
	}
	if input.Type == "combatReady" && !a.ready {
		a.ready = true
		a.started = now
	}
	if input.Type == "combatResult" {
		return input.Combat.Outcome, nil
	}
	return "", nil
}
func (a *combatAttempt) view(now time.Time) *CombatView {
	remaining := a.definition.TimeoutMs
	if a.ready {
		remaining = max(0, remaining-now.Sub(a.started).Milliseconds())
	}
	return &CombatView{ID: a.definition.ID, Label: a.definition.Label, Token: a.token, Ready: a.ready, RemainingMs: remaining}
}
func (active *activeEvent) combatYield(now time.Time) Yield {
	y := active.yield(scriptruntime.Event{Type: "combat", Sequence: active.lastRuntimeSequence, Name: "start_combat"})
	y.Combat = active.combat.view(now)
	return y
}
