package store

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestHKDCurrencyValidationAndSerialization(t *testing.T) {
	var s *Store
	ctx := context.Background()
	if _, err := s.CreditHKD(ctx, 1, 0, "k1", "zero"); err == nil {
		t.Fatal("expected CreditHKD(0) to fail")
	}
	if _, err := s.CreditHKD(ctx, 1, -50, "k2", "negative"); err == nil {
		t.Fatal("expected CreditHKD(-50) to fail")
	}
	if _, err := s.SpendHKD(ctx, 1, 0, "k3", "zero"); err == nil {
		t.Fatal("expected SpendHKD(0) to fail")
	}
	if _, err := s.SpendHKD(ctx, 1, -10, "k4", "negative"); err == nil {
		t.Fatal("expected SpendHKD(-10) to fail")
	}

	character := Character{ID: 1, Name: "Ryo", Yen: 12345, HKD: 678}
	encoded, err := json.Marshal(character)
	if err != nil {
		t.Fatalf("marshal Character: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("unmarshal Character: %v", err)
	}
	if decoded["yen"] != float64(12345) || decoded["hkd"] != float64(678) {
		t.Fatalf("serialized balances = yen:%v hkd:%v, want yen:12345 hkd:678", decoded["yen"], decoded["hkd"])
	}

	scriptState := CharacterScriptState{Yen: 9000, HKD: 450}
	stateJSON, err := json.Marshal(scriptState)
	if err != nil {
		t.Fatalf("marshal CharacterScriptState: %v", err)
	}
	if !strings.Contains(string(stateJSON), `"yen":9000`) || !strings.Contains(string(stateJSON), `"hkd":450`) {
		t.Fatalf("unexpected CharacterScriptState JSON: %s", stateJSON)
	}
}

func TestHKDMigrationAddsIsolatedNonNegativeColumns(t *testing.T) {
	raw, err := migrationFiles.ReadFile("migrations/024_story_hkd_currency.sql")
	if err != nil {
		t.Fatalf("read 024_story_hkd_currency.sql: %v", err)
	}
	sqlText := string(raw)
	for _, want := range []string{
		"ALTER TABLE characters",
		"ADD COLUMN hkd bigint NOT NULL DEFAULT 0 CHECK (hkd >= 0)",
		"ALTER TABLE economy_events",
		"ADD COLUMN hkd_delta bigint NOT NULL DEFAULT 0",
	} {
		if !strings.Contains(sqlText, want) {
			t.Fatalf("migration missing %q:\n%s", want, sqlText)
		}
	}
	if strings.Contains(strings.ToLower(sqlText), "update characters set yen") || strings.Contains(strings.ToLower(sqlText), "drop column yen") {
		t.Fatalf("HKD migration must never overwrite or drop yen:\n%s", sqlText)
	}
}
