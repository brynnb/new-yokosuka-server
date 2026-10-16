package scriptevent

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/brynnb/new-yokosuka-server/internal/store"
)

//go:embed story_actor_presence.json
var storyActorPresenceSource []byte

var storyActorPresenceRules = func() map[string][]string {
	var catalog struct {
		Schema string `json:"schema"`
		Rules  []struct {
			ActorCode     string   `json:"actorCode"`
			ExcludedFlags []string `json:"excludedFlags"`
		} `json:"rules"`
	}
	if err := json.Unmarshal(storyActorPresenceSource, &catalog); err != nil || catalog.Schema != "new-yokosuka-story-actor-presence-v1" {
		panic("invalid Story actor presence catalog")
	}
	result := map[string][]string{}
	actorCode := regexp.MustCompile(`^[A-Z0-9_]{4}$`)
	for _, rule := range catalog.Rules {
		if !actorCode.MatchString(rule.ActorCode) || result[rule.ActorCode] != nil || len(rule.ExcludedFlags) == 0 {
			panic("invalid Story actor presence rule")
		}
		for _, flag := range rule.ExcludedFlags {
			if !strings.HasPrefix(flag, "story.s1.") {
				panic("invalid Story actor presence flag")
			}
		}
		result[rule.ActorCode] = rule.ExcludedFlags
	}
	return result
}()

// The character's existing saved flags project a private actor view. Never
// mutate the ambient snapshot shared with another player or create another save.
func storyActorPresent(actor string, mode string, flags map[string]bool) bool {
	if mode != store.StoryMode {
		return true
	}
	for _, flag := range storyActorPresenceRules[actor] {
		if flags[flag] {
			return false
		}
	}
	return true
}
