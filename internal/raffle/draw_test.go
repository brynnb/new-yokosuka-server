package raffle

import (
	"errors"
	"testing"
)

func TestExactRaffleDistributions(t *testing.T) {
	cat := MustLoad()

	cases := []struct {
		name    string
		storeID string
		holiday bool
		want    map[int]int // rank -> exact count out of 1000
	}{
		{
			name:    "tomato_dobuita_normal",
			storeID: "tomato_dobuita",
			holiday: false,
			want:    map[int]int{1: 10, 2: 19, 3: 32, 4: 61, 5: 124, 6: 754},
		},
		{
			name:    "tomato_dobuita_holiday",
			storeID: "tomato_dobuita",
			holiday: true,
			want:    map[int]int{1: 20, 2: 39, 3: 65, 4: 123, 5: 249, 6: 504},
		},
		{
			name:    "abe_store",
			storeID: "abe_store",
			holiday: false,
			want:    map[int]int{0: 1, 1: 9, 2: 19, 3: 32, 4: 61, 5: 124, 6: 754},
		},
		{
			name:    "harbor_lounge",
			storeID: "harbor_lounge",
			holiday: false,
			want:    map[int]int{1: 10, 2: 19, 3: 32, 4: 61, 5: 124, 6: 754},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			counts := map[int]int{}
			for roll := 0; roll < 1000; roll++ {
				first := true
				res, err := cat.Draw(tc.storeID, DrawOptions{Holiday: tc.holiday}, func(n int) (int, error) {
					if first {
						first = false
						if n != 1000 {
							t.Fatalf("expected roll bound 1000, got %d", n)
						}
						return roll, nil
					}
					return 0, nil
				})
				if err != nil {
					t.Fatalf("roll %d failed: %v", roll, err)
				}
				counts[res.Rank]++
			}
			total := 0
			for rank, wantCount := range tc.want {
				if counts[rank] != wantCount {
					t.Fatalf("rank %d: got %d/1000, want %d/1000", rank, counts[rank], wantCount)
				}
				total += counts[rank]
			}
			if total != 1000 {
				t.Fatalf("total mass = %d, want 1000", total)
			}

			odds, err := cat.TierProbabilities(tc.storeID, tc.holiday)
			if err != nil {
				t.Fatalf("TierProbabilities failed: %v", err)
			}
			for _, o := range odds {
				if o.Weight != tc.want[o.Rank] {
					t.Fatalf("TierProbabilities rank %d: got weight %d, want %d", o.Rank, o.Weight, tc.want[o.Rank])
				}
			}
		})
	}
}

func TestRafflePrizePoolsAndErrors(t *testing.T) {
	cat := MustLoad()

	// Abe Store Grand Prize (roll 0 -> Dural Gold)
	res, err := cat.Draw("jabe", DrawOptions{UseWinningCan: true}, func(int) (int, error) { return 0, nil })
	if err != nil {
		t.Fatalf("abe grand prize draw failed: %v", err)
	}
	if !res.Won || res.Rank != 0 || res.Prize == nil || res.Prize.Name != "Dural Gold" || !res.UsedWinningCan {
		t.Fatalf("unexpected grand prize result: %+v", res)
	}

	// Tomato 2nd Prize with explicit Saturn game preference
	res, err = cat.Draw("dcbn", DrawOptions{PreferredKey: "saturn_space_harrier"}, func(int) (int, error) { return 15, nil })
	if err != nil {
		t.Fatalf("tomato 2nd prize draw failed: %v", err)
	}
	if !res.Won || res.Rank != 2 || res.Prize == nil || res.Prize.Key != "saturn_space_harrier" || len(res.Choices) != 2 {
		t.Fatalf("unexpected 2nd prize result: %+v", res)
	}

	// Invalid store / RNG errors
	if _, err := cat.Draw("nonexistent", DrawOptions{}, func(int) (int, error) { return 0, nil }); err == nil {
		t.Fatal("expected error for unknown store")
	}
	if _, err := cat.Draw("dcbn", DrawOptions{}, func(int) (int, error) { return 1000, nil }); err == nil {
		t.Fatal("expected error for out-of-range roll")
	}
	if _, err := cat.Draw("dcbn", DrawOptions{}, func(int) (int, error) { return 0, errors.New("rng down") }); err == nil {
		t.Fatal("expected error when RNG fails")
	}
}
