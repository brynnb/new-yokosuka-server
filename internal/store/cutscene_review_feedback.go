package store

import "context"

// SaveCutsceneReviewFeedback stores moderation metadata separately from game accounts.
func (s *Store) SaveCutsceneReviewFeedback(ctx context.Context, sceneID string, positionMS int, comment string, deleteTokenHash []byte, reviewerID, clientIP string) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO cutscene_review_feedback (scene_id, position_ms, comment, delete_token_hash, reviewer_id, client_ip)
		VALUES ($1, $2, $3, $4, NULLIF($5, '')::uuid, NULLIF($6, '')::inet)
		RETURNING id
	`, sceneID, positionMS, comment, deleteTokenHash, reviewerID, clientIP).Scan(&id)
	return id, err
}

func (s *Store) SoftDeleteCutsceneReviewFeedback(ctx context.Context, id int64, deleteTokenHash []byte) (bool, error) {
	// Keep the original deletion time on a retry after a lost response.
	result, err := s.db.ExecContext(ctx, `
		UPDATE cutscene_review_feedback
		SET deleted_at = COALESCE(deleted_at, now())
		WHERE id = $1 AND delete_token_hash = $2
	`, id, deleteTokenHash)
	if err != nil {
		return false, err
	}
	rows, err := result.RowsAffected()
	return rows == 1, err
}
