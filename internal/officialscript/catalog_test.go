package officialscript

import (
	"fmt"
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
		if !isMenuWaitTransition(transition.ID) {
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

func TestStorySlugCatalogNameAndWaitPrefixGeneralization(t *testing.T) {
	if got := catalogNameForStorySlug("story-s1-first-allowance"); got != "first-allowance" {
		t.Fatalf("S1 catalog name = %q, want first-allowance", got)
	}
	if got := catalogNameForStorySlug("story-s2-opening-arrival"); got != "s2-opening-arrival" {
		t.Fatalf("S2 catalog name = %q, want s2-opening-arrival", got)
	}
	if !isMenuWaitTransition("s1.wait.lunch") || !isMenuWaitTransition("s2.wait.morning") {
		t.Fatal("expected s1.wait.* and s2.wait.* to be menu wait transitions")
	}
	if isMenuWaitTransition("s2.opening.hong-kong-arrival") || isMenuWaitTransition("s2.guest-house.next-morning") {
		t.Fatal("expected private S2 chapter transitions not to be menu waits")
	}
}

func TestShenmue2StorySliceCatalogEntriesPresent(t *testing.T) {
	want := map[string]struct {
		slug string
		area string
	}{
		"closing-credits": {slug: "story-s1-closing-credits", area: "MEND"},
		"s2-opening":       {slug: "story-s2-opening", area: "AR01"},
		"s2-bag-theft":     {slug: "story-s2-bag-theft", area: "AR02"},
		"s2-wong-chase":    {slug: "story-s2-wong-chase", area: "AR02"},
		"s2-guest-house":   {slug: "story-s2-guest-house", area: "WSY0"},
		"s2-yan-tin":       {slug: "story-s2-yan-tin", area: "WKA0"},
		"s2-man-mo-temple":        {slug: "story-s2-man-mo-temple", area: "WB01"},
		"s2-da-yuan":              {slug: "story-s2-da-yuan", area: "WTA0"},
		"s2-wude-jianmin":         {slug: "story-s2-wude-jianmin", area: "WK00"},
		"s2-wude-zhangyu":         {slug: "story-s2-wude-zhangyu", area: "WN00"},
		"s2-wude-zhoushan":        {slug: "story-s2-wude-zhoushan", area: "WESM"},
		"s2-wude-guixiang":        {slug: "story-s2-wude-guixiang", area: "WK00"},
		"s2-man-mo-chores":        {slug: "story-s2-man-mo-chores", area: "WB01"},
		"s2-da-yuan-ending":       {slug: "story-s2-da-yuan-ending", area: "WTA0"},
		"s2-chawan-sign":          {slug: "story-s2-chawan-sign", area: "WT00"},
		"s2-airing-books":         {slug: "story-s2-airing-books", area: "WBBK"},
		"s2-man-mo-bistro":        {slug: "story-s2-man-mo-bistro", area: "TOFB"},
		"s2-beverly-hills-wharf":            {slug: "story-s2-beverly-hills-wharf", area: "AB00"},
		"s2-ren-of-the-heavens":             {slug: "story-s2-ren-of-the-heavens", area: "AK00"},
		"s2-kowloon-arrival":                {slug: "story-s2-kowloon-arrival", area: "Q100"},
		"s2-kowloon-rens-hideout":           {slug: "story-s2-kowloon-rens-hideout", area: "QRR0"},
		"s2-kowloon-yuans-room":             {slug: "story-s2-kowloon-yuans-room", area: "QEDJ"},
		"s2-kowloon-yuanda-zhu":             {slug: "story-s2-kowloon-yuanda-zhu", area: "QDKJ"},
		"s2-kowloon-yellow-head-rooftop":    {slug: "story-s2-kowloon-yellow-head-rooftop", area: "QFRR"},
		"s2-guilin-langhuishan":             {slug: "story-s2-guilin-langhuishan", area: "KRH1"},
		"s2-guilin-path-to-bailu":           {slug: "story-s2-guilin-path-to-bailu", area: "KWW1"},
		"s2-guilin-shenhuas-house":          {slug: "story-s2-guilin-shenhuas-house", area: "KSH1"},
	}
	for name, expected := range want {
		def, ok := Lookup(name)
		if !ok {
			t.Fatalf("missing catalog entry %q", name)
		}
		if def.Slug != expected.slug {
			t.Fatalf("Lookup(%q).Slug = %q, want %q", name, def.Slug, expected.slug)
		}
		if len(def.Triggers) != 1 || def.Triggers[0].Kind != "enter" || def.Triggers[0].Area != expected.area {
			t.Fatalf("Lookup(%q).Triggers = %+v, want enter/%s", name, def.Triggers, expected.area)
		}
	}
}
