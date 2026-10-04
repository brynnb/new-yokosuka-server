package dialoguestate

import (
	"encoding/json"
	"fmt"
)

// DecodeStored translates pre-split saves at the persistence boundary. The
// standalone repository reused v1 for the former v4 layout. V5 adds saved scene
// parameters. Wire validation stays strict; only stored old versions upgrade.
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
	legacyOpening := snapshot.Schema == "new-yokosuka-native-dialogue-snapshot-v1" && !hasGameState
	switch snapshot.Schema {
	case Schema:
		return snapshot, snapshot.Validate()
	case "new-yokosuka-native-dialogue-snapshot-v1",
		"new-yokosuka-native-dialogue-snapshot-v2",
		"new-yokosuka-native-dialogue-snapshot-v3",
		"new-yokosuka-native-dialogue-snapshot-v4":
	default:
		return Snapshot{}, fmt.Errorf("unsupported stored dialogue snapshot schema %q", snapshot.Schema)
	}
	var gameFields map[string]json.RawMessage
	if hasGameState {
		if err := json.Unmarshal(fields["gameState"], &gameFields); err != nil {
			return Snapshot{}, err
		}
	}
	// Pre-v5 New Yokosuka never executed/persisted this buffer. Initialize
	// only absent legacy fields to the verified cold-image zeros. A present
	// null, truncated value, or incomplete v5 record is corruption, not a reset.
	if _, exists := gameFields["sceneParameters"]; !exists {
		snapshot.GameState.SceneParameters = make([]byte, SceneParametersByteLength)
	}
	// Only initialize fields that did not exist in the source version.
	if legacyOpening || snapshot.Schema == "new-yokosuka-native-dialogue-snapshot-v2" {
		if !hasGameState {
			snapshot.GameState.ActorBytes = make(map[string]uint8)
			snapshot.GameState.ScriptBits = make([]byte, PersistentScriptBitsByteLength)
		}
	} else if snapshot.Schema == "new-yokosuka-native-dialogue-snapshot-v3" {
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
