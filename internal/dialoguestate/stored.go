package dialoguestate

import (
	"encoding/json"
	"fmt"
)

// DecodeStored translates pre-split saves at the persistence boundary. The
// standalone repository reused v1 for the former v4 layout; wire validation
// must remain strict, while stored v2/v3/v4 records retain all native progress.
func DecodeStored(encoded []byte) (Snapshot, error) {
	var snapshot Snapshot
	if err := json.Unmarshal(encoded, &snapshot); err != nil {
		return Snapshot{}, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &fields); err != nil {
		return Snapshot{}, err
	}
	_, hasGameState := fields["gameState"]
	legacyOpening := snapshot.Schema == Schema && !hasGameState
	switch snapshot.Schema {
	case Schema:
		if !legacyOpening {
			return snapshot, snapshot.Validate()
		}
	case "new-yokosuka-native-dialogue-snapshot-v2",
		"new-yokosuka-native-dialogue-snapshot-v3",
		"new-yokosuka-native-dialogue-snapshot-v4":
	default:
		return Snapshot{}, fmt.Errorf("unsupported stored dialogue snapshot schema %q", snapshot.Schema)
	}
	// Only initialize fields that did not exist in the source version.
	if legacyOpening || snapshot.Schema == "new-yokosuka-native-dialogue-snapshot-v2" {
		if !hasGameState {
			snapshot.GameState.ActorBytes = make(map[string]uint8)
			snapshot.GameState.ScriptBits = make([]byte, PersistentScriptBitsByteLength)
		}
	} else if snapshot.Schema == "new-yokosuka-native-dialogue-snapshot-v3" {
		var gameFields map[string]json.RawMessage
		if err := json.Unmarshal(fields["gameState"], &gameFields); err != nil {
			return Snapshot{}, err
		}
		if _, exists := gameFields["scriptBits"]; !exists {
			snapshot.GameState.ScriptBits = make([]byte, PersistentScriptBitsByteLength)
		}
	}
	snapshot.Schema = Schema
	if err := snapshot.Validate(); err != nil {
		return Snapshot{}, err
	}
	if legacyOpening {
		// Original v1 predates the established post-opening free-roam flags.
		for index, value := range freeRoamStoryBank2 {
			snapshot.State.Banks.Bank2[index] |= value
		}
		for index, value := range freeRoamStoryBank3 {
			snapshot.State.Banks.Bank3[index] |= value
		}
	}
	return snapshot, nil
}
