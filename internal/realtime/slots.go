package realtime

import (
	"fmt"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/protocol"
	"github.com/brynnb/new-yokosuka-server/internal/slots"
)

var slotMachine = slots.MustLoad()

func (h *Hub) HandleSlotSpin(
	client *Client,
	request protocol.SlotSpinRequest,
) bool {
	return h.handleSlotSpinWithSource(client, request, secureVendingDraw)
}

func (h *Hub) handleSlotSpinWithSource(
	client *Client,
	request protocol.SlotSpinRequest,
	draw func(int) (int, error),
) bool {
	result := protocol.SlotResult{
		Header:       protocol.NewHeader(protocol.TypeSlotResult),
		RequestID:    request.RequestID,
		MachineID:    request.MachineID,
		Level:        request.Level,
		LinesPlayed:  request.LinesPlayed,
		StakePerLine: request.StakePerLine,
	}
	reject := func(outcome, message string) bool {
		result.Outcome = outcome
		result.Message = message
		return h.sendOne(client, result)
	}
	if !vendingRequestIDPattern.MatchString(request.RequestID) {
		return reject("invalid_request", "Invalid slot spin request.")
	}
	if request.Level < 0 || request.Level >= len(slotMachine.Manifest().Levels) {
		return reject("invalid_selection", "That slot machine setting is unavailable.")
	}
	if request.LinesPlayed < 1 || request.LinesPlayed > slotMachine.Manifest().MaxLines {
		return reject("invalid_selection", "Choose between 1 and 5 paylines.")
	}
	if !slotMachine.ValidStake(request.StakePerLine) {
		return reject("invalid_selection", "Choose a valid token stake (1, 5, 10, or 20).")
	}
	h.mu.RLock()
	current := h.clients[client.id]
	h.mu.RUnlock()
	if current != client {
		return reject("unavailable", "Slot machines require an active connection.")
	}
	if !client.allowVending(time.Now()) {
		return reject("rate_limited", "Please wait a moment before spinning again.")
	}
	if draw == nil {
		draw = secureVendingDraw
	}
	spin, err := slotMachine.Spin(request.Level, request.LinesPlayed, request.StakePerLine, draw)
	if err != nil {
		h.logf("slot spin failed for client %s: %v", client.id, err)
		return reject("server_error", "The slot spin could not be completed.")
	}
	result.TotalBet = spin.TotalBet
	result.StopIndices = spin.StopIndices
	result.Window = spin.Window
	result.TotalMultiplier = spin.TotalMultiplier
	result.TotalPayout = spin.TotalPayout
	result.Jackpot = spin.Jackpot
	for _, w := range spin.LineWins {
		result.LineWins = append(result.LineWins, protocol.SlotLineWin{
			Line:       w.Line,
			Name:       w.Name,
			Symbols:    w.Symbols,
			ComboCode:  w.ComboCode,
			Multiplier: w.Multiplier,
			Payout:     w.Payout,
			IsJackpot:  w.IsJackpot,
		})
	}
	if spin.JackpotPrize != nil {
		result.JackpotPrize = &protocol.SlotJackpotPrize{
			Key:          spin.JackpotPrize.Key,
			Name:         spin.JackpotPrize.Name,
			ResourceCode: spin.JackpotPrize.ResourceCode,
			Model:        spin.JackpotPrize.Model,
		}
	}
	if spin.Jackpot {
		result.Outcome = "jackpot"
		result.Message = fmt.Sprintf("Jackpot! Won %d tokens!", spin.TotalPayout)
	} else if spin.TotalPayout > 0 {
		result.Outcome = "won"
		result.Message = fmt.Sprintf("Won %d tokens!", spin.TotalPayout)
	} else {
		result.Outcome = "lost"
		result.Message = "No winning line."
	}
	return h.sendOne(client, result)
}
