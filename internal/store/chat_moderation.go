package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// ChatModeration persists account-level strikes across reconnects and restarts.
// Attempts while muted do not extend the mute. Only clear content rejections
// count, never ordinary profanity, rate limits or malformed input.
func (s *Store) ChatModeration(ctx context.Context, accountID int64, violation bool, now time.Time) (time.Time, error) {
	if accountID <= 0 {
		return time.Time{}, nil
	}
	var until time.Time
	if !violation {
		err := s.db.QueryRowContext(ctx, `SELECT muted_until FROM account_chat_moderation WHERE account_id=$1`, accountID).Scan(&until)
		if errors.Is(err, sql.ErrNoRows) {
			return time.Time{}, nil
		}
		return until, err
	}
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO account_chat_moderation(account_id, window_started_at, violation_count, muted_until)
		VALUES ($1, $2, 1, $2)
		ON CONFLICT(account_id) DO UPDATE SET
		window_started_at = CASE WHEN account_chat_moderation.muted_until > $2 THEN account_chat_moderation.window_started_at
		    WHEN account_chat_moderation.window_started_at <= $2 - interval '5 minutes' THEN $2 ELSE account_chat_moderation.window_started_at END,
		violation_count = CASE WHEN account_chat_moderation.muted_until > $2 THEN account_chat_moderation.violation_count
		    WHEN account_chat_moderation.window_started_at <= $2 - interval '5 minutes' THEN 1 ELSE account_chat_moderation.violation_count + 1 END,
		muted_until = CASE WHEN account_chat_moderation.muted_until > $2 THEN account_chat_moderation.muted_until
		    WHEN account_chat_moderation.window_started_at > $2 - interval '5 minutes' AND account_chat_moderation.violation_count >= 2 THEN $2 + interval '10 minutes' ELSE $2 END
		RETURNING muted_until`, accountID, now).Scan(&until)
	return until, err
}
