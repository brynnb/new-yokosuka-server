package store

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"
)

// Run against a disposable database, as with the other PostgreSQL integration tests.
func TestPostgresArcadeLeaderboard(t *testing.T) {
	url := os.Getenv("NEW_YOKOSUKA_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("NEW_YOKOSUKA_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	s, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	initial, err := s.ArcadeLeaderboard(ctx, "qte-0")
	if err != nil {
		t.Fatal(err)
	}
	if len(initial) != 0 {
		t.Fatal("arcade test requires a disposable database with no qte-0 personal bests")
	}
	account, err := s.GetOrCreateGuest(ctx, HashToken(fmt.Sprintf("arcade-test-%d", time.Now().UnixNano())))
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Exec(`DELETE FROM accounts WHERE id = $1`, account.ID)
	var ids []int64
	var accountIDs []int64
	for i := 0; i < 35; i++ {
		owner := account
		if i > 0 {
			owner, err = s.GetOrCreateGuest(ctx, HashToken(fmt.Sprintf("arcade-test-%d-%d", account.ID, i)))
			if err != nil {
				t.Fatal(err)
			}
			defer s.db.Exec(`DELETE FROM accounts WHERE id = $1`, owner.ID)
		}
		accountIDs = append(accountIDs, owner.ID)
		character, err := s.CreateCharacter(ctx, owner.ID, fmt.Sprintf("ArcadeTest%d-%d", account.ID, i), "ryo", "exterior", 0, 0, 0, 0, 100)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, character.ID)
		if _, err := s.SubmitArcadeScore(ctx, owner.ID, character.ID, "qte-0", float64(200+i)); err != nil {
			t.Fatal(err)
		}
	}
	board, err := s.ArcadeLeaderboard(ctx, "qte-0")
	if err != nil {
		t.Fatal(err)
	}
	if len(board) != 30 || board[0].CharacterID != ids[34] || board[29].Score != 205 {
		t.Fatalf("ranking: %#v", board)
	}
	firstDate := board[0].AchievedAt
	for _, score := range []float64{234, 0, 100} {
		if _, err := s.SubmitArcadeScore(ctx, accountIDs[34], ids[34], "qte-0", score); err != nil {
			t.Fatal(err)
		}
	}
	board, err = s.ArcadeLeaderboard(ctx, "qte-0")
	if err != nil || board[0].Score != 234 || !board[0].AchievedAt.Equal(firstDate) {
		t.Fatalf("worse/tied replay overwrote best: %#v, %v", board, err)
	}
	if _, err := s.SubmitArcadeScore(ctx, account.ID, ids[0], "qte-0", 500); err != nil {
		t.Fatal(err)
	}
	board, err = s.ArcadeLeaderboard(ctx, "qte-0")
	if err != nil || board[0].CharacterID != ids[0] || board[0].Score != 500 || !board[0].AchievedAt.After(firstDate) {
		t.Fatalf("improved ranking/date: %#v, %v", board, err)
	}
	// Equal scores use first achievement, then character ID for stable ranks.
	if _, err := s.db.Exec(`UPDATE arcade_personal_bests SET score = 500, achieved_at = $1 WHERE machine_id = 'qte-0' AND character_id IN ($2,$3)`, firstDate, ids[1], ids[2]); err != nil {
		t.Fatal(err)
	}
	board, err = s.ArcadeLeaderboard(ctx, "qte-0")
	if err != nil || board[0].CharacterID != ids[1] || board[1].CharacterID != ids[2] {
		t.Fatalf("tied ranking: %#v, %v", board, err)
	}
	if _, err := s.db.Exec(`UPDATE characters SET deleted_at = now() WHERE id = $1`, ids[1]); err != nil {
		t.Fatal(err)
	}
	board, err = s.ArcadeLeaderboard(ctx, "qte-0")
	if err != nil || board[0].CharacterID != ids[2] {
		t.Fatalf("deleted character ranked: %#v, %v", board, err)
	}
	if _, err := s.SubmitArcadeScore(ctx, account.ID, ids[0], "darts-1", 12.3456); err != nil {
		t.Fatal(err)
	}
	board, err = s.ArcadeLeaderboard(ctx, "darts-1")
	if err != nil || len(board) != 1 || board[0].Score != 12.3456 {
		t.Fatalf("separate decimal board: %#v, %v", board, err)
	}
	// Recreate the new table inside a rollback-only transaction to verify an
	// upgrade imports the old record and its timestamp, not a fabricated history.
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	// Establish an actual pre-upgrade record inside the rollback-only fixture.
	// A reused disposable database can retain a higher cabinet record whose
	// character was deleted. Submitting our lower personal bests then does not
	// give the legacy table a surviving owner for the migration to import.
	legacyDate := time.Date(2001, time.September, 6, 12, 34, 56, 0, time.UTC)
	if _, err := tx.Exec(`UPDATE arcade_high_scores SET score=543, account_id=$1,
		character_id=$2, achieved_at=$3 WHERE machine_id='qte-0'`, account.ID, ids[0], legacyDate); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`DROP TABLE arcade_personal_bests`); err != nil {
		t.Fatal(err)
	}
	migration, err := migrationFiles.ReadFile("migrations/003_arcade_leaderboards.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(string(migration)); err != nil {
		t.Fatal(err)
	}
	var imported int
	if err := tx.QueryRow(`SELECT count(*) FROM arcade_personal_bests b JOIN arcade_high_scores h USING (machine_id, character_id, score, achieved_at)
		WHERE b.machine_id='qte-0' AND b.character_id=$1 AND b.score=543 AND b.achieved_at=$2`, ids[0], legacyDate).Scan(&imported); err != nil {
		t.Fatal(err)
	}
	if imported != 1 {
		t.Fatal("existing records and dates were not imported")
	}
}
