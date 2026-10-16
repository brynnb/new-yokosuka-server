package officialscript

import (
	"fmt"
	"strings"
	"testing"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
)

func TestCatalogNamesResolveUniqueDefinitions(t *testing.T) {
	names := Names()
	if len(names) == 0 {
		t.Fatal("official script catalog is empty")
	}
	seenNames := make(map[string]bool, len(names))
	seenSlugs := make(map[string]bool, len(names))
	seenTriggers := make(map[string]string)
	for _, name := range names {
		if name == "" || seenNames[name] {
			t.Fatalf("invalid or duplicate catalog name %q", name)
		}
		seenNames[name] = true
		definition, found := Lookup(name)
		if !found {
			t.Fatalf("catalog name %q does not resolve", name)
		}
		if definition.Slug == "" || seenSlugs[definition.Slug] {
			t.Fatalf("catalog name %q resolved invalid or duplicate slug %q", name, definition.Slug)
		}
		seenSlugs[definition.Slug] = true
		for _, trigger := range definition.Triggers {
			key := fmt.Sprintf("%s:%s:%s:%s:%s:%d", trigger.Kind, trigger.Area, trigger.Actor, trigger.Object, trigger.Activity, trigger.Priority)
			if previous, found := seenTriggers[key]; found {
				t.Fatalf("equal-priority trigger candidates %s and %s: %s", previous, name, key)
			}
			seenTriggers[key] = name
		}
	}
	if _, found := Lookup("all"); found {
		t.Fatal("all is a CLI selector, not a built-in definition")
	}
}

func TestOnlyMenuTimeTransitionsBecomeStandaloneWaitScripts(t *testing.T) {
	for _, transition := range scriptcontent.StoryTimeTransitions() {
		definition, found := Lookup(transition.ID)
		if !strings.HasPrefix(transition.ID, "s1.wait.") {
			if found {
				t.Fatalf("private chapter transition %s became a public wait", transition.ID)
			}
			continue
		}
		if !found || len(definition.Triggers) != 1 || definition.Triggers[0].Kind != "activity" || definition.Triggers[0].Activity != transition.ID {
			t.Fatalf("menu wait %s has no matching standalone script", transition.ID)
		}
	}
}
