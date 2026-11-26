package scriptevent

import (
	"testing"

	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
)

func TestParkAllyNativeHeldInput(t *testing.T) {
	type sample = scriptruntime.ParkInputSample
	inputs := []sample{{Frame: 31, Mask: 2}, {Frame: 33, Mask: 0}, {Frame: 35, Mask: 2}, {Frame: 38, Mask: 512}, {Frame: 42, Mask: 4}, {Frame: 45, Mask: 1024}, {Frame: 46, Mask: 0}, {Frame: 48, Mask: 1024}, {Frame: 50, Mask: 0}, {Frame: 52, Mask: 1024}, {Frame: 56, Mask: 0}}
	for _, n := range []int{220, 230} {
		if !parkAllyInputMatches(inputs, n) {
			t.Fatalf("valid seven-button sequence in %d-frame approach was rejected", n)
		}
	}
	for name, mutate := range map[string]func([]sample) []sample{
		"missing release": func(s []sample) []sample { return append(s[:1], s[2:]...) },
		"timeout": func(s []sample) []sample {
			for i := 2; i < len(s); i++ {
				s[i].Frame += 2
			}
			return s
		},
		"wrong button":          func(s []sample) []sample { s[4].Mask = 0x1000; return s },
		"extra disjoint button": func(s []sample) []sample { return append(s, sample{Frame: 65, Mask: 4}) },
		"nonmonotonic frames":   func(s []sample) []sample { s[1].Frame = s[0].Frame; return s },
		"outside film":          func(s []sample) []sample { s[len(s)-1].Frame = 230; return s },
		"partial sequence":      func(s []sample) []sample { return s[:8] },
		"empty":                 func([]sample) []sample { return nil },
	} {
		t.Run(name, func(t *testing.T) {
			if parkAllyInputMatches(mutate(append([]sample(nil), inputs...)), 230) {
				t.Fatal("invalid inputs accepted")
			}
		})
	}
	// A player's unsuccessful early attempt can time out, then succeed during the same movie.
	second := append([]sample{{Frame: 2, Mask: 2}, {Frame: 3, Mask: 0}}, inputs...)
	if !parkAllyInputMatches(second, 230) {
		t.Fatal("time-out did not rearm the in-film code")
	}
	if parkAllyInputMatches(inputs, 1671) {
		t.Fatal("accepted code during the confrontation")
	}
}
