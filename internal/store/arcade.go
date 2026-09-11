package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

type ArcadeHighScore struct {
	MachineID  string    `json:"machineId"`
	Score      float64   `json:"score"`
	AchievedAt time.Time `json:"achievedAt"`
}

type ArcadeScoreSubmission struct {
	ArcadeHighScore
	NewHighScore bool `json:"newHighScore"`
}

const ArcadeLeaderboardLimit = 30

type ArcadeLeaderboardEntry struct {
	CharacterID int64     `json:"characterId"`
	PlayerName  string    `json:"playerName"`
	Score       float64   `json:"score"`
	AchievedAt  time.Time `json:"achievedAt"`
}

func (s *Store) ArcadeLeaderboard(ctx context.Context, machineID string) ([]ArcadeLeaderboardEntry, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT b.character_id, c.name, b.score, b.achieved_at
		FROM arcade_personal_bests b JOIN characters c ON c.id = b.character_id
		WHERE b.machine_id = $1 AND c.deleted_at IS NULL
		ORDER BY b.score DESC, b.achieved_at ASC, b.character_id ASC
		LIMIT $2`, machineID, ArcadeLeaderboardLimit)
	if err != nil {
		return nil, fmt.Errorf("list arcade leaderboard: %w", err)
	}
	defer rows.Close()
	entries := make([]ArcadeLeaderboardEntry, 0, ArcadeLeaderboardLimit)
	for rows.Next() {
		var entry ArcadeLeaderboardEntry
		if err := rows.Scan(&entry.CharacterID, &entry.PlayerName, &entry.Score, &entry.AchievedAt); err != nil {
			return nil, fmt.Errorf("scan arcade leaderboard: %w", err)
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}

func (s *Store) ArcadeHighScores(
	ctx context.Context,
) ([]ArcadeHighScore, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT machine_id, score, achieved_at
		FROM arcade_high_scores
		ORDER BY machine_id`)
	if err != nil {
		return nil, fmt.Errorf("list arcade high scores: %w", err)
	}
	defer rows.Close()
	scores := make([]ArcadeHighScore, 0, 4)
	for rows.Next() {
		var score ArcadeHighScore
		if err := rows.Scan(
			&score.MachineID,
			&score.Score,
			&score.AchievedAt,
		); err != nil {
			return nil, fmt.Errorf("scan arcade high score: %w", err)
		}
		scores = append(scores, score)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate arcade high scores: %w", err)
	}
	return scores, nil
}

func (s *Store) SubmitArcadeScore(
	ctx context.Context,
	accountID int64,
	characterID int64,
	machineID string,
	score float64,
) (ArcadeScoreSubmission, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ArcadeScoreSubmission{}, fmt.Errorf("begin arcade score: %w", err)
	}
	defer tx.Rollback()
	var result ArcadeScoreSubmission
	err = tx.QueryRowContext(ctx, `
		SELECT machine_id, score, achieved_at
		FROM arcade_high_scores
		WHERE machine_id = $1
		FOR UPDATE`,
		machineID,
	).Scan(
		&result.MachineID,
		&result.Score,
		&result.AchievedAt,
	)
	if err == sql.ErrNoRows {
		return ArcadeScoreSubmission{}, ErrNotFound
	}
	if err != nil {
		return ArcadeScoreSubmission{}, fmt.Errorf("lock arcade score: %w", err)
	}
	if score > result.Score {
		err = tx.QueryRowContext(ctx, `
			UPDATE arcade_high_scores
			SET score = $2,
			    account_id = $3,
			    character_id = $4,
			    achieved_at = now()
			WHERE machine_id = $1
			RETURNING score, achieved_at`,
			machineID,
			score,
			accountID,
			characterID,
		).Scan(&result.Score, &result.AchievedAt)
		if err != nil {
			return ArcadeScoreSubmission{}, fmt.Errorf("update arcade score: %w", err)
		}
		result.NewHighScore = true
	}
	// A tie or worse replay must not replace the best score's original date.
	_, err = tx.ExecContext(ctx, `
		INSERT INTO arcade_personal_bests(machine_id, character_id, score)
		VALUES ($1, $2, $3)
		ON CONFLICT (machine_id, character_id) DO UPDATE
		SET score = EXCLUDED.score, achieved_at = EXCLUDED.achieved_at
		WHERE EXCLUDED.score > arcade_personal_bests.score`, machineID, characterID, score)
	if err != nil {
		return ArcadeScoreSubmission{}, fmt.Errorf("save arcade personal best: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return ArcadeScoreSubmission{}, fmt.Errorf("commit arcade score: %w", err)
	}
	return result, nil
}
