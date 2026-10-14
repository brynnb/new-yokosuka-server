package store

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/dialoguestate"
)

func TestPostgresLocationFlushRechecksRevisionAfterRowLock(t *testing.T) {
	url := os.Getenv("NEW_YOKOSUKA_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("isolated PostgreSQL required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	account, err := db.GetOrCreateGuest(ctx, HashToken(fmt.Sprint(time.Now().UnixNano())))
	if err != nil {
		t.Fatal(err)
	}
	defer db.db.Exec("DELETE FROM accounts WHERE id=$1", account.ID)
	character, err := db.CreateCharacter(ctx, account.ID, "Flush"+fmt.Sprint(time.Now().UnixNano()), "ryo", "dobuita", 0, 0, 0, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var id, pid int64
	if err = tx.QueryRowContext(ctx, "SELECT id FROM characters WHERE id=$1 FOR UPDATE", character.ID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if err = tx.QueryRowContext(ctx, "SELECT pg_backend_pid()").Scan(&pid); err != nil {
		t.Fatal(err)
	}
	old := int64(0)
	done := make(chan error, 1)
	go func() {
		done <- db.SaveLocation(ctx, character.ID, Location{WorldID: "dobuita", ModeRevision: 0, ScriptStateRevision: &old}, 0)
	}()
	// Verify the specific writer is really waiting on our row lock, rather than
	// relying on sleeps or assuming which concurrent statement ran first.
	blocked := false
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline) && !blocked; {
		if err = db.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid)))", pid).Scan(&blocked); err != nil {
			t.Fatal(err)
		}
		if !blocked {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if !blocked {
		t.Fatal("location writer never reached the held character lock")
	}
	if _, err = tx.ExecContext(ctx, "UPDATE characters SET world_id='mfsy',x=130.5,y=0,z=140.6 WHERE id=$1", character.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO character_script_state(character_id,revision) VALUES($1,1) ON CONFLICT(character_id) DO UPDATE SET revision=1", character.ID); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	saved, err := db.CharacterForAccount(ctx, account.ID, character.ID)
	if err != nil || saved.WorldID != "mfsy" || saved.X != 130.5 {
		t.Fatal("pre-wait snapshot rewound the committed arrival", err, saved)
	}
	current := int64(1)
	if err = db.SaveLocation(ctx, character.ID, Location{WorldID: "mfsy", X: 131, ModeRevision: 0, ScriptStateRevision: &current}, 0); err != nil {
		t.Fatal(err)
	}
	saved, err = db.CharacterForAccount(ctx, account.ID, character.ID)
	if err != nil || saved.X != 131 {
		t.Fatal("current revision could not save ordinary movement", err, saved)
	}
}

func TestPostgresPersonalModeRoundTrip(t *testing.T) {
	url := os.Getenv("NEW_YOKOSUKA_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("NEW_YOKOSUKA_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	db, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	account, err := db.GetOrCreateGuest(ctx, HashToken(fmt.Sprint(time.Now().UnixNano())))
	if err != nil {
		t.Fatal(err)
	}
	defer db.db.Exec("DELETE FROM accounts WHERE id=$1", account.ID)
	start := InitialLocation(FreeRoamMode)
	character, err := db.CreateCharacter(ctx, account.ID, fmt.Sprintf("Mode%d", account.ID), "fuku", start.WorldID, start.X, start.Y, start.Z, start.Yaw, 100)
	if err != nil {
		t.Fatal(err)
	}
	if character.PlayMode != FreeRoamMode || character.OpeningCompleted || character.EffectiveAvatar() != "fuku" {
		t.Fatalf("new free character: %+v", character)
	}
	if _, err = db.CompleteOpening(ctx, account.ID, character.ID, 0); err != nil {
		t.Fatal(err)
	}
	free, err := db.DialogueState(ctx, account.ID, character.ID)
	if err != nil {
		t.Fatal(err)
	}
	free.State.Banks.Bank2[20] = 4
	free.GameState.SceneParameters[2] = 19
	free, err = db.SaveDialogueState(ctx, account.ID, character.ID, free)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.db.Exec("INSERT INTO character_story_flags(character_id,key,value) VALUES($1,'free.test',true)", character.ID)
	if err != nil {
		t.Fatal(err)
	}
	story, err := db.ChangePlayMode(ctx, account.ID, character.ID, StoryMode, 0)
	if err != nil {
		t.Fatal(err)
	}
	if story.WorldID != "interior" || story.EffectiveAvatar() != "ryo" || story.AvatarKey != "fuku" || story.OpeningCompleted || story.StoryTimeMs != StoryStartTime.UnixMilli() {
		t.Fatalf("fresh story: %+v", story)
	}
	if _, err = db.ChangePlayMode(ctx, account.ID+999, character.ID, FreeRoamMode, 1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ownership: %v", err)
	}
	if _, err = db.ChangePlayMode(ctx, account.ID, character.ID, StoryMode, 0); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if _, err = db.SaveDialogueState(ctx, account.ID, character.ID, free); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("late old-mode dialogue: %v", err)
	}
	if err = db.SaveLocation(ctx, character.ID, Location{WorldID: "bad-stale-room", ModeRevision: 0}, time.Second); err != nil {
		t.Fatal(err)
	}
	resumed, _ := db.CharacterForAccount(ctx, account.ID, character.ID)
	if resumed.WorldID != "interior" {
		t.Fatal("old location replaced story")
	}
	if _, err = db.CompleteOpening(ctx, account.ID, character.ID, 1); err != nil {
		t.Fatal(err)
	}
	storyState, err := db.DialogueState(ctx, account.ID, character.ID)
	if err != nil {
		t.Fatal(err)
	}
	if storyState.State.Banks.Bank2[20] != 0 {
		t.Fatal("free dialogue leaked into story")
	}
	openingFlag, _ := dialoguestate.ParseValueAddress("2:961")
	if value, err := openingFlag.Read(storyState); err != nil || value != 1 {
		t.Fatalf("opening native flag: %d, %v", value, err)
	}
	// Only the source-backed opening flag is added to a fresh Story context.
	zeroed := storyState
	zeroed.State.Banks.Bank2 = append([]byte(nil), storyState.State.Banks.Bank2...)
	if err := openingFlag.Write(&zeroed, 0); err != nil {
		t.Fatal(err)
	}
	assertFreshStoryBanks(t, zeroed.State.Banks.Bank2, zeroed.State.Banks.Bank3, zeroed.State.Banks.Bank4)
	assertFreshStoryBanks(t, storyState.GameState.SceneParameters)
	storyState.State.Banks.Bank2[21] = 8
	storyState.GameState.SceneParameters[2] = 7
	if _, err = db.SaveDialogueState(ctx, account.ID, character.ID, storyState); err != nil {
		t.Fatal(err)
	}
	loc := Location{WorldID: "exterior", X: 1, Y: 2, Z: 3, Yaw: 4, ModeRevision: 1, StoryTimeMs: StoryStartTime.Add(time.Hour).UnixMilli()}
	if err = db.SaveLocation(ctx, character.ID, loc, time.Second); err != nil {
		t.Fatal(err)
	}
	freeCharacter, err := db.ChangePlayMode(ctx, account.ID, character.ID, FreeRoamMode, 1)
	if err != nil {
		t.Fatal(err)
	}
	if freeCharacter.WorldID != "dobuita" || freeCharacter.X != 67.79 || !freeCharacter.OpeningCompleted || freeCharacter.EffectiveAvatar() != "fuku" {
		t.Fatalf("free restored: %+v", freeCharacter)
	}
	freeState, err := db.DialogueState(ctx, account.ID, character.ID)
	if err != nil {
		t.Fatal(err)
	}
	if freeState.State.Banks.Bank2[20] != 4 || freeState.State.Banks.Bank2[21] != 0 {
		t.Fatal("free flags lost or mixed")
	}
	if freeState.GameState.SceneParameters[2] != 19 {
		t.Fatal("free room parameters lost or mixed with story")
	}
	var flag bool
	if err = db.db.QueryRow("SELECT value FROM character_story_flags WHERE character_id=$1 AND key='free.test'", character.ID).Scan(&flag); err != nil || !flag {
		t.Fatalf("free Yarn flags: %v", err)
	}
	if _, err = db.ChangePlayMode(ctx, account.ID, character.ID, StoryMode, 1); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("stale switch: %v", err)
	}
	resumed, err = db.ChangePlayMode(ctx, account.ID, character.ID, StoryMode, 2)
	if err != nil {
		t.Fatal(err)
	}
	if resumed.WorldID != loc.WorldID || resumed.X != loc.X || resumed.Yaw != loc.Yaw || resumed.StoryTimeMs != loc.StoryTimeMs || !resumed.OpeningCompleted {
		t.Fatalf("story resume: %+v", resumed)
	}
	storyState, _ = db.DialogueState(ctx, account.ID, character.ID)
	if storyState.State.Banks.Bank2[21] != 8 {
		t.Fatal("story flags not restored")
	}
	if storyState.GameState.SceneParameters[2] != 7 {
		t.Fatal("story room parameters were not restored")
	}
}

func TestPostgresOpeningSettlement(t *testing.T) {
	url := os.Getenv("NEW_YOKOSUKA_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("NEW_YOKOSUKA_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	db, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	account, err := db.GetOrCreateGuest(ctx, HashToken(fmt.Sprint(time.Now().UnixNano())))
	if err != nil {
		t.Fatal(err)
	}
	defer db.db.Exec("DELETE FROM accounts WHERE id=$1", account.ID)
	character, err := db.CreateCharacter(ctx, account.ID, fmt.Sprintf("Opening%d", account.ID), "ryo", "interior", 1, 2, 3, 4, 100)
	if err != nil {
		t.Fatal(err)
	}
	before, err := db.DialogueState(ctx, account.ID, character.ID)
	if err != nil {
		t.Fatal(err)
	}
	before.State.Banks.Bank2[20] = 4
	before, err = db.SaveDialogueState(ctx, account.ID, character.ID, before)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.CompleteOpening(ctx, account.ID+999, character.ID, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ownership: %v", err)
	}
	if _, err = db.CompleteOpening(ctx, account.ID, character.ID, 1); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("stale mode: %v", err)
	}

	// Force a failure after the native write but before character settlement.
	// PostgreSQL rolls the entire transaction back, including the snapshot.
	constraint := fmt.Sprintf("test_opening_%d", character.ID)
	if _, err = db.db.Exec(fmt.Sprintf("ALTER TABLE characters ADD CONSTRAINT %s CHECK (id <> %d OR NOT opening_completed) NOT VALID", constraint, character.ID)); err != nil {
		t.Fatal(err)
	}
	defer db.db.Exec("ALTER TABLE characters DROP CONSTRAINT IF EXISTS " + constraint)
	if _, err = db.CompleteOpening(ctx, account.ID, character.ID, 0); err == nil {
		t.Fatal("expected rejected character write")
	}
	afterFailure, err := db.CharacterForAccount(ctx, account.ID, character.ID)
	if err != nil {
		t.Fatal(err)
	}
	native, err := db.DialogueState(ctx, account.ID, character.ID)
	if err != nil {
		t.Fatal(err)
	}
	if afterFailure.OpeningCompleted || afterFailure.StoryTimeMs != character.StoryTimeMs || native.Revision != before.Revision || !bytes.Equal(native.State.Banks.Bank2, before.State.Banks.Bank2) {
		t.Fatal("failed settlement partially committed")
	}
	if _, err = db.db.Exec("ALTER TABLE characters DROP CONSTRAINT " + constraint); err != nil {
		t.Fatal(err)
	}
	completed, err := db.CompleteOpening(ctx, account.ID, character.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	start := InitialLocation(StoryMode)
	if !completed.OpeningCompleted || completed.StoryTimeMs != StoryOpeningCompletedTime.UnixMilli() || completed.WorldID != start.WorldID || completed.X != start.X || completed.Y != start.Y || completed.Z != start.Z || completed.Yaw != start.Yaw || completed.Yen != character.Yen {
		t.Fatalf("opening settlement: %+v", completed)
	}
	native, err = db.DialogueState(ctx, account.ID, character.ID)
	if err != nil {
		t.Fatal(err)
	}
	flag, _ := dialoguestate.ParseValueAddress("2:961")
	value, err := flag.Read(native)
	if err != nil || value != 1 || native.Revision != before.Revision+1 || native.State.Banks.Bank2[20] != 4 {
		t.Fatalf("native settlement: %+v, %v", native, err)
	}
	if _, err = db.SaveDialogueState(ctx, account.ID, character.ID, before); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("pre-opening snapshot was accepted: %v", err)
	}
	advanced := Location{WorldID: "dobuita", X: 12, Z: 18, StoryTimeMs: StoryOpeningCompletedTime.Add(time.Hour).UnixMilli()}
	if err = db.SaveLocation(ctx, character.ID, advanced, time.Second); err != nil {
		t.Fatal(err)
	}
	retry, err := db.CompleteOpening(ctx, account.ID, character.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	afterRetry, err := db.DialogueState(ctx, account.ID, character.ID)
	if err != nil {
		t.Fatal(err)
	}
	if retry.WorldID != advanced.WorldID || retry.X != advanced.X || retry.StoryTimeMs != advanced.StoryTimeMs || afterRetry.Revision != native.Revision {
		t.Fatal("lost-ack retry rewound gameplay")
	}
}

func assertFreshStoryBanks(t *testing.T, banks ...[]byte) {
	t.Helper()
	for _, bank := range banks {
		if !bytes.Equal(bank, make([]byte, len(bank))) {
			t.Fatalf("fresh story inherited free-roam flags: %x", bank)
		}
	}
}

func TestPostgresNewRyoModeSwapBeforeFirstDialogueSave(t *testing.T) {
	url := os.Getenv("NEW_YOKOSUKA_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("NEW_YOKOSUKA_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	db, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	account, err := db.GetOrCreateGuest(ctx, HashToken(fmt.Sprint(time.Now().UnixNano())))
	if err != nil {
		t.Fatal(err)
	}
	defer db.db.Exec("DELETE FROM accounts WHERE id=$1", account.ID)
	start := InitialLocation(StoryMode)
	character, err := db.CreateCharacter(ctx, account.ID, fmt.Sprintf("Ryo%d", account.ID), "ryo", start.WorldID, start.X, start.Y, start.Z, start.Yaw, 100)
	if err != nil {
		t.Fatal(err)
	}
	state, err := db.DialogueState(ctx, account.ID, character.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertFreshStoryBanks(t, state.State.Banks.Bank2, state.State.Banks.Bank3, state.State.Banks.Bank4)
	if _, err = db.ChangePlayMode(ctx, account.ID, character.ID, FreeRoamMode, 0); err != nil {
		t.Fatal(err)
	}
	free, err := db.DialogueState(ctx, account.ID, character.ID)
	if err != nil || free.State.Banks.Bank2[0] != 0xec || free.State.Banks.Bank3[0] != 0xb5 {
		t.Fatalf("new free-roam context missing preset: %+v, %v", free.State, err)
	}
	if _, err = db.ChangePlayMode(ctx, account.ID, character.ID, StoryMode, 1); err != nil {
		t.Fatal(err)
	}
	resumed, err := db.DialogueState(ctx, account.ID, character.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertFreshStoryBanks(t, resumed.State.Banks.Bank2, resumed.State.Banks.Bank3, resumed.State.Banks.Bank4)
	if resumed.Revision <= free.Revision {
		t.Fatal("mode switch did not fence old dialogue revision")
	}
}
