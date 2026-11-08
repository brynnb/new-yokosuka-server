package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/dialoguestate"
)

const StoryMode = "story"
const FreeRoamMode = "free_roam"

var ErrModeBusy = errors.New("finish the current story interaction first")

// The opening caption begins at 08:50; its final OP00 callback advances to 08:55.
var StoryStartTime = time.Date(1986, time.December, 3, 8, 50, 0, 0, time.UTC)

// OP00 MAPINFO callback 0x20350: clock write 0x2051e, bank-2 flag 961
// at 0x20536, then JOMO entry 1 at 0x2054e. See op00-opening-owner-ir.json.
var StoryOpeningCompletedTime = time.Date(1986, time.December, 3, 8, 55, 0, 0, time.UTC)

func initialDialogueSnapshot(mode string) dialoguestate.Snapshot {
	if mode == StoryMode {
		return dialoguestate.NewStory()
	}
	return dialoguestate.Default()
}

func InitialLocation(mode string) Location {
	if mode == StoryMode {
		return Location{WorldID: "interior", X: -17.600000381469727, Z: 4.099999904632568,
			Yaw: math.Atan2(-16.752+17.600000381469727, 1.833-4.099999904632568)}
	}
	// Canonical Dobuita menu spawn: play/config/locations.js and worlds.js.
	return Location{WorldID: "dobuita", X: 67.79, Z: 61.92, Yaw: math.Pi}
}

func (c Character) EffectiveAvatar() string {
	if c.PlayMode == StoryMode {
		return "ryo"
	}
	return c.AvatarKey
}

// ChangePlayMode swaps the complete personal context under the character lock.
// Revisions never go backwards: late dialogue saves and location flushes cannot
// write the previous context over the new one. An exact retry is idempotent.
func (s *Store) ChangePlayMode(ctx context.Context, accountID, characterID int64, mode string, expected int64) (Character, error) {
	if mode != StoryMode && mode != FreeRoamMode {
		return Character{}, errors.New("invalid play mode")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Character{}, err
	}
	defer tx.Rollback()
	current, err := scanCharacter(tx.QueryRowContext(ctx, "SELECT "+characterColumns+
		" FROM characters WHERE id=$1 AND account_id=$2 AND deleted_at IS NULL FOR UPDATE", characterID, accountID))
	if errors.Is(err, sql.ErrNoRows) {
		return Character{}, ErrNotFound
	}
	if err != nil {
		return Character{}, err
	}
	if current.PlayMode == mode && (current.ModeRevision == expected || current.ModeRevision == expected+1) {
		return current, tx.Commit()
	}
	if current.ModeRevision != expected {
		return Character{}, ErrRevisionConflict
	}
	if err := expireAbandonedScriptEvent(ctx, tx, characterID); err != nil {
		return Character{}, err
	}
	// Script settlements lock this same state row. Never switch a live lease
	// or restore old revision numbers underneath a pending settlement.
	if _, err = tx.ExecContext(ctx, "INSERT INTO character_script_state(character_id) VALUES ($1) ON CONFLICT DO NOTHING", characterID); err != nil {
		return Character{}, err
	}
	var scriptRevision int64
	if err = tx.QueryRowContext(ctx, "SELECT revision FROM character_script_state WHERE character_id=$1 FOR UPDATE", characterID).Scan(&scriptRevision); err != nil {
		return Character{}, err
	}
	var busy bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM script_event_runs WHERE character_id=$1 AND status='active' AND lease_expires_at>now())", characterID).Scan(&busy); err != nil {
		return Character{}, err
	}
	if busy {
		return Character{}, ErrModeBusy
	}
	currentBase, err := json.Marshal(initialDialogueSnapshot(current.PlayMode))
	if err != nil {
		return Character{}, err
	}
	targetBase, err := json.Marshal(initialDialogueSnapshot(mode))
	if err != nil {
		return Character{}, err
	}
	if _, err = tx.ExecContext(ctx, `
		INSERT INTO character_play_contexts(character_id,mode,world_id,x,y,z,yaw,opening_completed,story_time_ms,dialogue,flags,progress)
		SELECT id,play_mode,world_id,x,y,z,yaw,opening_completed,story_time_ms,
			COALESCE((SELECT snapshot FROM character_dialogue_state WHERE character_id=id),$2::jsonb),
			COALESCE((SELECT jsonb_object_agg(key,value) FROM character_story_flags WHERE character_id=id),'{}'),
			COALESCE((SELECT jsonb_object_agg(key,value) FROM character_story_progress WHERE character_id=id),'{}')
		FROM characters WHERE id=$1
		ON CONFLICT(character_id,mode) DO UPDATE SET
			world_id=excluded.world_id,x=excluded.x,y=excluded.y,z=excluded.z,yaw=excluded.yaw,
			opening_completed=excluded.opening_completed,story_time_ms=excluded.story_time_ms,
			dialogue=excluded.dialogue,flags=excluded.flags,progress=excluded.progress`, characterID, currentBase); err != nil {
		return Character{}, err
	}
	start := InitialLocation(mode)
	// Free roam entered from an existing character needs no second welcome.
	if _, err = tx.ExecContext(ctx, `
		INSERT INTO character_play_contexts(character_id,mode,world_id,x,y,z,yaw,opening_completed,story_time_ms,dialogue)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) ON CONFLICT DO NOTHING`,
		characterID, mode, start.WorldID, start.X, start.Y, start.Z, start.Yaw, mode == FreeRoamMode, StoryStartTime.UnixMilli(), targetBase); err != nil {
		return Character{}, err
	}
	if _, err = tx.ExecContext(ctx, `
		INSERT INTO character_dialogue_state(character_id,revision,snapshot)
		SELECT $1,COALESCE((SELECT revision FROM character_dialogue_state WHERE character_id=$1),0)+1,
			jsonb_set(dialogue,'{revision}',to_jsonb(COALESCE((SELECT revision FROM character_dialogue_state WHERE character_id=$1),0)+1))
		FROM character_play_contexts WHERE character_id=$1 AND mode=$2
		ON CONFLICT(character_id) DO UPDATE SET revision=excluded.revision,snapshot=excluded.snapshot,updated_at=now()`, characterID, mode); err != nil {
		return Character{}, err
	}
	for _, table := range []struct{ name, field, cast string }{
		{"character_story_flags", "flags", "boolean"}, {"character_story_progress", "progress", "double precision"},
	} {
		if _, err = tx.ExecContext(ctx, "DELETE FROM "+table.name+" WHERE character_id=$1", characterID); err != nil {
			return Character{}, err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO "+table.name+"(character_id,key,value) SELECT $1,key,value::"+table.cast+
			" FROM character_play_contexts,jsonb_each_text("+table.field+") WHERE character_id=$1 AND mode=$2", characterID, mode); err != nil {
			return Character{}, err
		}
	}
	if _, err = tx.ExecContext(ctx, "UPDATE character_script_state SET revision=revision+1,updated_at=now() WHERE character_id=$1", characterID); err != nil {
		return Character{}, err
	}
	if _, err = tx.ExecContext(ctx, `
		UPDATE characters c SET play_mode=$2,mode_revision=mode_revision+1,
			world_id=p.world_id,x=p.x,y=p.y,z=p.z,yaw=p.yaw,opening_completed=p.opening_completed,
			story_time_ms=p.story_time_ms,location_updated_at=now(),updated_at=now()
		FROM character_play_contexts p WHERE c.id=$1 AND p.character_id=c.id AND p.mode=$2`, characterID, mode); err != nil {
		return Character{}, err
	}
	next, err := scanCharacter(tx.QueryRowContext(ctx, "SELECT "+characterColumns+" FROM characters WHERE id=$1", characterID))
	if err != nil {
		return Character{}, err
	}
	return next, tx.Commit()
}

func (s *Store) CompleteOpening(ctx context.Context, accountID, characterID, revision int64) (Character, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Character{}, err
	}
	defer tx.Rollback()
	character, err := scanCharacter(tx.QueryRowContext(ctx, "SELECT "+characterColumns+
		" FROM characters WHERE id=$1 AND account_id=$2 AND deleted_at IS NULL FOR UPDATE", characterID, accountID))
	if errors.Is(err, sql.ErrNoRows) {
		return Character{}, ErrNotFound
	}
	if err != nil {
		return Character{}, err
	}
	if character.ModeRevision != revision {
		return Character{}, ErrRevisionConflict
	}
	// A lost acknowledgement must not replay the clock or arrival after gameplay.
	if character.OpeningCompleted {
		return character, tx.Commit()
	}
	if err := expireAbandonedScriptEvent(ctx, tx, characterID); err != nil {
		return Character{}, err
	}
	var busy bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM script_event_runs WHERE character_id=$1 AND status='active' AND lease_expires_at>now())", characterID).Scan(&busy); err != nil {
		return Character{}, err
	}
	if busy {
		return Character{}, ErrModeBusy
	}
	if character.PlayMode == StoryMode {
		snapshot, err := loadDialogueStateTx(ctx, tx, characterID, StoryMode)
		if err != nil {
			return Character{}, err
		}
		address, err := dialoguestate.ParseValueAddress("2:961")
		if err != nil {
			return Character{}, err
		}
		if err = address.Write(&snapshot, 1); err != nil {
			return Character{}, err
		}
		if err = saveScriptDialogueState(ctx, tx, characterID, snapshot); err != nil {
			return Character{}, err
		}
		start := InitialLocation(StoryMode)
		if _, err = tx.ExecContext(ctx, `UPDATE characters SET story_time_ms=$2,
			world_id=$3,x=$4,y=$5,z=$6,yaw=$7,location_updated_at=now() WHERE id=$1`,
			characterID, StoryOpeningCompletedTime.UnixMilli(), start.WorldID, start.X, start.Y, start.Z, start.Yaw); err != nil {
			return Character{}, err
		}
	}
	character, err = scanCharacter(tx.QueryRowContext(ctx, `
		UPDATE characters SET opening_completed=true,updated_at=now() WHERE id=$1
		RETURNING `+characterColumns, characterID))
	if err != nil {
		return Character{}, err
	}
	return character, tx.Commit()
}
