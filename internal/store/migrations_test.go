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
	if len(migrations) != 6 || migrations[0] != "001_baseline.sql" || migrations[1] != "002_chat_moderation.sql" || migrations[2] != "003_arcade_leaderboards.sql" || migrations[3] != "004_capsule_collection.sql" || migrations[4] != "005_capsule_native_pools.sql" || migrations[5] != "006_personal_play_modes.sql" {
		t.Fatalf("migration set = %v, want baseline, moderation, leaderboards and capsule collection", migrations)
	}
}
