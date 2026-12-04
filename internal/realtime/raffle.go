package realtime

import (
	"fmt"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/protocol"
	"github.com/brynnb/new-yokosuka-server/internal/raffle"
)

var raffleCatalog = raffle.MustLoad()

func (h *Hub) HandleRaffleDraw(
	client *Client,
	request protocol.RaffleDrawRequest,
) bool {
	return h.handleRaffleDrawWithSource(client, request, secureVendingDraw)
}

func (h *Hub) handleRaffleDrawWithSource(
	client *Client,
	request protocol.RaffleDrawRequest,
	draw func(int) (int, error),
) bool {
	result := protocol.RaffleResult{
		Header:    protocol.NewHeader(protocol.TypeRaffleResult),
		RequestID: request.RequestID,
		StoreID:   request.StoreID,
	}
	reject := func(outcome, message string) bool {
		result.Outcome = outcome
		result.Message = message
		return h.sendOne(client, result)
	}
	if !vendingRequestIDPattern.MatchString(request.RequestID) {
		return reject("invalid_request", "Invalid raffle request.")
	}
	store, ok := raffleCatalog.Store(request.StoreID)
	if !ok {
		return reject("invalid_selection", "That raffle store is unavailable.")
	}
	h.mu.RLock()
	current := h.clients[client.id]
	h.mu.RUnlock()
	if current != client {
		return reject("unavailable", "Raffle draws require an active connection.")
	}
	if !client.allowVending(time.Now()) {
		return reject("rate_limited", "Please wait a moment before drawing another raffle ticket.")
	}
	if draw == nil {
		draw = secureVendingDraw
	}
	outcome, err := raffleCatalog.Draw(store.ID, raffle.DrawOptions{
		Holiday:       request.Holiday,
		PreferredKey:  request.PreferredKey,
		UseWinningCan: request.UseWinningCan,
	}, draw)
	if err != nil {
		h.logf("raffle draw failed for client %s: %v", client.id, err)
		return reject("server_error", "The raffle draw could not be completed.")
	}
	result.StoreID = outcome.StoreID
	result.WorldID = outcome.WorldID
	result.Rank = outcome.Rank
	result.Label = outcome.Label
	result.Category = outcome.Category
	result.Won = outcome.Won
	result.Holiday = outcome.Holiday
	result.UsedWinningCan = outcome.UsedWinningCan
	result.PlayerChoice = outcome.PlayerChoice
	if outcome.Prize != nil {
		result.Prize = &protocol.RafflePrize{
			Key:          outcome.Prize.Key,
			Name:         outcome.Prize.Name,
			ResourceCode: outcome.Prize.ResourceCode,
			Model:        outcome.Prize.Model,
		}
	}
	for _, ch := range outcome.Choices {
		result.Choices = append(result.Choices, protocol.RafflePrize{
			Key:          ch.Key,
			Name:         ch.Name,
			ResourceCode: ch.ResourceCode,
			Model:        ch.Model,
		})
	}
	if outcome.Won && result.Prize != nil {
		result.Outcome = "won"
		result.Message = fmt.Sprintf("%s! Won %s.", outcome.Label, result.Prize.Name)
	} else {
		result.Outcome = "lost"
		result.Message = "Too bad! Better luck next time."
	}
	return h.sendOne(client, result)
}
