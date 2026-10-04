package dialoguestate

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestNativeValueAddressesAndSnapshotOwnership(t *testing.T) {
	state := NewStory()
	for _, text := range []string{"01c7:0", "01c7:2", "01c7:31", "4:31", "2:832"} {
		address, err := ParseValueAddress(text)
		if err != nil {
			t.Fatal(err)
		}
		if err := address.Write(&state, 1); err != nil {
			t.Fatal(err)
		}
		if value, err := address.Read(state); err != nil || value != 1 {
			t.Fatalf("%s=%d: %v", text, value, err)
		}
	}
	for _, text := range []string{"01c7:-1", "01c7:32", "01c7:02", "01c7:+2", "01c7:2.0", "01C7:2", " 01c7:2", "01c7:2:1", "0:2"} {
		if _, err := ParseValueAddress(text); err == nil {
			t.Fatalf("accepted %q", text)
		}
	}
	address, _ := ParseValueAddress("01c7:2")
	for _, value := range []int64{-1, 256} {
		if err := address.Write(&state, value); err == nil {
			t.Fatalf("accepted %d", value)
		}
	}
	cloned := state.Clone()
	if err := address.Write(&cloned, 255); err != nil {
		t.Fatal(err)
	}
	if state.GameState.SceneParameters[2] != 1 {
		t.Fatal("clone aliases source")
	}
	encoded, _ := json.Marshal(cloned)
	loaded, err := DecodeStored(encoded)
	if err != nil || !reflect.DeepEqual(loaded, cloned) {
		t.Fatalf("round trip: %v", err)
	}
	cloned.GameState.SceneParameters = nil
	if err := cloned.Validate(); err == nil {
		t.Fatal("accepted missing parameters")
	}
	if _, err := address.Read(cloned); err == nil {
		t.Fatal("missing parameters returned zero")
	}
	if err := address.Write(&cloned, 1); err == nil {
		t.Fatal("wrote missing parameters")
	}
}
