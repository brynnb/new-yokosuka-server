package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/game"
)

const characterColumns = `
	id, account_id, name, avatar_key, world_id, x, y, z, yaw,
	experience, current_hp, max_hp, yen, hkd, last_login_at, time_played_seconds,
	location_updated_at, created_at, play_mode, mode_revision, opening_completed, story_time_ms,
	COALESCE((SELECT revision FROM character_script_state WHERE character_id=characters.id),0)
`

func scanCharacter(scanner interface{ Scan(...any) error }) (Character, error) {
	var character Character
	var lastLogin, locationUpdated sql.NullTime
	err := scanner.Scan(
		&character.ID,
		&character.AccountID,
		&character.Name,
		&character.AvatarKey,
		&character.WorldID,
		&character.X,
		&character.Y,
		&character.Z,
		&character.Yaw,
		&character.Experience,
		&character.CurrentHP,
		&character.MaxHP,
		&character.Yen,
		&character.HKD,
		&lastLogin,
		&character.TimePlayedSeconds,
		&locationUpdated,
		&character.CreatedAt,
		&character.PlayMode,
		&character.ModeRevision,
		&character.OpeningCompleted,
		&character.StoryTimeMs,
		&character.ScriptStateRevision,
	)
	if lastLogin.Valid {
		character.LastLoginAt = &lastLogin.Time
	}
	if locationUpdated.Valid {
		character.LocationUpdatedAt = &locationUpdated.Time
	}
	return character, err
}

func (s *Store) ListCharacters(ctx context.Context, accountID int64) ([]Character, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+characterColumns+`
		FROM characters
		WHERE account_id = $1 AND deleted_at IS NULL
		ORDER BY last_login_at DESC NULLS LAST, created_at ASC`,
		accountID,
	)
	if err != nil {
		return nil, fmt.Errorf("list characters: %w", err)
	}
	defer rows.Close()
	characters := make([]Character, 0)
	for rows.Next() {
		character, err := scanCharacter(rows)
		if err != nil {
			return nil, fmt.Errorf("scan character: %w", err)
		}
		characters = append(characters, character)
	}
	return characters, rows.Err()
}

func (s *Store) CharacterForAccount(
	ctx context.Context,
	accountID,
	characterID int64,
) (Character, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return Character{}, fmt.Errorf("begin character snapshot: %w", err)
	}
	defer tx.Rollback()
	character, err := characterForAccountWithQuerier(ctx, tx, accountID, characterID)
	if err != nil {
		return Character{}, err
	}
	if err = tx.Commit(); err != nil {
		return Character{}, fmt.Errorf("commit character snapshot: %w", err)
	}
	return character, nil
}

type characterQuerier interface {
	inventoryQuerier
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// The character header/revision and flags must use the caller's same snapshot.
// Otherwise an event can commit between queries and pair an old arrival or
// balance with new completion flags, including in a reconnect welcome.
func characterForAccountWithQuerier(ctx context.Context, querier characterQuerier, accountID, characterID int64) (Character, error) {
	character, err := scanCharacter(querier.QueryRowContext(ctx, `
		SELECT `+characterColumns+`
		FROM characters
		WHERE id = $1 AND account_id = $2 AND deleted_at IS NULL`,
		characterID,
		accountID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return Character{}, ErrNotFound
	}
	if err != nil {
		return Character{}, fmt.Errorf("load character: %w", err)
	}
	rows, err := querier.QueryContext(ctx, "SELECT key,value FROM character_story_flags WHERE character_id=$1", characterID)
	if err != nil {
		return Character{}, err
	}
	defer rows.Close()
	character.StoryFlags = make(map[string]bool)
	for rows.Next() {
		var key string
		var value bool
		if err := rows.Scan(&key, &value); err != nil {
			return Character{}, err
		}
		character.StoryFlags[key] = value
	}
	if err := rows.Err(); err != nil {
		return Character{}, err
	}
	if err := rows.Close(); err != nil {
		return Character{}, err
	}
	if err := querier.QueryRowContext(ctx, `
		SELECT COALESCE((SELECT value FROM character_story_progress
		WHERE character_id = $1 AND key = 'story.s1.allowance.last-paid-day'), 0)`,
		characterID,
	).Scan(&character.AllowanceLastPaidDay); err != nil {
		return Character{}, fmt.Errorf("load character allowance receipt: %w", err)
	}
	kittenState, err := loadKittenStateWithQuerier(ctx, querier, characterID, character.StoryFlags, character.StoryTimeMs)
	if err != nil {
		return Character{}, fmt.Errorf("load character kitten state: %w", err)
	}
	character.Kitten = &kittenState
	return character, nil
}

func (s *Store) CreateCharacter(
	ctx context.Context,
	accountID int64,
	name,
	avatarKey,
	worldID string,
	x,
	y,
	z,
	yaw float64,
	initialHP int,
) (Character, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return Character{}, fmt.Errorf("begin character create: %w", err)
	}
	defer tx.Rollback()
	// Serialize slot reservations per account. The count must run in a separate
	// statement so it sees any character committed by the previous lock holder.
	if _, err := tx.ExecContext(ctx, "SELECT id FROM accounts WHERE id=$1 FOR NO KEY UPDATE", accountID); err != nil {
		return Character{}, fmt.Errorf("lock account for character create: %w", err)
	}
	var count int
	if err := tx.QueryRowContext(ctx, `
		SELECT count(*) FROM characters
		WHERE account_id = $1 AND deleted_at IS NULL`,
		accountID,
	).Scan(&count); err != nil {
		return Character{}, fmt.Errorf("count characters: %w", err)
	}
	if count >= MaxCharactersPerAccount {
		return Character{}, ErrCharacterLimit
	}
	character, err := scanCharacter(tx.QueryRowContext(ctx, `
		INSERT INTO characters
			(account_id, name, avatar_key, world_id, x, y, z, yaw, current_hp, max_hp, yen, play_mode)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $9, $10,
			CASE WHEN $3 = 'ryo' THEN 'story' ELSE 'free_roam' END)
		RETURNING `+characterColumns,
		accountID,
		name,
		avatarKey,
		worldID,
		x,
		y,
		z,
		yaw,
		initialHP,
		game.StartingYen,
	))
	if isUniqueViolation(err) {
		return Character{}, ErrNameTaken
	}
	if err != nil {
		return Character{}, fmt.Errorf("insert character: %w", err)
	}
	if err := tx.Commit(); err != nil {
		if isUniqueViolation(err) {
			return Character{}, ErrNameTaken
		}
		return Character{}, fmt.Errorf("commit character create: %w", err)
	}
	return character, nil
}

func (s *Store) SoftDeleteCharacter(
	ctx context.Context,
	accountID,
	characterID int64,
) error {
	result, err := s.db.ExecContext(ctx, `
		UPDATE characters
		SET deleted_at = now(), updated_at = now()
		WHERE id = $1 AND account_id = $2 AND deleted_at IS NULL`,
		characterID,
		accountID,
	)
	if err != nil {
		return fmt.Errorf("delete character: %w", err)
	}
	if count, _ := result.RowsAffected(); count == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) MarkCharacterLogin(ctx context.Context, characterID int64) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE characters
		SET last_login_at = now(), updated_at = now()
		WHERE id = $1 AND deleted_at IS NULL`,
		characterID,
	)
	return err
}

func (s *Store) SaveLocation(
	ctx context.Context,
	characterID int64,
	location Location,
	playTime time.Duration,
) error {
	// Lock before reading the script revision in a separate statement. An UPDATE
	// subquery could keep a pre-wait MVCC snapshot and overwrite a settled trip.
	var tx *sql.Tx
	var err error
	executor := interface {
		ExecContext(context.Context, string, ...any) (sql.Result, error)
	}(s.db)
	if location.ScriptStateRevision != nil {
		tx, err = s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		var id, revision int64
		if err = tx.QueryRowContext(ctx, `SELECT id FROM characters WHERE id=$1 AND mode_revision=$2 AND deleted_at IS NULL FOR UPDATE`, characterID, location.ModeRevision).Scan(&id); errors.Is(err, sql.ErrNoRows) {
			return nil
		} else if err != nil {
			return err
		}
		if err = tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT revision FROM character_script_state WHERE character_id=$1),0)`, characterID).Scan(&revision); err != nil {
			return err
		}
		if revision != *location.ScriptStateRevision {
			return nil
		}
		executor = tx
	}
	_, err = executor.ExecContext(ctx, `
		UPDATE characters
		SET world_id = $2, x = $3, y = $4, z = $5, yaw = $6,
		    time_played_seconds = time_played_seconds + $7,
		    location_updated_at = now(), updated_at = now(),
		    story_time_ms = CASE WHEN play_mode = 'story' AND $9::bigint > 0 THEN GREATEST(story_time_ms,$9::bigint) ELSE story_time_ms END
		WHERE id = $1 AND deleted_at IS NULL AND mode_revision = $8`,
		characterID,
		location.WorldID,
		location.X,
		location.Y,
		location.Z,
		location.Yaw,
		max(0, int64(playTime/time.Second)),
		location.ModeRevision,
		location.StoryTimeMs,
	)
	if err != nil {
		return fmt.Errorf("save location: %w", err)
	}
	if tx != nil {
		return tx.Commit()
	}
	// A disconnected, superseded mode may finish flushing after a switch.
	// Its epoch must never overwrite the restored context.
	return nil
}
