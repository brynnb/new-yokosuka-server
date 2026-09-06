package store

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestPostgresChatMutePersistsAcrossStoreInstances(t *testing.T) {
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
	account, err := db.GetOrCreateGuest(ctx, HashToken("moderation-test-"+time.Now().String()))
	if err != nil {
		t.Fatal(err)
	}
	defer db.db.Exec(`DELETE FROM accounts WHERE id=$1`, account.ID)
	now := time.Now().UTC().Truncate(time.Second)
	for i := 0; i < 3; i++ {
		until, err := db.ChatModeration(ctx, account.ID, true, now)
		if err != nil {
			t.Fatal(err)
		}
		if until.After(now) != (i == 2) {
			t.Fatalf("unexpected mute at strike %d", i+1)
		}
	}
	other, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	until, err := other.ChatModeration(ctx, account.ID, false, now.Add(time.Minute))
	if err != nil || !until.Equal(now.Add(10*time.Minute)) {
		t.Fatal("mute lost on reconnect", until, err)
	}
	until, err = other.ChatModeration(ctx, account.ID, true, now.Add(time.Minute))
	if err != nil || !until.Equal(now.Add(10*time.Minute)) {
		t.Fatal("muted attempt extended timeout", until, err)
	}
	until, err = other.ChatModeration(ctx, account.ID, false, now.Add(11*time.Minute))
	if err != nil || until.After(now.Add(11*time.Minute)) {
		t.Fatal("mute did not expire", err)
	}
	until, err = other.ChatModeration(ctx, account.ID, true, now.Add(11*time.Minute))
	if err != nil || until.After(now.Add(11*time.Minute)) {
		t.Fatal("old strikes did not expire", err)
	}
}
