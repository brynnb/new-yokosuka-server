package scriptevent

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
)

func TestCombatContractOwnsResultsNotSimulation(t *testing.T) {
	var catalog struct{ Encounters []combatDefinition }
	if err := json.Unmarshal(combatJSON, &catalog); err != nil {
		t.Fatal(err)
	}
	if len(catalog.Encounters) != 20 {
		t.Fatalf("expected 20 registered combat encounters, got %d", len(catalog.Encounters))
	}
	ids := map[string]bool{}
	for _, def := range catalog.Encounters {
		if ids[def.ID] {
			t.Fatalf("duplicate combat encounter %s", def.ID)
		}
		ids[def.ID] = true
	}
	for _, id := range []string{"s1.jd00.nozomi-park-rescue", "s1.jd00.nozomi-park-rescue-ally", "s1.d000.enoki-revenge"} {
		if !ids[id] {
			t.Fatalf("missing Enoki combat encounter %s", id)
		}
	}
	now := time.Unix(1000, 0)
	for _, def := range catalog.Encounters {
		for _, outcome := range def.Outcomes {
			a, err := newCombat(def.ID)
			if err != nil {
				t.Fatal(err)
			}
			a.created = now
			finish := scriptruntime.Input{Type: "combatResult", CombatToken: a.token, Combat: &scriptruntime.CombatResult{Outcome: outcome}}
			if _, err = a.respond(finish, now); err == nil {
				t.Fatal("accepted unprepared result")
			}
			if _, err = a.respond(scriptruntime.Input{Type: "combatReady", CombatToken: a.token}, now); err != nil {
				t.Fatal(err)
			}
			a.respond(scriptruntime.Input{Type: "combatReady", CombatToken: a.token}, now.Add(time.Second))
			if !a.ready || a.token != finish.CombatToken {
				t.Fatal("duplicate readiness changed attempt")
			}
			got, err := a.respond(finish, now.Add(10*time.Second))
			if err != nil || got != outcome {
				t.Fatal(def.ID, outcome, got, err)
			}
			b, _ := json.Marshal(a.view())
			for _, field := range []string{"actors", "health", "wave", "sequence", "remainingMs"} {
				if strings.Contains(string(b), `"`+field+`"`) {
					t.Fatal("simulation leaked into server contract", string(b))
				}
			}
		}
	}
}

func TestCombatResultPolicyExpiryAndKeepalive(t *testing.T) {
	now := time.Unix(1000, 0)
	a, _ := newCombat("s1.jhd0.fuku-practice")
	a.created = now
	a.respond(scriptruntime.Input{Type: "combatReady", CombatToken: a.token}, now)
	for _, value := range []string{"success", "defeated", "unknown", ""} {
		if result, err := a.respond(scriptruntime.Input{Type: "combatResult", CombatToken: a.token, Combat: &scriptruntime.CombatResult{Outcome: value}}, now); err == nil || result != "" {
			t.Fatal("invalid practice result", value)
		}
	}
	// A slow browser/network no longer needs 10 input messages per second.
	if result, err := a.respond(scriptruntime.Input{Type: "combatPoll", CombatToken: a.token}, now.Add(10*time.Second)); err != nil || result != "" {
		t.Fatal(result, err)
	}
	other, _ := newCombat("s1.jhd0.fuku-practice")
	other.created = now
	other.respond(scriptruntime.Input{Type: "combatReady", CombatToken: a.token}, now)
	if other.ready {
		t.Fatal("old token readied another attempt")
	}
	if result, err := a.respond(scriptruntime.Input{Type: "combatResult", CombatToken: a.token, Combat: &scriptruntime.CombatResult{Outcome: "practiced"}}, now.Add(5*time.Minute)); err != nil || result != "practiced" {
		t.Fatal("server re-timed the client's result", result, err)
	}
	if result, _ := other.respond(scriptruntime.Input{Type: "combatReady", CombatToken: other.token}, now.Add(3*time.Minute)); result != "failure" {
		t.Fatal("unbounded preparation")
	}
}
