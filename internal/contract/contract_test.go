package contract

import (
	"slices"
	"testing"

	"github.com/brynnb/new-yokosuka-server/internal/protocol"
)

func TestBuildProducesAllSharedCatalogHashesAndReflectedFields(t *testing.T) {
	c, err := Build()
	if err != nil {
		t.Fatalf("contract.Build() failed: %v", err)
	}
	if c.ProtocolVersion != protocol.Version {
		t.Fatalf("protocolVersion = %d, want %d", c.ProtocolVersion, protocol.Version)
	}
	wantCatalogs := []string{
		"vehicle-spawns",
		"shenmue2-exploration-worlds",
		"server-command-registry",
		"story-time-transitions",
		"story-destinations",
		"story-regions",
		"story-actor-presence",
		"story-challenges",
		"story-combat",
		"forklift-race-course",
		"story-navigation",
		"story-driving",
		"timed-transition-access",
		"vending-machines",
	}
	for _, name := range wantCatalogs {
		hash := c.ContractHashes[name]
		if len(hash) != 16 {
			t.Fatalf("contract %q hash = %q, want 16 hex chars", name, hash)
		}
	}
	for _, field := range []string{"allowanceLastPaidDay", "storyFlags", "scriptStateRevision", "storyTimeMs", "yen", "hkd"} {
		if !slices.Contains(c.CharacterFields, field) {
			t.Fatalf("CharacterFields missing %q", field)
		}
	}
}
