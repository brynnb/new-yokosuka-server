package protocol

import (
	"reflect"
	"slices"
	"testing"
)

func TestJSONFieldNamesReflectsCharacterProfileAndWelcome(t *testing.T) {
	characterFields := JSONFieldNames(reflect.TypeOf(CharacterProfile{}))
	for _, want := range []string{"allowanceLastPaidDay", "storyFlags", "scriptStateRevision", "storyTimeMs", "playMode", "yen", "hkd"} {
		if !slices.Contains(characterFields, want) {
			t.Fatalf("CharacterProfile JSONFieldNames missing %q: %v", want, characterFields)
		}
	}
	welcomeFields := JSONFieldNames(reflect.TypeOf(Welcome{}))
	for _, want := range []string{"v", "type", "character", "serverContract"} {
		if !slices.Contains(welcomeFields, want) {
			t.Fatalf("Welcome JSONFieldNames missing %q: %v", want, welcomeFields)
		}
	}
}

func TestCanonicalJSONHashNormalizesKeyOrderWhitespaceAndStripKeys(t *testing.T) {
	a, err := CanonicalJSONHash([]byte(`{"b": 1, "a": {"z": "x<y>&z", "source": "ignore"}, "generatedFrom": "a"}`), "source", "generatedFrom")
	if err != nil {
		t.Fatal(err)
	}
	b, err := CanonicalJSONHash([]byte(`{"a":{"z":"x<y>&z"},"b":1}`))
	if err != nil {
		t.Fatal(err)
	}
	if a != b {
		t.Fatalf("canonical hashes differed: %s != %s", a, b)
	}
	if len(a) != 16 {
		t.Fatalf("expected 16-char hash, got %q", a)
	}
}
