package realtime

import (
	"context"
	"encoding/json"
	"github.com/brynnb/new-yokosuka-server/internal/capsule"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/protocol"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

type recordingCapsuleStore struct {
	calls       int
	characterID int64
	itemKey     string
}

func (s *recordingCapsuleStore) PurchaseCapsule(_ context.Context, id int64, request, machine string, selectItem capsule.Selector, price int64) (store.CapsulePurchase, error) {
	item, err := selectItem(nil)
	if err != nil {
		return store.CapsulePurchase{}, err
	}
	s.calls++
	s.characterID = id
	s.itemKey = item
	return store.CapsulePurchase{RequestID: request, MachineID: machine, ItemKey: item, Price: price, Yen: 400,
		Inventory: []store.InventoryItem{{ItemDefinition: store.ItemDefinition{Key: item, Category: "capsule_toy"}, Quantity: 1}}}, nil
}
func TestCapsulePurchaseAuthority(t *testing.T) {
	rig := newTestRig(t, 10)
	database := &recordingCapsuleStore{}
	rig.hub.capsuleStore = database
	rig.hub.capsuleDraw = func(n int) (int, error) { return n - 1, nil }
	machine := capsuleCatalog.Machines[0]
	client := persistentVendingClient(rig.hub, machine.WorldID, machine.Position[0], machine.Position[2])
	request := protocol.CapsulePurchaseRequest{RequestID: "capsule-test-001", MachineID: machine.ID}
	send := func() protocol.CapsuleResult {
		t.Helper()
		rig.hub.HandleCapsulePurchase(client, request)
		var result protocol.CapsuleResult
		if err := json.Unmarshal(<-client.send, &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	result := send()
	if result.Type != protocol.TypeCapsuleResult || result.Outcome != "purchased" || result.ItemName == "" || result.Price != 100 || result.Inventory[0].Quantity != 1 {
		t.Fatalf("result: %#v", result)
	}
	if database.characterID != client.characterID || database.itemKey != machine.Prizes[len(machine.Prizes)-4] {
		t.Fatal("purchase did not use authenticated identity/server draw")
	}
	if send().Outcome != "rate_limited" {
		t.Fatal("purchase spam accepted")
	}
	client.lastVendingAt = time.Time{}
	p := rig.hub.presences[client.id]
	p.state.Y = 100
	rig.hub.presences[client.id] = p
	if send().Outcome != "too_far" {
		t.Fatal("wrong floor accepted")
	}
	p.state.Y = 0
	p.state.WorldID = "exterior"
	rig.hub.presences[client.id] = p
	if send().Outcome != "too_far" {
		t.Fatal("wrong world accepted")
	}
	p.state.WorldID = machine.WorldID
	rig.hub.presences[client.id] = p
	client.persistent = false
	if send().Outcome != "unavailable" {
		t.Fatal("unsaved identity accepted")
	}
	client.persistent = true
	request.MachineID = "made-up"
	if send().Outcome != "invalid_selection" {
		t.Fatal("invalid machine accepted")
	}
	request.RequestID = "';DROP TABLE characters;--"
	if send().Outcome != "invalid_request" || database.calls != 1 {
		t.Fatal("invalid input reached persistence")
	}
}
