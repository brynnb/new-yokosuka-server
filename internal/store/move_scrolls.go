package store

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
)

// Generated from the client's authoritative learning catalog, not client input.
//
//go:embed move_scrolls.json
var moveScrollJSON []byte

type MoveScroll struct {
	ItemKey      string `json:"itemKey"`
	MoveID       string `json:"moveId"`
	Flag         string `json:"flag"`
	RequiredFlag string `json:"requiredFlag,omitempty"`
}

var moveScrolls = func() map[string]MoveScroll {
	var records []MoveScroll
	if err := json.Unmarshal(moveScrollJSON, &records); err != nil {
		panic(err)
	}
	result := make(map[string]MoveScroll, len(records))
	for _, record := range records {
		if record.ItemKey == "" || record.MoveID == "" || record.Flag == "" || result[record.ItemKey].ItemKey != "" {
			panic("invalid move scroll catalog")
		}
		result[record.ItemKey] = record
	}
	return result
}()

func IsMoveScroll(key string) bool { _, ok := moveScrolls[key]; return ok }

var ErrScrollTranslation = errors.New("ask Master Chen to translate this scroll first")

// ReadMoveScroll preserves the item and learns exactly its catalogued move.
// The character lock and mode fence also protect against concurrent mode swaps,
// duplicate requests and active Yarn transactions. No combat is simulated here.
func (s *Store) ReadMoveScroll(ctx context.Context, accountID, characterID, modeRevision int64, itemKey string) error {
	scroll, ok := moveScrolls[itemKey]
	if !ok {
		return ErrNotFound
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var mode string
	var revision int64
	var opening bool
	err = tx.QueryRowContext(ctx, `SELECT play_mode,mode_revision,opening_completed FROM characters
		WHERE id=$1 AND account_id=$2 AND deleted_at IS NULL FOR UPDATE`, characterID, accountID).Scan(&mode, &revision, &opening)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if revision != modeRevision {
		return ErrRevisionConflict
	}
	if mode != StoryMode || !opening {
		return ErrForbidden
	}
	if err := expireAbandonedScriptEvent(ctx, tx, characterID); err != nil {
		return err
	}
	var busy, owned, learned, translated bool
	err = tx.QueryRowContext(ctx, `SELECT
		EXISTS(SELECT 1 FROM script_event_runs WHERE character_id=$1 AND status='active' AND lease_expires_at>now()),
		EXISTS(SELECT 1 FROM character_inventory WHERE character_id=$1 AND item_key=$2 AND quantity>0),
		EXISTS(SELECT 1 FROM character_story_flags WHERE character_id=$1 AND key=$3 AND value),
		EXISTS(SELECT 1 FROM character_story_flags WHERE character_id=$1 AND key=$4 AND value)`,
		characterID, itemKey, scroll.Flag, scroll.RequiredFlag).Scan(&busy, &owned, &learned, &translated)
	if err != nil {
		return err
	}
	if busy {
		return ErrScriptEventActive
	}
	if !owned {
		return ErrInsufficient
	}
	if scroll.RequiredFlag != "" && !translated {
		return ErrScrollTranslation
	}
	if learned {
		return tx.Commit()
	} // Safe retry after a lost response.
	if _, err = tx.ExecContext(ctx, `INSERT INTO character_story_flags(character_id,key,value) VALUES($1,$2,true)
		ON CONFLICT(character_id,key) DO UPDATE SET value=true`, characterID, scroll.Flag); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO character_script_state(character_id,revision) VALUES($1,1)
		ON CONFLICT(character_id) DO UPDATE SET revision=character_script_state.revision+1,updated_at=now()`, characterID); err != nil {
		return err
	}
	return tx.Commit()
}
