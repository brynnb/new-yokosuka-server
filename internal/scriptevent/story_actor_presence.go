package scriptevent

import (
	_ "embed"
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"github.com/brynnb/new-yokosuka-server/internal/store"
)

//go:embed story_actor_presence.json
var storyActorPresenceSource []byte

func isStoryFlagKey(flag string) bool {
	return strings.HasPrefix(flag, "story.s1.") || strings.HasPrefix(flag, "story.s2.")
}

func parseStoryActorPresence(data []byte) (map[string][]string, error) {
	var catalog struct {
		Schema string `json:"schema"`
		Rules  []struct {
			ActorCode     string   `json:"actorCode"`
			ExcludedFlags []string `json:"excludedFlags"`
			ReplacedWhen  *struct {
				RequiredFlags []string `json:"requiredFlags"`
				ExcludedFlags []string `json:"excludedFlags"`
			} `json:"replacedWhen"`
		} `json:"rules"`
	}
	if err := json.Unmarshal(data, &catalog); err != nil || catalog.Schema != "new-yokosuka-story-actor-presence-v1" {
		return nil, errors.New("invalid Story actor presence catalog")
	}
	result := map[string][]string{}
	actorCode := regexp.MustCompile(`^[A-Z0-9_]{4}$`)
	for _, rule := range catalog.Rules {
		_, duplicate := result[rule.ActorCode]
		if !actorCode.MatchString(rule.ActorCode) || duplicate || (len(rule.ExcludedFlags) == 0 && rule.ReplacedWhen == nil) {
			return nil, errors.New("invalid Story actor presence rule")
		}
		for _, flag := range rule.ExcludedFlags {
			if !isStoryFlagKey(flag) {
				return nil, errors.New("invalid Story actor presence flag")
			}
		}
		if rule.ReplacedWhen != nil {
			if len(rule.ReplacedWhen.RequiredFlags) == 0 || rule.ReplacedWhen.ExcludedFlags == nil {
				return nil, errors.New("invalid Story actor replacement")
			}
			for _, flag := range append(rule.ReplacedWhen.RequiredFlags, rule.ReplacedWhen.ExcludedFlags...) {
				if !isStoryFlagKey(flag) {
					return nil, errors.New("invalid Story actor replacement flag")
				}
			}
		}
		// Replacement changes only the client's visual placement. The logical
		// actor remains available to the server for talk and event validation.
		result[rule.ActorCode] = rule.ExcludedFlags
	}
	return result, nil
}

var storyActorPresenceRules = func() map[string][]string {
	result, err := parseStoryActorPresence(storyActorPresenceSource)
	if err != nil {
		panic(err.Error())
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
