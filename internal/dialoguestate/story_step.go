package dialoguestate

import (
	"fmt"
	"slices"
)

// Original 1ST_READ.BIN table 0x0c2780b8, SHA-256
// d26687953dc8a6090d84b43907ba3d69c83681baea4340a1aed98f9a2ba15937.
// The original updater at 0x0c1429e2 selects the first set bank-2 bit in order.
var storySteps = [...]struct{ step, bit int }{
	{979, 979}, {241, 550}, {234, 545}, {233, 540}, {232, 535}, {231, 530},
	{225, 527}, {224, 525}, {223, 520}, {222, 510}, {221, 500}, {218, 480},
	{217, 475}, {216, 470}, {215, 460}, {214, 450}, {213, 440}, {212, 430},
	{211, 420}, {203, 415}, {202, 410}, {201, 400}, {193, 395}, {192, 390},
	{191, 380}, {181, 370}, {176, 360}, {175, 350}, {174, 345}, {173, 340},
	{172, 330}, {171, 320}, {164, 310}, {163, 305}, {162, 300}, {161, 290},
	{154, 287}, {153, 285}, {152, 283}, {151, 280}, {141, 270}, {133, 266},
	{132, 263}, {131, 260}, {125, 250}, {124, 249}, {123, 248}, {122, 245},
	{121, 242}, {114, 240}, {113, 230}, {112, 220}, {111, 210}, {102, 200},
	{101, 190}, {91, 180}, {84, 170}, {83, 168}, {82, 165}, {81, 160},
	{71, 155}, {62, 150}, {61, 140}, {53, 130}, {52, 120}, {51, 110},
	{43, 106}, {42, 103}, {41, 100}, {33, 90}, {32, 80}, {31, 70},
	{24, 65}, {23, 60}, {22, 50}, {21, 40}, {14, 30}, {13, 20},
	{12, 10}, {11, 5},
}

// Older Story saves can supply earned bits from completed events that predate
// native settlement. Apply the same priority order without changing the bank.
func (snapshot Snapshot) StoryStep(earnedBits ...int) (int, error) {
	bank := snapshot.State.Banks.Bank2
	if len(bank) != StoryBank2ByteLength {
		return 0, fmt.Errorf("invalid native bank 2 length %d", len(bank))
	}
	for _, row := range storySteps {
		if bank[row.bit/8]&(1<<uint(row.bit%8)) != 0 || slices.Contains(earnedBits, row.bit) {
			return row.step, nil
		}
	}
	// Story starts with the engine's reset STEP until it earns a table bit.
	return 0, nil
}
