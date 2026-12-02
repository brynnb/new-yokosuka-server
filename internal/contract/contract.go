package contract

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"

	"github.com/brynnb/new-yokosuka-server/internal/protocol"
	"github.com/brynnb/new-yokosuka-server/internal/realtime"
	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptevent"
	"github.com/brynnb/new-yokosuka-server/internal/travelaccess"
	"github.com/brynnb/new-yokosuka-server/internal/vending"
)

// Build computes the server's runtime contract fingerprint from its embedded
// shared JSON catalogs, reflected protocol wire structs, and Go VCS build info.
// No manual version bump is needed when adding wire fields or syncing catalogs.
func Build() (*protocol.ServerContract, error) {
	hashes := make(map[string]string, 14)

	add := func(name string, raw []byte, stripKeys ...string) error {
		hash, err := protocol.CanonicalJSONHash(raw, stripKeys...)
		if err != nil {
			return fmt.Errorf("hash contract %s: %w", name, err)
		}
		hashes[name] = hash
		return nil
	}

	realtimeSources := realtime.ContractSources()
	if err := add("vehicle-spawns", realtimeSources["vehicle-spawns"]); err != nil {
		return nil, err
	}
	var s2Worlds []string
	if err := json.Unmarshal(realtimeSources["shenmue2-exploration-worlds"], &s2Worlds); err != nil {
		return nil, fmt.Errorf("parse shenmue2-exploration-worlds: %w", err)
	}
	sort.Strings(s2Worlds)
	s2Hash, err := protocol.CanonicalValueHash(s2Worlds)
	if err != nil {
		return nil, fmt.Errorf("hash shenmue2-exploration-worlds: %w", err)
	}
	hashes["shenmue2-exploration-worlds"] = s2Hash

	for name, raw := range scriptcontent.ContractSources() {
		if err := add(name, raw); err != nil {
			return nil, err
		}
	}
	for name, raw := range scriptevent.ContractSources() {
		if err := add(name, raw); err != nil {
			return nil, err
		}
	}
	if err := add("timed-transition-access", travelaccess.RawRulesJSON(), "generatedFrom"); err != nil {
		return nil, err
	}
	if err := add("vending-machines", vending.RawManifestJSON(), "source"); err != nil {
		return nil, err
	}

	revision, modified := protocol.BuildVCSInfo()
	return &protocol.ServerContract{
		ProtocolVersion: protocol.Version,
		VCSRevision:     revision,
		VCSModified:     modified,
		CharacterFields: protocol.JSONFieldNames(reflect.TypeOf(protocol.CharacterProfile{})),
		WelcomeFields:   protocol.JSONFieldNames(reflect.TypeOf(protocol.Welcome{})),
		ContractHashes:  hashes,
	}, nil
}
