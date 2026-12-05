package officialscript

import (
	"fmt"
	"strings"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptevent"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func isMenuWaitTransition(id string) bool {
	return strings.HasPrefix(id, "s1.wait.") || strings.HasPrefix(id, "s2.wait.")
}

func init() {
	for _, transition := range scriptcontent.StoryTimeTransitions() {
		// Only menu waits are independently callable. Chapter clock transitions
		// belong to their Yarn event and may share its slug after normalization.
		if !isMenuWaitTransition(transition.ID) {
			continue
		}
		catalog = append(catalog, catalogEntry{name: transition.ID, build: func() store.OfficialYarnImport {
			gate := `play_mode() != "story" || !opening_completed()`
			if !transition.NextDay {
				gate += fmt.Sprintf(" || game_hour() >= %v", float64(transition.Hour)+float64(transition.Minute)/60)
			}
			date, hour := "1986-12-03", 10.0
			return store.OfficialYarnImport{Slug: "story-" + strings.ReplaceAll(transition.ID, ".", "-"), Title: transition.Label,
				Description:   "Authored waiting adaptation using the saved personal clock. Original S1 business hours and 08:30 waking time; no claim that S1 had a wait-anywhere menu.",
				Summary:       "Confirm a personal time transition; cancellation and declined gates do not advance time. Location, inventory, money and story clues stay unchanged.",
				NativeSources: []store.NativeSourceReference{{Role: "authored-policy", Locator: "internal/scriptcontent/story_time.v1.json#" + transition.ID, Hash: scriptcontent.StoryTimeSourceHash()}},
				SourceText:    fmt.Sprintf("title: Start\n---\n<<if %s>>\n<<pass_trigger>>\n<<endif>>\n-> %s\n    <<advance_story_time \"%s\">>\n    <<complete>>\n-> Keep exploring\n    <<complete>>\n===\n", gate, transition.Label, transition.ID),
				Triggers:      []scriptcontent.Trigger{{NodeID: "Start", Kind: "activity", Activity: transition.ID, Priority: 100}},
				TestFixtures:  []store.OfficialScriptTestFixture{{Name: "Personal waiting", StartNode: "Start", Fixture: mustPreviewFixture(scriptevent.PreviewFixture{PlayMode: store.StoryMode, OpeningCompleted: true, GameHour: &hour, GameDate: &date})}},
			}
		}})
	}
}
