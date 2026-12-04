package capsule

// BranchOdds describes the exact D000 MAPINFO.BIN (0x56ed4..0x57a78) draw
// probabilities using 24-bit float32 fractions.
type BranchOdds struct {
	SharedButtons float64
	SharedToys    float64
	MachineRare   float64
	MachineNormal float64
}

// SeriesSpec describes each Shenmue I capsule toy series recovered from
// D000/JD00/MKYU MAPINFO.BIN.
type SeriesSpec struct {
	Category    int
	Name        string
	TotalItems  int
	NormalCount int
	RareCount   int
	Locations   []string
}

// ExactBranchOdds computes the exact probabilities under 24-bit uniform
// float32 draws matching Select().
func ExactBranchOdds() BranchOdds {
	const scale = 1 << 24
	const sharedCutoff = float32(0.3333333134651184)
	const rareDelta = float32(0.05)

	var sharedTicks, rareTicks, normalTicks int
	for i := 0; i < scale; i++ {
		roll := float32(i) / scale
		if roll < sharedCutoff {
			sharedTicks++
		} else if roll-sharedCutoff < rareDelta {
			rareTicks++
		} else {
			normalTicks++
		}
	}
	shared := float64(sharedTicks) / float64(scale)
	return BranchOdds{
		SharedButtons: shared / 3.0,
		SharedToys:    shared * 2.0 / 3.0,
		MachineRare:   float64(rareTicks) / float64(scale),
		MachineNormal: float64(normalTicks) / float64(scale),
	}
}

// ShenmueOneSeries lists all 6 physical machine series and 2 shared pools
// recovered from JD00, D000, and MKYU MAPINFO.BIN.
func ShenmueOneSeries() []SeriesSpec {
	return []SeriesSpec{
		{Category: 0, Name: "Shared Toys", TotalItems: 12, NormalCount: 12, RareCount: 0, Locations: []string{"shared"}},
		{Category: 1, Name: "Virtua Fighter", TotalItems: 17, NormalCount: 16, RareCount: 1, Locations: []string{"sakuragaoka-gch2"}},
		{Category: 2, Name: "Virtua Fighter Kids", TotalItems: 22, NormalCount: 20, RareCount: 2, Locations: []string{"dobuita-gch3"}},
		{Category: 3, Name: "Sonic", TotalItems: 10, NormalCount: 9, RareCount: 1, Locations: []string{"sakuragaoka-gch1"}},
		{Category: 4, Name: "Sega World", TotalItems: 19, NormalCount: 16, RareCount: 3, Locations: []string{"dobuita-gch0", "mkyu-gch0"}},
		{Category: 5, Name: "Shenmue Vehicles", TotalItems: 18, NormalCount: 16, RareCount: 2, Locations: []string{"mkyu-gch4"}},
		{Category: 6, Name: "Harbor", TotalItems: 11, NormalCount: 9, RareCount: 2, Locations: []string{"mkyu-gch5"}},
		{Category: 14, Name: "Shared Button Badges", TotalItems: 4, NormalCount: 4, RareCount: 0, Locations: []string{"shared"}},
	}
}
