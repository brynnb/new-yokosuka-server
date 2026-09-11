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
	if len(migrations) != 3 || migrations[0] != "001_baseline.sql" || migrations[1] != "002_chat_moderation.sql" || migrations[2] != "003_arcade_leaderboards.sql" {
		t.Fatalf("migration set = %v, want baseline, chat moderation and arcade leaderboards", migrations)
	}
}
