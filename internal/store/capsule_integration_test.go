package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/capsule"
)

func fixedCapsule(key string) capsule.Selector {
	return func(map[string]int) (string, error) { return key, nil }
}

func TestPostgresCapsuleCollection(t *testing.T) {
	url := os.Getenv("NEW_YOKOSUKA_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("NEW_YOKOSUKA_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	s, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	account, err := s.GetOrCreateGuest(ctx, HashToken(fmt.Sprintf("capsule-test-%d", time.Now().UnixNano())))
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Exec(`DELETE FROM accounts WHERE id=$1`, account.ID)
	character, err := s.CreateCharacter(ctx, account.ID, fmt.Sprintf("CapsuleTest%d", account.ID), "ryo", "dobuita", -24.5, 0, 32.16, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`UPDATE characters SET yen=500 WHERE id=$1`, character.ID); err != nil {
		t.Fatal(err)
	}
	catalog := capsule.MustLoad()
	machine := catalog.Machines[0]
	// Race the same receipt with different proposed random draws.
	var wg sync.WaitGroup
	var draws atomic.Int32
	results := make(chan CapsulePurchase, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			p, err := s.PurchaseCapsule(ctx, character.ID, "same-request", machine.ID, func(owned map[string]int) (string, error) {
				draws.Add(1)
				if len(owned) != 0 {
					t.Errorf("first draw read stale collection: %v", owned)
				}
				return machine.Prizes[i], nil
			}, 100)
			if err != nil {
				t.Error(err)
				return
			}
			results <- p
		}(i)
	}
	wg.Wait()
	if draws.Load() != 1 {
		t.Fatalf("duplicate receipt drew %d times", draws.Load())
	}
	close(results)
	var first CapsulePurchase
	for p := range results {
		if first.ItemKey == "" {
			first = p
		}
		if p.ItemKey != first.ItemKey || p.Yen != 400 || len(p.Inventory) != 1 || p.Inventory[0].Quantity != 1 {
			t.Fatalf("duplicate debited or rerolled: %#v", p)
		}
	}
	if first.ItemKey == "" {
		t.Fatal("no purchase returned")
	}
	p, err := s.PurchaseCapsule(ctx, character.ID, "second-request", machine.ID, func(owned map[string]int) (string, error) {
		if owned[first.ItemKey] != 1 {
			t.Errorf("selector did not receive committed ownership: %v", owned)
		}
		return first.ItemKey, nil
	}, 100)
	if err != nil || p.Yen != 300 || p.Inventory[0].Quantity != 2 {
		t.Fatalf("duplicate quantity: %#v %v", p, err)
	}
	if _, err := s.PurchaseCapsule(ctx, character.ID, "same-request", catalog.Machines[1].ID, fixedCapsule(first.ItemKey), 100); !errors.Is(err, ErrDuplicateEvent) {
		t.Fatalf("cross-machine replay: %v", err)
	}
	if _, err := s.PurchaseCapsule(ctx, character.ID, "bad-item", machine.ID, fixedCapsule("not-a-toy"), 100); !errors.Is(err, ErrInsufficient) {
		t.Fatalf("bad item: %v", err)
	}
	if _, err := s.PurchaseCapsule(ctx, character.ID, "too-expensive", machine.ID, fixedCapsule(first.ItemKey), 301); !errors.Is(err, ErrInsufficient) {
		t.Fatalf("insufficient funds: %v", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.PurchaseCapsule(cancelled, character.ID, "cancelled", machine.ID, fixedCapsule(first.ItemKey), 100); err == nil {
		t.Fatal("cancelled purchase succeeded")
	}
	// A new database connection sees the collection, with ownership isolation.
	reopened, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	state, err := reopened.CharacterState(ctx, account.ID, character.ID)
	if err != nil || state.Character.Yen != 300 || len(state.Inventory) != 1 || state.Inventory[0].Quantity != 2 {
		t.Fatalf("durable collection: %#v %v", state, err)
	}
	if _, err := reopened.CharacterState(ctx, account.ID+1000000, character.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("collection ownership: %v", err)
	}
	if _, err := s.db.Exec(`UPDATE character_inventory SET quantity=255 WHERE character_id=$1 AND item_key=$2`, character.ID, first.ItemKey); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PurchaseCapsule(ctx, character.ID, "full-stack", machine.ID, fixedCapsule(first.ItemKey), 100); !errors.Is(err, ErrInsufficient) {
		t.Fatalf("full stack accepted: %v", err)
	}
	// A failed grant must not charge; an old receipt still succeeds at the cap.
	replay, err := s.PurchaseCapsule(ctx, character.ID, "same-request", machine.ID, fixedCapsule(machine.Prizes[0]), 100)
	if err != nil || replay.ItemKey != first.ItemKey || replay.Yen != 300 || replay.Inventory[0].Quantity != 255 {
		t.Fatalf("capped replay/rollback: %#v %v", replay, err)
	}
	var receipts, events int
	if err := s.db.QueryRow(`SELECT count(*) FROM capsule_purchases WHERE character_id=$1`, character.ID).Scan(&receipts); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(`SELECT count(*) FROM economy_events WHERE character_id=$1 AND kind='capsule_purchase'`, character.ID).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if receipts != 2 || events != 2 {
		t.Fatalf("receipts=%d events=%d", receipts, events)
	}
}
