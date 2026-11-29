package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"os"
	"testing"
	"time"
)

func TestPostgresCutsceneReviewFeedback(t *testing.T) {
	url := os.Getenv("NEW_YOKOSUKA_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("NEW_YOKOSUKA_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	database, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	const sceneID, comment = "review:s1.tatq.first-visit", "The artist clips through the counter.\n日本語"
	const reviewer, ip = "12345678-1234-4abc-8def-123456789abc", "2001:db8::1"
	hash := sha256.Sum256([]byte("test deletion key"))
	wrongHash := sha256.Sum256([]byte("wrong deletion key"))
	id, err := database.SaveCutsceneReviewFeedback(ctx, sceneID, 10001, comment, hash[:], reviewer, ip)
	if err != nil || id <= 0 {
		t.Fatalf("save feedback: id = %d, err = %v", id, err)
	}
	defer database.db.ExecContext(ctx, "DELETE FROM cutscene_review_feedback WHERE id = $1", id)

	var scene, storedComment, storedReviewer, storedIP string
	var position int
	err = database.db.QueryRowContext(ctx, `
		SELECT scene_id, position_ms, comment, reviewer_id::text, host(client_ip)
		FROM cutscene_review_feedback
		WHERE id = $1
	`, id).Scan(&scene, &position, &storedComment, &storedReviewer, &storedIP)
	if err != nil || scene != sceneID || position != 10001 || storedComment != comment || storedReviewer != reviewer || storedIP != ip {
		t.Fatalf("saved row = %q at %d: %q, reviewer %q, IP %q (%v)", scene, position, storedComment, storedReviewer, storedIP, err)
	}
	if _, err := database.SaveCutsceneReviewFeedback(ctx, sceneID, -1, comment, hash[:], "", ""); err == nil {
		t.Fatal("database accepted a negative timestamp")
	}
	if found, err := database.SoftDeleteCutsceneReviewFeedback(ctx, id, wrongHash[:]); err != nil || found {
		t.Fatalf("wrong token: found = %v, err = %v", found, err)
	}
	var before sql.NullTime
	if err := database.db.QueryRowContext(ctx, "SELECT deleted_at FROM cutscene_review_feedback WHERE id = $1", id).Scan(&before); err != nil || before.Valid {
		t.Fatalf("active record: deleted_at=%v, err=%v", before, err)
	}
	var original time.Time
	for i := 0; i < 2; i++ {
		if found, err := database.SoftDeleteCutsceneReviewFeedback(ctx, id, hash[:]); err != nil || !found {
			t.Fatalf("delete attempt %d: found = %v, err = %v", i, found, err)
		}
		var deletedAt time.Time
		err := database.db.QueryRowContext(ctx, "SELECT comment, deleted_at FROM cutscene_review_feedback WHERE id = $1", id).Scan(&storedComment, &deletedAt)
		if err != nil || storedComment != comment || deletedAt.IsZero() || i == 1 && !original.Equal(deletedAt) {
			t.Fatalf("retained comment or deletion timestamp incorrect: %v", err)
		}
		original = deletedAt
	}
}
