package store

import (
	"io/fs"
	"testing"
)

func TestMigrationSetStartsFromSingleBaseline(t *testing.T) {
	entries, err := fs.ReadDir(migrationFiles, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	var migrations []string
	for _, entry := range entries {
		if !entry.IsDir() {
			migrations = append(migrations, entry.Name())
		}
	}
	want := []string{"001_baseline.sql", "002_chat_moderation.sql", "003_arcade_leaderboards.sql", "004_capsule_collection.sql", "005_capsule_native_pools.sql", "006_personal_play_modes.sql", "007_script_native_state.sql", "008_story_items.sql", "009_story_mirror_items.sql", "010_story_dojo_items.sql", "011_story_basement_items.sql", "012_story_travel_flyers.sql", "013_story_introduction_letter.sql", "014_story_nozomi_amulet.sql"}
	want = append(want, "015_story_move_scrolls.sql", "016_script_event_owner.sql", "017_story_kitten_food.sql", "018_gui_zhang_scroll_translation.sql", "019_story_mysterious_scroll.sql")
	want = append(want, "020_story_kitten_groceries.sql", "021_cutscene_review_feedback.sql", "022_cutscene_review_feedback_deletion.sql", "023_cutscene_review_moderation.sql", "024_cassette_items.sql", "025_kitten_care_foods.sql", "026_story_hkd_currency.sql")
	if len(migrations) != len(want) {
		t.Fatalf("migration set = %v, want %v", migrations, want)
	}
	for index, name := range want {
		if migrations[index] != name {
			t.Fatalf("migration set = %v, want %v", migrations, want)
		}
	}
}
