package realtime

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/kitten"
	"github.com/brynnb/new-yokosuka-server/internal/protocol"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

type memoryKittenStore struct {
	storyTimeMs int64
	flags       map[string]bool
	progress    map[string]float64
	inventory   map[string]int
}

func newMemoryKittenStore(storyTimeMs int64, inv map[string]int) *memoryKittenStore {
	copied := make(map[string]int, len(inv))
	for k, v := range inv {
		copied[k] = v
	}
	return &memoryKittenStore{
		storyTimeMs: storyTimeMs,
		flags:       make(map[string]bool),
		progress:    make(map[string]float64),
		inventory:   copied,
	}
}

func (m *memoryKittenStore) snapshot() store.KittenCareOutcome {
	state := kitten.DeriveState(m.flags, m.progress, m.storyTimeMs)
	items := make([]store.InventoryItem, 0, len(m.inventory))
	for key, qty := range m.inventory {
		if qty <= 0 {
			continue
		}
		items = append(items, store.InventoryItem{
			ItemDefinition: store.ItemDefinition{Key: key, Name: key},
			Quantity:       qty,
		})
	}
	return store.KittenCareOutcome{State: state, Inventory: items}
}

func (m *memoryKittenStore) KittenCareStatus(_ context.Context, _ int64) (store.KittenCareOutcome, error) {
	return m.snapshot(), nil
}

func (m *memoryKittenStore) NameKitten(_ context.Context, _ int64, choice kitten.NameChoice) (store.KittenCareOutcome, error) {
	state := kitten.DeriveState(m.flags, m.progress, m.storyTimeMs)
	if state.Adopted {
		return store.KittenCareOutcome{}, store.ErrKittenAdopted
	}
	if state.Name != "" {
		return store.KittenCareOutcome{}, store.ErrKittenAlreadyNamed
	}
	m.flags[choice.FlagKey] = true
	if choice.Accepted {
		m.flags[kitten.FlagNameCompleted] = true
	}
	return m.snapshot(), nil
}

func (m *memoryKittenStore) FeedKitten(_ context.Context, _ int64, food kitten.FoodItem) (store.KittenCareOutcome, error) {
	state := kitten.DeriveState(m.flags, m.progress, m.storyTimeMs)
	if state.Adopted {
		return store.KittenCareOutcome{}, store.ErrKittenAdopted
	}
	if state.FedToday {
		return store.KittenCareOutcome{}, store.ErrKittenAlreadyFed
	}
	if m.inventory[food.Key] < 1 {
		return store.KittenCareOutcome{}, store.ErrInsufficient
	}
	m.inventory[food.Key]--
	if m.inventory[food.Key] == 0 {
		delete(m.inventory, food.Key)
	}
	m.progress[kitten.ProgressCareFeedings] += 1
	m.progress[kitten.ProgressCarePoints] += float64(food.CarePoints)
	m.progress[kitten.ProgressLastFedDay] = float64(state.CurrentDay)
	return m.snapshot(), nil
}

func (m *memoryKittenStore) PetKitten(_ context.Context, _ int64) (store.KittenCareOutcome, error) {
	state := kitten.DeriveState(m.flags, m.progress, m.storyTimeMs)
	if state.Adopted {
		return store.KittenCareOutcome{}, store.ErrKittenAdopted
	}
	m.progress[kitten.ProgressCarePoints] += 1
	return m.snapshot(), nil
}

func decodeKittenResult(t *testing.T, client *Client) protocol.KittenCareResult {
	t.Helper()
	var res protocol.KittenCareResult
	if err := json.Unmarshal(<-client.send, &res); err != nil {
		t.Fatalf("unmarshal kitten result: %v", err)
	}
	return res
}

func TestHandleKittenCareNamingFeedingDayRolloverAndPersistence(t *testing.T) {
	day1 := time.Date(1986, 12, 3, 11, 0, 0, 0, time.UTC).UnixMilli()
	day2 := time.Date(1986, 12, 4, 10, 0, 0, 0, time.UTC).UnixMilli()
	memStore := newMemoryKittenStore(day1, map[string]int{
		"kitten_milk":       2,
		"kitten_squid_legs": 1,
	})

	hub := NewHub(16, nil, log.New(io.Discard, "", 0), nil)
	hub.SetKittenStore(memStore)
	client := &Client{
		id:          "test-client-kitten",
		hub:         hub,
		send:        make(chan []byte, 16),
		persistent:  true,
		characterID: 42,
	}
	hub.mu.Lock()
	hub.clients[client.id] = client
	hub.presences[client.id] = storedPresence{
		state: protocol.PlayerState{
			ID:      client.id,
			WorldID: "yamanose",
			X:       34.7,
			Z:       38.5,
		},
	}
	hub.mu.Unlock()

	resetRate := func() {
		client.lastVendingAt = time.Time{}
	}

	// 1. Naming with Sasuke is rejected by Megumi, leaves Name empty, records rejection flag.
	hub.HandleKittenCare(client, protocol.KittenCareRequest{
		RequestID:  "kitten_req_0001",
		Action:     "name",
		NameChoice: "Sasuke",
	})
	res := decodeKittenResult(t, client)
	if res.Outcome != "name_rejected" || res.Kitten == nil || res.Kitten.Name != "" || !res.Kitten.NameRejectedSasuke {
		t.Fatalf("unexpected Sasuke rejection result: %+v", res)
	}

	// 2. Naming with Mimi succeeds and persists.
	resetRate()
	hub.HandleKittenCare(client, protocol.KittenCareRequest{
		RequestID:  "kitten_req_0002",
		Action:     "name",
		NameChoice: "Mimi",
	})
	res = decodeKittenResult(t, client)
	if res.Outcome != "named" || res.Kitten == nil || res.Kitten.Name != "Mimi" {
		t.Fatalf("unexpected Mimi naming result: %+v", res)
	}

	// 3. Re-naming after already named is rejected.
	resetRate()
	hub.HandleKittenCare(client, protocol.KittenCareRequest{
		RequestID:  "kitten_req_0003",
		Action:     "name",
		NameChoice: "Tama",
	})
	res = decodeKittenResult(t, client)
	if res.Outcome != "already_named" {
		t.Fatalf("expected already_named, got %+v", res)
	}

	// 4. Feeding consumes 1 milk from inventory, increments careCount/points, marks fedToday.
	resetRate()
	hub.HandleKittenCare(client, protocol.KittenCareRequest{
		RequestID: "kitten_req_0004",
		Action:    "feed",
		FoodKey:   "kitten_milk",
	})
	res = decodeKittenResult(t, client)
	if res.Outcome != "fed" || res.Kitten == nil || res.Kitten.CareCount != 1 || res.Kitten.CarePoints != 25 || !res.Kitten.FedToday || res.Kitten.Hungry {
		t.Fatalf("unexpected feed result: %+v", res)
	}
	if memStore.inventory["kitten_milk"] != 1 {
		t.Fatalf("expected milk inventory to decrement to 1, got %d", memStore.inventory["kitten_milk"])
	}

	// 5. Feeding a second time on the same personal day is rejected without consuming food.
	resetRate()
	hub.HandleKittenCare(client, protocol.KittenCareRequest{
		RequestID: "kitten_req_0005",
		Action:    "feed",
		FoodKey:   "kitten_squid_legs",
	})
	res = decodeKittenResult(t, client)
	if res.Outcome != "already_fed" {
		t.Fatalf("expected already_fed on same day, got %+v", res)
	}
	if memStore.inventory["kitten_squid_legs"] != 1 {
		t.Fatalf("expected squid legs not consumed on same-day rejection")
	}

	// 6. Roll over to next personal game day -> status shows hungry again, feeding succeeds.
	memStore.storyTimeMs = day2
	hub.HandleKittenCare(client, protocol.KittenCareRequest{
		RequestID: "kitten_req_0006",
		Action:    "status",
	})
	res = decodeKittenResult(t, client)
	if res.Outcome != "ok" || res.Kitten == nil || res.Kitten.FedToday || !res.Kitten.Hungry || res.Kitten.Name != "Mimi" {
		t.Fatalf("expected persisted Mimi and hungry reset on day 2: %+v", res)
	}

	resetRate()
	hub.HandleKittenCare(client, protocol.KittenCareRequest{
		RequestID: "kitten_req_0007",
		Action:    "feed",
		FoodKey:   "kitten_squid_legs",
	})
	res = decodeKittenResult(t, client)
	if res.Outcome != "fed" || res.Kitten == nil || res.Kitten.CareCount != 2 || res.Kitten.CarePoints != 60 || !res.Kitten.FedToday {
		t.Fatalf("unexpected day-2 feed result: %+v", res)
	}
	if _, exists := memStore.inventory["kitten_squid_legs"]; exists {
		t.Fatalf("expected squid legs to be fully consumed from inventory")
	}

	// 7. Feeding an unowned food on day 3 returns no_food.
	memStore.storyTimeMs = day2 + 86_400_000
	resetRate()
	hub.HandleKittenCare(client, protocol.KittenCareRequest{
		RequestID: "kitten_req_0008",
		Action:    "feed",
		FoodKey:   "kitten_sliced_fish",
	})
	res = decodeKittenResult(t, client)
	if res.Outcome != "no_food" {
		t.Fatalf("expected no_food when item absent, got %+v", res)
	}

	// 8. Petting adds +1 care point.
	resetRate()
	hub.HandleKittenCare(client, protocol.KittenCareRequest{
		RequestID: "kitten_req_0009",
		Action:    "pet",
	})
	res = decodeKittenResult(t, client)
	if res.Outcome != "petted" || res.Kitten == nil || res.Kitten.CarePoints != 61 {
		t.Fatalf("unexpected pet result: %+v", res)
	}
}
