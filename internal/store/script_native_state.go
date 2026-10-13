package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"

	"github.com/brynnb/new-yokosuka-server/internal/dialoguestate"
)

func applyNativeScriptEffect(snapshot *dialoguestate.Snapshot, effect ScriptEffect) error {
	if snapshot == nil {
		return errors.New("script did not pin native dialogue state")
	}
	if len(effect.Arguments) != 2 {
		return errors.New("expected native address and value")
	}
	argument := func(index int, kind string) (string, error) {
		arg := effect.Arguments[index]
		if !arg.IsStatic || arg.Value == nil || arg.Type != kind {
			return "", fmt.Errorf("argument %d must be a static %s", index+1, kind)
		}
		return *arg.Value, nil
	}
	text, err := argument(0, "string")
	if err != nil {
		return err
	}
	address, err := dialoguestate.ParseValueAddress(text)
	if err != nil {
		return err
	}
	value, err := integerArgument(argument, 1)
	if err != nil {
		return err
	}
	return address.Write(snapshot, value)
}

// The enclosing server settlement transaction holds the character lock and has
// loaded or checked the native revision. Opening completion uses this same writer.
// Persist once per settlement, not once per byte, so the receipt has one revision.
func saveScriptDialogueState(ctx context.Context, tx *sql.Tx, characterID int64, snapshot dialoguestate.Snapshot) error {
	if snapshot.Revision >= math.MaxInt64 {
		return errors.New("dialogue state revision is exhausted")
	}
	expected := snapshot.Revision
	snapshot.Revision++
	if err := snapshot.Validate(); err != nil {
		return err
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `
		INSERT INTO character_dialogue_state (character_id,revision,snapshot)
		VALUES ($1,$2,$3::jsonb)
		ON CONFLICT (character_id) DO UPDATE
		SET revision=EXCLUDED.revision,snapshot=EXCLUDED.snapshot,updated_at=now()
		WHERE character_dialogue_state.revision=$4`, characterID, int64(snapshot.Revision), encoded, int64(expected))
	if err != nil {
		return err
	}
	if count, err := result.RowsAffected(); err != nil {
		return err
	} else if count != 1 {
		return ErrRevisionConflict
	}
	return nil
}
