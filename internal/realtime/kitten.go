package realtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/kitten"
	"github.com/brynnb/new-yokosuka-server/internal/protocol"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

const kittenRequestTimeout = 5 * time.Second

type KittenStore interface {
	KittenCareStatus(context.Context, int64) (store.KittenCareOutcome, error)
	NameKitten(context.Context, int64, kitten.NameChoice) (store.KittenCareOutcome, error)
	FeedKitten(context.Context, int64, kitten.FoodItem) (store.KittenCareOutcome, error)
	PetKitten(context.Context, int64) (store.KittenCareOutcome, error)
}

func (h *Hub) SetKittenStore(kittenStore KittenStore) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.kittenStore = kittenStore
}

func (h *Hub) sendKittenCareResult(client *Client, result protocol.KittenCareResult) bool {
	result.Header = protocol.NewHeader(protocol.TypeKittenCareResult)
	return h.sendOne(client, result)
}

func (h *Hub) rejectKittenCare(
	client *Client,
	request protocol.KittenCareRequest,
	outcome,
	message string,
) bool {
	return h.sendKittenCareResult(client, protocol.KittenCareResult{
		RequestID: request.RequestID,
		Action:    request.Action,
		Outcome:   outcome,
		Message:   message,
	})
}

func (h *Hub) HandleKittenCare(
	client *Client,
	request protocol.KittenCareRequest,
) bool {
	action := strings.ToLower(strings.TrimSpace(request.Action))
	request.Action = action
	if !vendingRequestIDPattern.MatchString(request.RequestID) {
		return h.rejectKittenCare(client, request, "invalid_request", "Invalid kitten care request.")
	}
	if action != "status" && action != "name" && action != "feed" && action != "pet" {
		return h.rejectKittenCare(client, request, "invalid_selection", "Unknown kitten care action.")
	}

	h.mu.RLock()
	current := h.clients[client.id]
	presence, inWorld := h.presences[client.id]
	kittenStore := h.kittenStore
	h.mu.RUnlock()

	if current != client || !client.persistent || kittenStore == nil {
		return h.rejectKittenCare(client, request, "unavailable", "Kitten care requires a connected saved character.")
	}
	if action != "status" {
		if !inWorld || presence.state.VehicleID != nil ||
			!kitten.IsNearShrine(presence.state.WorldID, presence.state.X, presence.state.Z) {
			return h.rejectKittenCare(client, request, "too_far", "Move closer to the Yamanose shrine kitten.")
		}
		if !client.allowVending(time.Now()) {
			return h.rejectKittenCare(client, request, "rate_limited", "Please wait a moment before caring for the kitten again.")
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), kittenRequestTimeout)
	defer cancel()

	switch action {
	case "status":
		outcome, err := kittenStore.KittenCareStatus(ctx, client.characterID)
		if err != nil {
			h.logf("kitten status failed for character %d: %v", client.characterID, err)
			return h.rejectKittenCare(client, request, "server_error", "Could not load kitten care status.")
		}
		state := outcome.State
		return h.sendKittenCareResult(client, protocol.KittenCareResult{
			RequestID: request.RequestID,
			Action:    action,
			Outcome:   "ok",
			Message:   kittenStatusSummary(state),
			Kitten:    &state,
			Inventory: protocolInventory(outcome.Inventory),
		})

	case "name":
		choice, ok := kitten.LookupNameChoice(request.NameChoice)
		if !ok {
			return h.rejectKittenCare(client, request, "invalid_selection", "Choose Mimi, Chibi, Tama, or Sasuke.")
		}
		outcome, err := kittenStore.NameKitten(ctx, client.characterID, choice)
		if err != nil {
			switch {
			case errors.Is(err, store.ErrKittenAdopted):
				return h.rejectKittenCare(client, request, "adopted", "Megumi has already taken the kitten home.")
			case errors.Is(err, store.ErrKittenAlreadyNamed):
				return h.rejectKittenCare(client, request, "already_named", "The kitten already has a name.")
			default:
				h.logf("kitten naming failed for character %d: %v", client.characterID, err)
				return h.rejectKittenCare(client, request, "server_error", "Could not save the kitten's name.")
			}
		}
		state := outcome.State
		resultOutcome := "named"
		if !choice.Accepted {
			resultOutcome = "name_rejected"
		}
		return h.sendKittenCareResult(client, protocol.KittenCareResult{
			RequestID: request.RequestID,
			Action:    action,
			Outcome:   resultOutcome,
			Message:   choice.Reaction,
			Kitten:    &state,
			Inventory: protocolInventory(outcome.Inventory),
		})

	case "feed":
		food, ok := kitten.LookupFood(request.FoodKey)
		if !ok {
			return h.rejectKittenCare(client, request, "invalid_selection", "That item is not kitten food.")
		}
		outcome, err := kittenStore.FeedKitten(ctx, client.characterID, food)
		if err != nil {
			switch {
			case errors.Is(err, store.ErrKittenAdopted):
				return h.rejectKittenCare(client, request, "adopted", "Megumi has already taken the kitten home.")
			case errors.Is(err, store.ErrKittenAlreadyFed):
				return h.rejectKittenCare(client, request, "already_fed", "The kitten has already been fed today.")
			case errors.Is(err, store.ErrInsufficient):
				return h.rejectKittenCare(client, request, "no_food", fmt.Sprintf("You don't have any %s.", food.Name))
			default:
				h.logf("kitten feeding failed for character %d: %v", client.characterID, err)
				return h.rejectKittenCare(client, request, "server_error", "Could not feed the kitten right now.")
			}
		}
		state := outcome.State
		label := state.Name
		if label == "" {
			label = "the kitten"
		}
		return h.sendKittenCareResult(client, protocol.KittenCareResult{
			RequestID: request.RequestID,
			Action:    action,
			Outcome:   "fed",
			Message:   fmt.Sprintf("Fed %s %s (+%d care).", label, food.Name, food.CarePoints),
			Kitten:    &state,
			Inventory: protocolInventory(outcome.Inventory),
		})

	case "pet":
		outcome, err := kittenStore.PetKitten(ctx, client.characterID)
		if err != nil {
			if errors.Is(err, store.ErrKittenAdopted) {
				return h.rejectKittenCare(client, request, "adopted", "Megumi has already taken the kitten home.")
			}
			h.logf("kitten petting failed for character %d: %v", client.characterID, err)
			return h.rejectKittenCare(client, request, "server_error", "Could not pet the kitten right now.")
		}
		state := outcome.State
		label := state.Name
		if label == "" {
			label = "The kitten"
		}
		return h.sendKittenCareResult(client, protocol.KittenCareResult{
			RequestID: request.RequestID,
			Action:    action,
			Outcome:   "petted",
			Message:   fmt.Sprintf("%s purrs happily.", label),
			Kitten:    &state,
			Inventory: protocolInventory(outcome.Inventory),
		})
	}
	return false
}

func kittenStatusSummary(state kitten.State) string {
	label := state.Name
	if label == "" {
		label = "The kitten"
	}
	if state.Adopted {
		return fmt.Sprintf("%s is living happily at Megumi's home.", label)
	}
	if state.FedToday {
		return fmt.Sprintf("%s is full and resting contentedly.", label)
	}
	return fmt.Sprintf("%s looks hungry.", label)
}
