package capsule

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
)

//go:embed manifest.json
var manifestJSON []byte

type Item struct {
	Key   string `json:"key"`
	Name  string `json:"name"`
	Model string `json:"model"`
}
type Machine struct {
	Category          int        `json:"category"`
	ID                string     `json:"id"`
	WorldID           string     `json:"worldId"`
	Position          [3]float64 `json:"position"`
	InteractionRadius float64    `json:"interactionRadius"`
	Prizes            []string   `json:"prizes"`
}
type Catalog struct {
	Pools     []Pool    `json:"pools"`
	UnitPrice int64     `json:"unitPrice"`
	Machines  []Machine `json:"machines"`
	Items     []Item    `json:"items"`
}

type Pool struct {
	Category  int      `json:"category"`
	RareCount int      `json:"rareCount"`
	Prizes    []string `json:"prizes"`
}

func (c *Catalog) pool(category int) Pool {
	for _, p := range c.Pools {
		if p.Category == category {
			return p
		}
	}
	panic("missing capsule pool")
}

func MustLoad() *Catalog {
	var c Catalog
	if err := json.Unmarshal(manifestJSON, &c); err != nil {
		panic(err)
	}
	if c.UnitPrice <= 0 || len(c.Machines) == 0 {
		panic("empty capsule catalog")
	}
	seen := map[string]bool{}
	for _, item := range c.Items {
		if item.Key == "" || item.Name == "" || seen[item.Key] {
			panic("invalid capsule item")
		}
		seen[item.Key] = true
	}
	for _, machine := range c.Machines {
		if machine.ID == "" || machine.WorldID == "" || machine.InteractionRadius <= 0 || len(machine.Prizes) == 0 {
			panic("invalid capsule machine")
		}
		for _, key := range machine.Prizes {
			if !seen[key] {
				panic(fmt.Sprintf("unknown capsule prize: %s", key))
			}
		}
	}
	for _, pool := range c.Pools {
		if len(pool.Prizes) == 0 || pool.RareCount < 0 || pool.RareCount > len(pool.Prizes) {
			panic("invalid capsule pool")
		}
		for _, key := range pool.Prizes {
			if !seen[key] {
				panic("unknown pooled capsule prize")
			}
		}
	}
	for _, machine := range c.Machines {
		pool := c.pool(machine.Category)
		if pool.RareCount >= len(pool.Prizes) {
			panic("machine needs normal capsule prizes")
		}
	}
	c.pool(0)
	c.pool(14)
	return &c
}
func (c *Catalog) Machine(id string) (Machine, bool) {
	for _, m := range c.Machines {
		if m.ID == id {
			return m, true
		}
	}
	return Machine{}, false
}
func (c *Catalog) Item(key string) (Item, bool) {
	for _, item := range c.Items {
		if item.Key == key {
			return item, true
		}
	}
	return Item{}, false
}
func (m Machine) IsNear(world string, x, y, z float64) bool {
	if world != m.WorldID || math.IsNaN(x+y+z) || math.IsInf(x+y+z, 0) {
		return false
	}
	dx, dy, dz := x-m.Position[0], y-m.Position[1], z-m.Position[2]
	return dx*dx+dy*dy+dz*dz <= m.InteractionRadius*m.InteractionRadius
}
