package realtime

import (
	"context"
	"errors"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/capsule"
	"github.com/brynnb/new-yokosuka-server/internal/protocol"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

var capsuleCatalog = capsule.MustLoad()

type CapsuleStore interface {
	PurchaseCapsule(context.Context, int64, string, string, capsule.Selector, int64) (store.CapsulePurchase, error)
}

func (h *Hub) HandleCapsulePurchase(client *Client, request protocol.CapsulePurchaseRequest) bool {
	result := protocol.CapsuleResult{Header: protocol.NewHeader(protocol.TypeCapsuleResult), RequestID: request.RequestID, MachineID: request.MachineID}
	reject := func(outcome, message string) bool {
		result.Outcome, result.Message = outcome, message
		return h.sendOne(client, result)
	}
	if !vendingRequestIDPattern.MatchString(request.RequestID) {
		return reject("invalid_request", "Invalid capsule request.")
	}
	machine, ok := capsuleCatalog.Machine(request.MachineID)
	if !ok {
		return reject("invalid_selection", "That capsule machine is unavailable.")
	}
	h.mu.RLock()
	current := h.clients[client.id]
	presence, inWorld := h.presences[client.id]
	database, draw := h.capsuleStore, h.capsuleDraw
	h.mu.RUnlock()
	if current != client || !client.persistent || database == nil {
		return reject("unavailable", "Capsule toys require a connected saved character.")
	}
	if !inWorld || presence.state.VehicleID != nil || !machine.IsNear(presence.state.WorldID, presence.state.X, presence.state.Y, presence.state.Z) {
		return reject("too_far", "Move closer to the capsule machine.")
	}
	if !client.allowVending(time.Now()) {
		return reject("rate_limited", "Please wait a moment before buying another capsule.")
	}
	if draw == nil {
		draw = secureVendingDraw
	}
	ctx, cancel := context.WithTimeout(context.Background(), vendingRequestTimeout)
	defer cancel()
	purchase, err := database.PurchaseCapsule(ctx, client.characterID, request.RequestID, machine.ID, capsuleCatalog.Select(machine, draw), capsuleCatalog.UnitPrice)
	if err != nil {
		if errors.Is(err, store.ErrInsufficient) {
			return reject("insufficient_funds_or_space", "You need ¥100 and space for another copy of this toy.")
		}
		if errors.Is(err, store.ErrDuplicateEvent) {
			return reject("duplicate_request", "That request was used for another machine.")
		}
		h.logf("capsule purchase failed for character %d: %v", client.characterID, err)
		return reject("server_error", "The capsule purchase could not be completed.")
	}
	// Use the stored result, not this attempt's draw: retries return the first toy.
	item, ok := capsuleCatalog.Item(purchase.ItemKey)
	if !ok {
		return reject("server_error", "The saved capsule toy is unavailable.")
	}
	client.inventory = append([]store.InventoryItem(nil), purchase.Inventory...)
	result.ItemKey, result.ItemName = item.Key, item.Name
	result.ItemModel = item.Model
	result.Outcome, result.Message = "purchased", "Collected: "+item.Name
	result.Price, result.Yen, result.Inventory = purchase.Price, purchase.Yen, protocolInventory(purchase.Inventory)
	return h.sendOne(client, result)
}
