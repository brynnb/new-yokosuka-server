package capsule

import "fmt"

// Selector runs after the character row is locked and its existing collection
// has been read. Keeping the draw inside that transaction makes ownership checks
// and retries agree with the awarded item.
type Selector func(owned map[string]int) (string, error)

// Select reproduces D000 MAPINFO.BIN 0x56ed4..0x57a78. See the client source
// audit and docs/research/shenmue1/capsule-prizes.md for byte-level provenance.
// Random draws stay server-side; we use a secure RNG, not the Dreamcast seed.
func (c *Catalog) Select(machine Machine, draw func(int) (int, error)) Selector {
	return func(owned map[string]int) (string, error) {
		integer := func(n int) (int, error) {
			i, err := draw(n)
			if err == nil && (i < 0 || i >= n) {
				err = fmt.Errorf("invalid capsule random draw")
			}
			return i, err
		}
		floating := func() (float32, error) {
			i, err := integer(1 << 24)
			return float32(i) / (1 << 24), err
		}
		choose := func(p Pool, n int) (string, error) {
			i, err := integer(n)
			if err != nil {
				return "", err
			}
			return p.Prizes[i], nil
		}
		roll, err := floating()
		if err != nil {
			return "", err
		}
		if roll < float32(0.3333333134651184) {
			i, err := integer(3)
			if err != nil {
				return "", err
			}
			category := 0
			if i == 0 {
				category = 14
			}
			pool := c.pool(category)
			return choose(pool, len(pool.Prizes))
		}
		pool := c.pool(machine.Category)
		common := len(pool.Prizes) - pool.RareCount
		if roll-float32(0.3333333134651184) >= float32(0.05) || pool.RareCount == 0 {
			return choose(pool, common)
		}
		for i := 0; i < pool.RareCount; i++ {
			// This asymmetry is in the original instructions: query common-1+i
			// (0x57392..96), award length-1-i (0x57460..72). Do not silently
			// turn it into a conventional 'prefer missing rare toys' algorithm.
			if owned[pool.Prizes[common-1+i]] != 0 {
				continue
			}
			r, err := floating()
			if err != nil {
				return "", err
			}
			if r < float32(0.6666666865348816) {
				return pool.Prizes[len(pool.Prizes)-1-i], nil
			}
		}
		i, err := integer(pool.RareCount)
		if err != nil {
			return "", err
		}
		return pool.Prizes[len(pool.Prizes)-1-i], nil
	}
}
