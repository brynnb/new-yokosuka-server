package capsule

import (
	"errors"
	"testing"
)

func TestNativeSelectionBranches(t *testing.T) {
	c := MustLoad()
	m := c.Machines[0] // category 4: 16 normal, 3 rare
	p := c.pool(m.Category)
	for _, tc := range []struct {
		name  string
		draws []int
		owned map[string]int
		want  string
	}{
		{"shared buttons", []int{0, 0, 3}, nil, c.pool(14).Prizes[3]},
		{"shared toys", []int{0, 1, 11}, nil, c.pool(0).Prizes[11]},
		{"regular last", []int{1<<24 - 1, 15}, nil, p.Prizes[15]},
		{"rare reverse tail", []int{6000000, 0}, nil, p.Prizes[18]},
		{"source ownership index", []int{6000000, 0}, map[string]int{p.Prizes[15]: 1}, p.Prizes[17]},
		{"reject unowned trial", []int{6000000, 1<<24 - 1, 0}, nil, p.Prizes[17]},
		{"all checked owned", []int{6000000, 2}, map[string]int{p.Prizes[15]: 1, p.Prizes[16]: 1, p.Prizes[17]: 1}, p.Prizes[16]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			draws := append([]int(nil), tc.draws...)
			got, err := c.Select(m, func(n int) (int, error) {
				if len(draws) == 0 {
					t.Fatalf("unexpected draw bound %d", n)
				}
				x := draws[0]
				draws = draws[1:]
				return x, nil
			})(tc.owned)
			if err != nil || got != tc.want || len(draws) != 0 {
				t.Fatalf("got %s %v, remaining %v; want %s", got, err, draws, tc.want)
			}
		})
	}
}

func TestNativeSelectionBoundsAndFailures(t *testing.T) {
	c := MustLoad()
	for _, machine := range c.Machines {
		p := c.pool(machine.Category)
		for _, roll := range []int{5592404, 5592405, 6431265, 6431266} {
			first := true
			got, err := c.Select(machine, func(n int) (int, error) {
				if first {
					first = false
					return roll, nil
				}
				return 0, nil
			})(nil)
			want := p.Prizes[0]
			if roll == 5592404 {
				want = c.pool(14).Prizes[0]
			}
			if roll == 5592405 || roll == 6431265 {
				want = p.Prizes[len(p.Prizes)-1]
			}
			if err != nil || got != want {
				t.Fatalf("category %d boundary %d: %s want %s (%v)", machine.Category, roll, got, want, err)
			}
		}
	}
	for _, draw := range []func(int) (int, error){
		func(n int) (int, error) { return n, nil },
		func(int) (int, error) { return -1, nil },
		func(int) (int, error) { return 0, errors.New("random unavailable") },
	} {
		if _, err := c.Select(c.Machines[0], draw)(nil); err == nil {
			t.Fatal("invalid random accepted")
		}
	}
}
