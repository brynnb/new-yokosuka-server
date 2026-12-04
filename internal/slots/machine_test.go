package slots

import (
	"errors"
	"math"
	"testing"
)

func TestExactLineMultipliers(t *testing.T) {
	m := MustLoad()

	cases := []struct {
		name        string
		s0, s1, s2  int
		line        int
		wantMult    int
		wantJackpot bool
	}{
		{"blank", 0, 0, 0, 1, 0, false},
		{"1 cherry left", 1, 0, 0, 1, 2, false},
		{"1 cherry left non-blank right", 1, 5, 4, 1, 2, false},
		{"cherry not on reel 0", 0, 1, 1, 1, 0, false},
		{"2 cherries left", 1, 1, 0, 1, 5, false},
		{"2 cherries left + bar", 1, 1, 2, 1, 5, false},
		{"3 cherries", 1, 1, 1, 1, 10, false},
		{"3 bar", 2, 2, 2, 1, 50, false},
		{"mixed bar/super bar 223", 2, 2, 3, 1, 20, false},
		{"mixed bar/super bar 323", 3, 2, 3, 1, 20, false},
		{"3 super bar", 3, 3, 3, 1, 100, false},
		{"3 green 7", 4, 4, 4, 1, 200, false},
		{"mixed 7s 454", 4, 5, 4, 1, 50, false},
		{"mixed 7s 554", 5, 5, 4, 1, 50, false},
		{"red 7 line 1", 5, 5, 5, 1, 300, true},
		{"red 7 line 2", 5, 5, 5, 2, 500, true},
		{"red 7 line 3", 5, 5, 5, 3, 1000, true},
		{"red 7 line 4", 5, 5, 5, 4, 1500, true},
		{"red 7 line 5", 5, 5, 5, 5, 3000, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mult, _, jp := m.LineMultiplier(tc.s0, tc.s1, tc.s2, tc.line)
			if mult != tc.wantMult || jp != tc.wantJackpot {
				t.Fatalf("got (%d, jp=%v), want (%d, jp=%v)", mult, jp, tc.wantMult, tc.wantJackpot)
			}
		})
	}
}

func TestExactTheoreticalRTPAllSixLevels(t *testing.T) {
	m := MustLoad()

	// Exact analytical RTPs from DSLT/MAPINFO.BIN 0x380dc..0x3858c over 66^3 outcomes.
	want1Line := []float64{0.7607, 0.7024, 1.0634, 1.6285, 2.6435, 2.9677}
	want5Line := []float64{0.7535, 0.7162, 1.1038, 1.5829, 4.0380, 3.9699}

	for lvl := 0; lvl < 6; lvl++ {
		rtp1, err := m.TheoreticalRTP(lvl, 1)
		if err != nil {
			t.Fatalf("level %d 1-line RTP failed: %v", lvl, err)
		}
		if math.Abs(rtp1-want1Line[lvl]) > 0.0005 {
			t.Fatalf("level %d 1-line RTP = %.4f, want %.4f", lvl, rtp1, want1Line[lvl])
		}
		rtp5, err := m.TheoreticalRTP(lvl, 5)
		if err != nil {
			t.Fatalf("level %d 5-line RTP failed: %v", lvl, err)
		}
		if math.Abs(rtp5-want5Line[lvl]) > 0.0005 {
			t.Fatalf("level %d 5-line RTP = %.4f, want %.4f", lvl, rtp5, want5Line[lvl])
		}
	}
}

func TestSpinJackpotAndValidation(t *testing.T) {
	m := MustLoad()

	// Stop (0, 0, 0) puts Red 7 (5) on row 1 of all three reels -> Line 1 jackpot (300x)!
	res, err := m.EvaluateStops(4, [3]int{0, 0, 0}, 5, 10)
	if err != nil {
		t.Fatalf("EvaluateStops failed: %v", err)
	}
	if !res.Jackpot || res.TotalBet != 50 || res.TotalMultiplier != 300 || res.TotalPayout != 3000 {
		t.Fatalf("unexpected jackpot evaluation: %+v", res)
	}

	// Spin using level 4 where index 0 maps to stop 21 across all 3 reels -> Red 7 Line 2 (500x * 20 = 10,000)
	rolls := []int{0, 0, 0, 3}
	idx := 0
	spinRes, err := m.Spin(4, 5, 20, func(n int) (int, error) {
		v := rolls[idx]
		idx++
		return v, nil
	})
	if err != nil {
		t.Fatalf("Spin failed: %v", err)
	}
	if !spinRes.Jackpot || spinRes.JackpotPrize == nil || spinRes.TotalPayout != 10000 {
		t.Fatalf("unexpected jackpot spin result: %+v", spinRes)
	}

	// Validation errors
	if _, err := m.Spin(9, 1, 1, func(int) (int, error) { return 0, nil }); err == nil {
		t.Fatal("expected error for invalid level")
	}
	if _, err := m.Spin(0, 6, 1, func(int) (int, error) { return 0, nil }); err == nil {
		t.Fatal("expected error for invalid lines")
	}
	if _, err := m.Spin(0, 1, 7, func(int) (int, error) { return 0, nil }); err == nil {
		t.Fatal("expected error for invalid stake")
	}
	if _, err := m.Spin(0, 1, 1, func(int) (int, error) { return 0, errors.New("rng err") }); err == nil {
		t.Fatal("expected error when RNG fails")
	}
}
