package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/brynnb/new-yokosuka-server/internal/kitten"
)

var (
	ErrKittenAlreadyNamed = errors.New("kitten already named")
	ErrKittenAlreadyFed   = errors.New("kitten already fed today")
	ErrKittenAdopted      = errors.New("kitten has already been adopted")
)

type KittenCareOutcome struct {
	State     kitten.State
	Inventory []InventoryItem
}

func loadKittenStateWithQuerier(
	ctx context.Context,
	querier characterQuerier,
	characterID int64,
	flags map[string]bool,
	storyTimeMs int64,
) (kitten.State, error) {
	rows, err := querier.QueryContext(ctx, `
		SELECT key, value
		FROM character_story_progress
		WHERE character_id = $1
		  AND key IN ($2, $3, $4)`,
		characterID,
		kitten.ProgressCareFeedings,
		kitten.ProgressCarePoints,
		kitten.ProgressLastFedDay,
	)
	if err != nil {
		return kitten.State{}, fmt.Errorf("load kitten progress: %w", err)
	}
	defer rows.Close()
	progress := make(map[string]float64, 3)
	for rows.Next() {
		var key string
		var value float64
		if err := rows.Scan(&key, &value); err != nil {
			return kitten.State{}, err
		}
		progress[key] = value
	}
	if err := rows.Err(); err != nil {
		return kitten.State{}, err
	}
	return kitten.DeriveState(flags, progress, storyTimeMs), nil
}

func loadKittenSnapshotInTx(
	ctx context.Context,
	tx *sql.Tx,
	characterID int64,
) (kitten.State, int64, error) {
	var storyTimeMs int64
	if err := tx.QueryRowContext(ctx, `
		SELECT story_time_ms
		FROM characters
		WHERE id = $1 AND deleted_at IS NULL
		FOR UPDATE`,
		characterID,
	).Scan(&storyTimeMs); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return kitten.State{}, 0, ErrNotFound
		}
		return kitten.State{}, 0, err
	}
	flagRows, err := tx.QueryContext(ctx, `
		SELECT key, value
		FROM character_story_flags
		WHERE character_id = $1`,
		characterID,
	)
	if err != nil {
		return kitten.State{}, 0, err
	}
	flags := make(map[string]bool)
	for flagRows.Next() {
		var key string
		var value bool
		if err := flagRows.Scan(&key, &value); err != nil {
			flagRows.Close()
			return kitten.State{}, 0, err
		}
		flags[key] = value
	}
	if err := flagRows.Err(); err != nil {
		flagRows.Close()
		return kitten.State{}, 0, err
	}
	if err := flagRows.Close(); err != nil {
		return kitten.State{}, 0, err
	}
	state, err := loadKittenStateWithQuerier(ctx, tx, characterID, flags, storyTimeMs)
	return state, storyTimeMs, err
}

func bumpScriptStateRevisionInTx(ctx context.Context, tx *sql.Tx, characterID int64) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO character_script_state (character_id, revision)
		VALUES ($1, 1)
		ON CONFLICT (character_id) DO UPDATE
		SET revision = character_script_state.revision + 1`,
		characterID,
	)
	return err
}

func (s *Store) KittenCareStatus(ctx context.Context, characterID int64) (KittenCareOutcome, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return KittenCareOutcome{}, err
	}
	defer tx.Rollback()
	state, _, err := loadKittenSnapshotInTx(ctx, tx, characterID)
	if err != nil {
		return KittenCareOutcome{}, err
	}
	items, err := inventoryWithQuerier(ctx, tx, characterID)
	if err != nil {
		return KittenCareOutcome{}, err
	}
	if err := tx.Commit(); err != nil {
		return KittenCareOutcome{}, err
	}
	return KittenCareOutcome{State: state, Inventory: items}, nil
}

func (s *Store) NameKitten(ctx context.Context, characterID int64, choice kitten.NameChoice) (KittenCareOutcome, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return KittenCareOutcome{}, err
	}
	defer tx.Rollback()
	state, storyTimeMs, err := loadKittenSnapshotInTx(ctx, tx, characterID)
	if err != nil {
		return KittenCareOutcome{}, err
	}
	if state.Adopted {
		return KittenCareOutcome{}, ErrKittenAdopted
	}
	if state.Name != "" {
		return KittenCareOutcome{}, ErrKittenAlreadyNamed
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO character_story_flags (character_id, key, value)
		VALUES ($1, $2, true)
		ON CONFLICT (character_id, key) DO UPDATE SET value = true`,
		characterID, choice.FlagKey,
	); err != nil {
		return KittenCareOutcome{}, err
	}
	if choice.Accepted {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO character_story_flags (character_id, key, value)
			VALUES ($1, $2, true)
			ON CONFLICT (character_id, key) DO UPDATE SET value = true`,
			characterID, kitten.FlagNameCompleted,
		); err != nil {
			return KittenCareOutcome{}, err
		}
	}
	if err := bumpScriptStateRevisionInTx(ctx, tx, characterID); err != nil {
		return KittenCareOutcome{}, err
	}
	updated, _, err := loadKittenSnapshotInTx(ctx, tx, characterID)
	if err != nil {
		return KittenCareOutcome{}, err
	}
	updated.CurrentDay = kitten.GameDayFromStoryTimeMs(storyTimeMs)
	items, err := inventoryWithQuerier(ctx, tx, characterID)
	if err != nil {
		return KittenCareOutcome{}, err
	}
	if err := tx.Commit(); err != nil {
		return KittenCareOutcome{}, err
	}
	return KittenCareOutcome{State: updated, Inventory: items}, nil
}

func (s *Store) FeedKitten(ctx context.Context, characterID int64, food kitten.FoodItem) (KittenCareOutcome, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return KittenCareOutcome{}, err
	}
	defer tx.Rollback()
	state, _, err := loadKittenSnapshotInTx(ctx, tx, characterID)
	if err != nil {
		return KittenCareOutcome{}, err
	}
	if state.Adopted {
		return KittenCareOutcome{}, ErrKittenAdopted
	}
	if state.FedToday {
		return KittenCareOutcome{}, ErrKittenAlreadyFed
	}
	var currentQty int
	err = tx.QueryRowContext(ctx, `
		SELECT quantity FROM character_inventory
		WHERE character_id = $1 AND item_key = $2
		FOR UPDATE`,
		characterID, food.Key,
	).Scan(&currentQty)
	if errors.Is(err, sql.ErrNoRows) || currentQty < 1 {
		return KittenCareOutcome{}, ErrInsufficient
	}
	if err != nil {
		return KittenCareOutcome{}, err
	}
	remaining := currentQty - 1
	if remaining == 0 {
		_, err = tx.ExecContext(ctx, `
			DELETE FROM character_inventory
			WHERE character_id = $1 AND item_key = $2`,
			characterID, food.Key,
		)
	} else {
		_, err = tx.ExecContext(ctx, `
			UPDATE character_inventory
			SET quantity = $3, updated_at = now()
			WHERE character_id = $1 AND item_key = $2`,
			characterID, food.Key, remaining,
		)
	}
	if err != nil {
		return KittenCareOutcome{}, err
	}
	if err := recordEconomyEvent(ctx, tx, characterID, "", "item_consume", food.Key, -1, 0, "Fed Yamanose shrine kitten"); err != nil {
		return KittenCareOutcome{}, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO character_story_progress (character_id, key, value)
		VALUES ($1, $2, 1)
		ON CONFLICT (character_id, key) DO UPDATE
		SET value = character_story_progress.value + 1`,
		characterID, kitten.ProgressCareFeedings,
	); err != nil {
		return KittenCareOutcome{}, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO character_story_progress (character_id, key, value)
		VALUES ($1, $2, $3)
		ON CONFLICT (character_id, key) DO UPDATE
		SET value = character_story_progress.value + EXCLUDED.value`,
		characterID, kitten.ProgressCarePoints, float64(food.CarePoints),
	); err != nil {
		return KittenCareOutcome{}, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO character_story_progress (character_id, key, value)
		VALUES ($1, $2, $3)
		ON CONFLICT (character_id, key) DO UPDATE
		SET value = EXCLUDED.value`,
		characterID, kitten.ProgressLastFedDay, float64(state.CurrentDay),
	); err != nil {
		return KittenCareOutcome{}, err
	}
	if err := bumpScriptStateRevisionInTx(ctx, tx, characterID); err != nil {
		return KittenCareOutcome{}, err
	}
	updated, _, err := loadKittenSnapshotInTx(ctx, tx, characterID)
	if err != nil {
		return KittenCareOutcome{}, err
	}
	items, err := inventoryWithQuerier(ctx, tx, characterID)
	if err != nil {
		return KittenCareOutcome{}, err
	}
	if err := tx.Commit(); err != nil {
		return KittenCareOutcome{}, err
	}
	return KittenCareOutcome{State: updated, Inventory: items}, nil
}

func (s *Store) PetKitten(ctx context.Context, characterID int64) (KittenCareOutcome, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return KittenCareOutcome{}, err
	}
	defer tx.Rollback()
	state, _, err := loadKittenSnapshotInTx(ctx, tx, characterID)
	if err != nil {
		return KittenCareOutcome{}, err
	}
	if state.Adopted {
		return KittenCareOutcome{}, ErrKittenAdopted
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO character_story_progress (character_id, key, value)
		VALUES ($1, $2, 1)
		ON CONFLICT (character_id, key) DO UPDATE
		SET value = character_story_progress.value + 1`,
		characterID, kitten.ProgressCarePoints,
	); err != nil {
		return KittenCareOutcome{}, err
	}
	if err := bumpScriptStateRevisionInTx(ctx, tx, characterID); err != nil {
		return KittenCareOutcome{}, err
	}
	updated, _, err := loadKittenSnapshotInTx(ctx, tx, characterID)
	if err != nil {
		return KittenCareOutcome{}, err
	}
	items, err := inventoryWithQuerier(ctx, tx, characterID)
	if err != nil {
		return KittenCareOutcome{}, err
	}
	if err := tx.Commit(); err != nil {
		return KittenCareOutcome{}, err
	}
	return KittenCareOutcome{State: updated, Inventory: items}, nil
}
