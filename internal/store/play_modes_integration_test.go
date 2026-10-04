package store

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"
)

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
	assertFreshStoryBanks(t, storyState.State.Banks.Bank2, storyState.State.Banks.Bank3, storyState.State.Banks.Bank4)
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
