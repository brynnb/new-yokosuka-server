package realtime

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
)

// Generated from the client's grounded exploration catalog. Keep an explicit
// allowlist: accepting an arbitrary s2-prefixed ID would create phantom worlds.
//
//go:embed shenmue2_exploration_worlds.json
var shenmue2ExplorationWorldJSON []byte

func init() {
	var ids []string
	if err := json.Unmarshal(shenmue2ExplorationWorldJSON, &ids); err != nil {
		panic(fmt.Errorf("load Shenmue II exploration worlds: %w", err))
	}
	pattern := regexp.MustCompile(`^s2d[234][a-z0-9]{4}$`)
	for _, id := range ids {
		if !pattern.MatchString(id) {
			panic("invalid Shenmue II exploration world: " + id)
		}
		if _, exists := validWorlds[id]; exists {
			panic("duplicate Shenmue II exploration world: " + id)
		}
		validWorlds[id] = struct{}{}
	}
}
