package officialscript

import (
	_ "embed"
	"encoding/json"
	"strings"

	"github.com/brynnb/new-yokosuka-server/internal/dialoguestate"
	"github.com/brynnb/new-yokosuka-server/internal/scriptevent"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

//go:embed early_investigation.generated.json
var earlyInvestigationJSON []byte

func init() {
	var definitions []json.RawMessage
	if err := json.Unmarshal(earlyInvestigationJSON, &definitions); err != nil {
		panic(err)
	}
	for _, encoded := range definitions {
		// Decode afresh for each caller: import/test callers may change trigger areas
		// and provenance locators without mutating later imports.
		build := func() store.OfficialYarnImport {
			var result store.OfficialYarnImport
			if err := json.Unmarshal(encoded, &result); err != nil {
				panic(err)
			}
			// Preview fixtures use the canonical fresh Story snapshot instead of
			// duplicating its binary layout in the client content generator.
			if strings.Contains(result.SourceText, "<<set_native_value ") {
				for i := range result.TestFixtures {
					var fixture scriptevent.PreviewFixture
					if err := json.Unmarshal(result.TestFixtures[i].Fixture, &fixture); err != nil {
						panic(err)
					}
					snapshot := dialoguestate.NewStory()
					fixture.NativeDialogue = &snapshot
					result.TestFixtures[i].Fixture = mustPreviewFixture(fixture)
				}
			}
			return result
		}
		catalog = append(catalog, catalogEntry{name: catalogNameForStorySlug(build().Slug), build: build})
	}
}

func catalogNameForStorySlug(slug string) string {
	if strings.HasPrefix(slug, "story-s1-") {
		return strings.TrimPrefix(slug, "story-s1-")
	}
	if strings.HasPrefix(slug, "story-s2-") {
		return strings.TrimPrefix(slug, "story-")
	}
	return slug
}
