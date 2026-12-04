package realtime

import (
	"encoding/json"
	"io"
	"log"
	"testing"

	"github.com/brynnb/new-yokosuka-server/internal/protocol"
)

func TestHandleRaffleDrawAndSlotSpin(t *testing.T) {
	hub := NewHub(16, nil, log.New(io.Discard, "", 0), nil)
	client := &Client{
		id:   "test-client-payouts",
		hub:  hub,
		send: make(chan []byte, 16),
	}
	hub.mu.Lock()
	hub.clients[client.id] = client
	hub.mu.Unlock()

	// 1. Valid Tomato Convenience Store 1st Prize draw
	req := protocol.RaffleDrawRequest{
		Header:       protocol.NewHeader(protocol.TypeRaffleDraw),
		RequestID:    "raffle_req_0001",
		StoreID:      "tomato_dobuita",
		PreferredKey: "cassette_player_red",
	}
	if !hub.handleRaffleDrawWithSource(client, req, func(int) (int, error) { return 5, nil }) {
		t.Fatal("HandleRaffleDraw returned false")
	}
	var raffleRes protocol.RaffleResult
	if err := json.Unmarshal(<-client.send, &raffleRes); err != nil {
		t.Fatalf("unmarshal raffle result: %v", err)
	}
	if raffleRes.Outcome != "won" || !raffleRes.Won || raffleRes.Rank != 1 || raffleRes.Prize == nil || raffleRes.Prize.Key != "cassette_player_red" {
		t.Fatalf("unexpected raffle result: %+v", raffleRes)
	}

	// Reset rate limiter for next test call
	client.lastVendingAt = client.lastVendingAt.Add(-10 * vendingRequestTimeout)

	// 2. Valid Slot House jackpot spin (level 4, rolls 0,0,0 -> stops 21,21,21 -> Red 7 Line 2 = 500x * 5 = 2500)
	slotReq := protocol.SlotSpinRequest{
		Header:       protocol.NewHeader(protocol.TypeSlotSpin),
		RequestID:    "slot_req_0001",
		MachineID:    "dslt-slot-0",
		Level:        4,
		LinesPlayed:  5,
		StakePerLine: 5,
	}
	if !hub.handleSlotSpinWithSource(client, slotReq, func(int) (int, error) { return 0, nil }) {
		t.Fatal("HandleSlotSpin returned false")
	}
	var slotRes protocol.SlotResult
	if err := json.Unmarshal(<-client.send, &slotRes); err != nil {
		t.Fatalf("unmarshal slot result: %v", err)
	}
	if slotRes.Outcome != "jackpot" || !slotRes.Jackpot || slotRes.TotalPayout != 2500 || slotRes.JackpotPrize == nil {
		t.Fatalf("unexpected slot result: %+v", slotRes)
	}
}
