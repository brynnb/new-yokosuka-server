package capsule

import (
	"math"
	"testing"
)

func TestExactBranchOddsAndSeries(t *testing.T) {
	odds := ExactBranchOdds()
	sum := odds.SharedButtons + odds.SharedToys + odds.MachineRare + odds.MachineNormal
	if math.Abs(sum-1.0) > 1e-12 {
		t.Fatalf("branch odds sum = %.12f, want 1.0", sum)
	}
	if math.Abs(odds.SharedButtons-1.0/9.0) > 1e-6 {
		t.Fatalf("SharedButtons = %.8f, want ~1/9", odds.SharedButtons)
	}
	if math.Abs(odds.SharedToys-2.0/9.0) > 1e-6 {
		t.Fatalf("SharedToys = %.8f, want ~2/9", odds.SharedToys)
	}
	if math.Abs(odds.MachineRare-0.05) > 1e-6 {
		t.Fatalf("MachineRare = %.8f, want ~0.05", odds.MachineRare)
	}
	if math.Abs(odds.MachineNormal-(2.0/3.0-0.05)) > 1e-6 {
		t.Fatalf("MachineNormal = %.8f, want ~0.616667", odds.MachineNormal)
	}

	series := ShenmueOneSeries()
	if len(series) != 8 {
		t.Fatalf("expected 8 Shenmue I capsule pools (6 machine series + 2 shared), got %d", len(series))
	}
	for _, s := range series {
		if s.NormalCount+s.RareCount != s.TotalItems {
			t.Fatalf("series %q: normal(%d)+rare(%d) != total(%d)", s.Name, s.NormalCount, s.RareCount, s.TotalItems)
		}
	}
}
