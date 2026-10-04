package dialoguestate

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestDecodeStoredPreservesLegacyProgress(t *testing.T) {
	for _, version := range []string{"v1", "v2", "v3", "v4"} {
		t.Run(version, func(t *testing.T) {
			want := Default()
			want.Revision = 3
			want.Progress[17] = 89
			want.State.Banks.Bank2[7] = 123
			if version != "v2" {
				want.GameState.ActorBytes["AKIR"] = 12
			}
			if version == "v1" || version == "v4" {
				want.GameState.ScriptBits[3] = 99
			}
			encoded, _ := json.Marshal(want)
			var fields map[string]any
			_ = json.Unmarshal(encoded, &fields)
			fields["schema"] = "new-yokosuka-native-dialogue-snapshot-" + version
			delete(fields["gameState"].(map[string]any), "sceneParameters")
			if version == "v2" {
				delete(fields, "gameState")
			}
			if version == "v3" {
				delete(fields["gameState"].(map[string]any), "scriptBits")
			}
			encoded, _ = json.Marshal(fields)
			got, err := DecodeStored(encoded)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatal("conversion changed existing progress")
			}
			encoded, _ = json.Marshal(got)
			again, err := DecodeStored(encoded)
			if err != nil || !reflect.DeepEqual(again, want) {
				t.Fatal("conversion is not idempotent", err)
			}
		})
	}
}

func TestDecodeStoredRejectsMalformedAndUnknownStates(t *testing.T) {
	for _, mutate := range []func(map[string]any){
		func(f map[string]any) { f["schema"] = "unknown" },
		func(f map[string]any) { f["progress"] = "AA==" },
		func(f map[string]any) { f["gameState"] = nil },
		func(f map[string]any) { delete(f["gameState"].(map[string]any), "sceneParameters") },
		func(f map[string]any) {
			f["schema"] = "new-yokosuka-native-dialogue-snapshot-v1"
			f["gameState"].(map[string]any)["sceneParameters"] = nil
		},
		func(f map[string]any) {
			f["schema"] = "new-yokosuka-native-dialogue-snapshot-v4"
			f["gameState"].(map[string]any)["sceneParameters"] = "AA=="
		},
		func(f map[string]any) {
			f["schema"] = "new-yokosuka-native-dialogue-snapshot-v4"
			delete(f, "gameState")
		},
	} {
		encoded, _ := json.Marshal(Default())
		var fields map[string]any
		_ = json.Unmarshal(encoded, &fields)
		mutate(fields)
		encoded, _ = json.Marshal(fields)
		if _, err := DecodeStored(encoded); err == nil {
			t.Fatal("malformed snapshot accepted")
		}
	}
}
