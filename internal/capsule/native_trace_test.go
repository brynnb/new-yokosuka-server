package capsule

import (
	"encoding/json"
	"os"
	"testing"
)

// Generated from execution of the source D000 SH-4 bytes by the client's
// tools/worlds/verify_capsule_selection.mjs. Optional because discs stay private.
func TestOriginalCapsuleInstructionTraces(t *testing.T) {
	path := os.Getenv("CAPSULE_NATIVE_TRACES")
	if path == "" {
		t.Skip("set CAPSULE_NATIVE_TRACES to the original-bytecode verifier output")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		SourceSHA256 string `json:"sourceSha256"`
		Cases        []struct {
			MachineID string         `json:"machineId"`
			Owned     map[string]int `json:"owned"`
			Want      string         `json:"want"`
			Draws     []struct {
				Bound int `json:"bound"`
				Value int `json:"value"`
			} `json:"draws"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if fixture.SourceSHA256 != "7712f3ae8c9e154b3831bc8d8af31ebc135f35d930ae50c503a65e3af34e9b7e" || len(fixture.Cases) == 0 {
		t.Fatal("invalid native trace provenance")
	}
	catalog := MustLoad()
	for i, tc := range fixture.Cases {
		machine, ok := catalog.Machine(tc.MachineID)
		if !ok {
			t.Fatal("invalid machine")
		}
		draws := tc.Draws
		got, err := catalog.Select(machine, func(n int) (int, error) {
			if len(draws) == 0 || draws[0].Bound != n {
				t.Fatalf("trace %d: different native RNG call, bound %d", i, n)
			}
			v := draws[0].Value
			draws = draws[1:]
			return v, nil
		})(tc.Owned)
		if err != nil || got != tc.Want || len(draws) != 0 {
			t.Fatalf("trace %d: got %s %v want %s, remaining draws %d", i, got, err, tc.Want, len(draws))
		}
	}
}
