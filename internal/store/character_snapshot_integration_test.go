package store

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"
)

// Requires a dedicated integration database: the short table lock forces a
// commit between the character/header and flag reads without timing sleeps.
func TestPostgresCharacterReadsUseOneCommittedSnapshot(t *testing.T) {
	url := os.Getenv("NEW_YOKOSUKA_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("isolated PostgreSQL required")
	}
	for _, withInventory := range []bool{false, true} {
		t.Run(fmt.Sprintf("inventory=%t", withInventory), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			db, err := Open(ctx, url)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			suffix := fmt.Sprint(time.Now().UnixNano())
			itemKey := "snapshot_" + suffix
			account, err := db.GetOrCreateGuest(ctx, HashToken("snapshot-"+suffix))
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				db.db.Exec("DELETE FROM accounts WHERE id=$1", account.ID)
				db.db.Exec("DELETE FROM item_definitions WHERE key=$1", itemKey)
			}()
			character, err := db.CreateCharacter(ctx, account.ID, "Snapshot"+suffix, "ryo", "mfsy", 10, 0, 20, 0, 100)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = db.db.ExecContext(ctx, "INSERT INTO item_definitions(key,name) VALUES($1,'Snapshot item')", itemKey); err != nil {
				t.Fatal(err)
			}
			if _, err = db.db.ExecContext(ctx, "INSERT INTO character_inventory(character_id,item_key,quantity) VALUES($1,$2,1)", character.ID, itemKey); err != nil {
				t.Fatal(err)
			}
			const flag = "story.s1.snapshot-check.completed"
			writer, err := db.db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer writer.Rollback()
			if _, err = writer.ExecContext(ctx, "LOCK TABLE character_story_flags IN ACCESS EXCLUSIVE MODE"); err != nil {
				t.Fatal(err)
			}
			var writerPID int
			if err = writer.QueryRowContext(ctx, "SELECT pg_backend_pid()").Scan(&writerPID); err != nil {
				t.Fatal(err)
			}
			if _, err = writer.ExecContext(ctx, "UPDATE characters SET x=70,yen=yen+300 WHERE id=$1", character.ID); err != nil {
				t.Fatal(err)
			}
			if _, err = writer.ExecContext(ctx, "INSERT INTO character_script_state(character_id,revision) VALUES($1,1)", character.ID); err != nil {
				t.Fatal(err)
			}
			if _, err = writer.ExecContext(ctx, "INSERT INTO character_story_flags(character_id,key,value) VALUES($1,$2,true)", character.ID, flag); err != nil {
				t.Fatal(err)
			}
			if _, err = writer.ExecContext(ctx, "UPDATE character_inventory SET quantity=2 WHERE character_id=$1 AND item_key=$2", character.ID, itemKey); err != nil {
				t.Fatal(err)
			}
			type result struct {
				state CharacterState
				err   error
			}
			done := make(chan result, 1)
			go func() {
				if withInventory {
					state, err := db.CharacterState(ctx, account.ID, character.ID)
					done <- result{state, err}
				} else {
					c, err := db.CharacterForAccount(ctx, account.ID, character.ID)
					done <- result{CharacterState{Character: c}, err}
				}
			}()
			blocked := false
			for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline) && !blocked; {
				if err = db.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid)) AND query LIKE '%SELECT key%character_story_flags%')", writerPID).Scan(&blocked); err != nil {
					t.Fatal(err)
				}
				if !blocked {
					time.Sleep(10 * time.Millisecond)
				}
			}
			if !blocked {
				t.Fatal("reader did not reach the held flags relation after reading the character")
			}
			if err = writer.Commit(); err != nil {
				t.Fatal(err)
			}
			var read result
			select {
			case read = <-done:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			if read.err != nil {
				t.Fatal(read.err)
			}
			c := read.state.Character
			if c.X != 10 || c.Yen != character.Yen || c.ScriptStateRevision != 0 || c.StoryFlags[flag] {
				t.Fatalf("mixed pre/post-commit character snapshot: x=%v yen=%v revision=%v completed=%v", c.X, c.Yen, c.ScriptStateRevision, c.StoryFlags[flag])
			}
			if withInventory && (len(read.state.Inventory) != 1 || read.state.Inventory[0].Quantity != 1) {
				t.Fatal("inventory came from a newer snapshot", read.state.Inventory)
			}
			fresh, err := db.CharacterState(ctx, account.ID, character.ID)
			if err != nil {
				t.Fatal(err)
			}
			if fresh.Character.X != 70 || fresh.Character.Yen != character.Yen+300 || fresh.Character.ScriptStateRevision != 1 || !fresh.Character.StoryFlags[flag] || len(fresh.Inventory) != 1 || fresh.Inventory[0].Quantity != 2 {
				t.Fatal("new read did not see the complete committed state", fresh)
			}
		})
	}
}
