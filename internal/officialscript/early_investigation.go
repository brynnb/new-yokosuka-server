package officialscript

import (
	_ "embed"
	"encoding/json"
	"strings"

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
			return result
		}
		catalog = append(catalog, catalogEntry{name: strings.TrimPrefix(build().Slug, "story-s1-"), build: build})
	}
}
