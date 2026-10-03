package dialoguestate

import (
	"reflect"
	"testing"
)

func TestNativeBankAddressesAndPackedStorage(t *testing.T) {
	banks := NewStory().State.Banks
	for _, input := range []struct {
		address string
		value   int64
	}{{"2:0", 1}, {"2:7", 1}, {"2:8", 1}, {"2:832", 1}, {"2:1023", 1}, {"3:63", 1}, {"4:31", 255}} {
		address, err := ParseBankAddress(input.address)
		if err != nil {
			t.Fatal(err)
		}
		if err := banks.Write(address, input.value); err != nil {
			t.Fatal(err)
		}
		if value, err := banks.Read(address); err != nil || value != input.value {
			t.Fatalf("%s read=%d err=%v", input.address, value, err)
		}
	}
	if banks.Bank2[0] != 0x81 || banks.Bank2[1] != 1 || banks.Bank2[104] != 1 || banks.Bank2[127] != 0x80 || banks.Bank3[7] != 0x80 || banks.Bank4[31] != 255 {
		t.Fatalf("incorrect packed layout: %#v", banks)
	}
	if err := banks.Write(BankAddress{2, 7}, 0); err != nil || banks.Bank2[0] != 1 {
		t.Fatalf("clear changed neighboring bits: %x %v", banks.Bank2[0], err)
	}
	for _, text := range []string{"2:-1", "2:1024", "3:64", "4:32", "1:0", "02:0", "2:00", "2:+1", "2:0 ", " 2:0", "2:1:0", "2:1e2", "2:0;delete"} {
		if _, err := ParseBankAddress(text); err == nil {
			t.Errorf("accepted %q", text)
		}
	}
	before := NewStory()
	for _, input := range []struct {
		address BankAddress
		value   int64
	}{
		{BankAddress{2, 0}, 2}, {BankAddress{3, 0}, -1}, {BankAddress{4, 0}, 256},
		{BankAddress{2, 1024}, 0}, {BankAddress{9, 0}, 0},
	} {
		if err := before.State.Banks.Write(input.address, input.value); err == nil {
			t.Errorf("accepted %#v", input)
		}
	}
	if !reflect.DeepEqual(before, NewStory()) {
		t.Fatal("rejected writes mutated state")
	}
	if _, err := (StoryBanks{}).Read(BankAddress{2, 0}); err == nil {
		t.Fatal("missing bank silently read as zero")
	}
}

func TestSnapshotCloneOwnsAllMutableStorage(t *testing.T) {
	source := NewStory()
	actor, history := "INE_", 7
	source.ProgressIndices.DynamicIdentities[0], source.Random.History[0] = &actor, &history
	cloned := source.Clone()
	cloned.State.Banks.Bank2[0] = 1
	cloned.State.Banks.Bank3[0] = 1
	cloned.State.Banks.Bank4[0] = 1
	cloned.Progress[0] = 1
	cloned.GameState.ScriptBits[0] = 1
	cloned.GameState.ActorBytes["INE_"] = 1
	*cloned.ProgressIndices.DynamicIdentities[0] = "AKIR"
	*cloned.Random.History[0] = 2
	want := NewStory()
	want.ProgressIndices.DynamicIdentities[0], want.Random.History[0] = &actor, &history
	if !reflect.DeepEqual(source, want) {
		t.Fatal("clone mutation leaked into source")
	}
}
