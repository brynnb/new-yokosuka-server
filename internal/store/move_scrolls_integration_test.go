package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"
)

func TestPostgresMoveScrollOwnershipTranslationRetryAndModeFence(t *testing.T) {
	url := os.Getenv("NEW_YOKOSUKA_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("isolated PostgreSQL required")
	}
	ctx := context.Background()
	db, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	suffix := fmt.Sprint(time.Now().UnixNano())
	account, err := db.GetOrCreateGuest(ctx, HashToken(suffix))
	if err != nil {
		t.Fatal(err)
	}
	defer db.DB().Exec("DELETE FROM accounts WHERE id=$1", account.ID)
	c, err := db.CreateCharacter(ctx, account.ID, "Scroll"+suffix, "ryo", "interior", 0, 0, 0, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	c, err = db.CompleteOpening(ctx, account.ID, c.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	for key, scroll := range moveScrolls {
		if err = db.ReadMoveScroll(ctx, account.ID, c.ID, c.ModeRevision, key); !errors.Is(err, ErrInsufficient) {
			t.Fatalf("unowned %s: %v", key, err)
		}
		if _, err = db.DB().Exec("INSERT INTO character_inventory(character_id,item_key,quantity) VALUES($1,$2,1)", c.ID, key); err != nil {
			t.Fatal(err)
		}
		if scroll.RequiredFlag != "" {
			if err = db.ReadMoveScroll(ctx, account.ID, c.ID, c.ModeRevision, key); !errors.Is(err, ErrScrollTranslation) {
				t.Fatalf("untranslated: %v", err)
			}
			if _, err = db.DB().Exec("INSERT INTO character_story_flags(character_id,key,value) VALUES($1,$2,true)", c.ID, scroll.RequiredFlag); err != nil {
				t.Fatal(err)
			}
		}
		if err = db.ReadMoveScroll(ctx, account.ID+100000, c.ID, c.ModeRevision, key); !errors.Is(err, ErrNotFound) {
			t.Fatalf("other account: %v", err)
		}
		if err = db.ReadMoveScroll(ctx, account.ID, c.ID, c.ModeRevision+1, key); !errors.Is(err, ErrRevisionConflict) {
			t.Fatalf("stale mode: %v", err)
		}
		before, _ := db.CharacterForAccount(ctx, account.ID, c.ID)
		for n := 0; n < 2; n++ {
			if err = db.ReadMoveScroll(ctx, account.ID, c.ID, c.ModeRevision, key); err != nil {
				t.Fatal(err)
			}
		}
		after, err := db.CharacterState(ctx, account.ID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !after.Character.StoryFlags[scroll.Flag] || after.Character.ScriptStateRevision != before.ScriptStateRevision+1 || after.Character.Yen != before.Yen {
			t.Fatal("non-idempotent learning", key, after)
		}
		for _, item := range after.Inventory {
			if item.Key == key && item.Quantity != 1 {
				t.Fatal("read consumed scroll")
			}
		}
	}
	if err = db.ReadMoveScroll(ctx, account.ID, c.ID, c.ModeRevision, "scroll_unknown"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	free, err := db.ChangePlayMode(ctx, account.ID, c.ID, FreeRoamMode, c.ModeRevision)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.ReadMoveScroll(ctx, account.ID, c.ID, free.ModeRevision, "scroll_twin_blades"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("free roam: %v", err)
	}
	if err = db.ReadMoveScroll(ctx, account.ID, c.ID, c.ModeRevision, "scroll_twin_blades"); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("old request: %v", err)
	}
	story, err := db.ChangePlayMode(ctx, account.ID, c.ID, StoryMode, free.ModeRevision)
	if err != nil {
		t.Fatal(err)
	}
	reloaded, err := db.CharacterForAccount(ctx, account.ID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, scroll := range moveScrolls {
		if !reloaded.StoryFlags[scroll.Flag] {
			t.Fatal("mode swap lost learned move", scroll.MoveID)
		}
	}
	if err = db.ReadMoveScroll(ctx, account.ID, c.ID, story.ModeRevision, "scroll_twin_blades"); err != nil {
		t.Fatal(err)
	}
}
