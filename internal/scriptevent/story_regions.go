package scriptevent

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
)

//go:embed story_regions.json
var storyRegionsJSON []byte

func ContractSources() map[string][]byte {
	return map[string][]byte{
		"story-regions":        storyRegionsJSON,
		"story-actor-presence": storyActorPresenceSource,
		"story-challenges":     challengeJSON,
		"story-combat":         combatJSON,
		"forklift-race-course": forkliftRaceCourseJSON,
		"story-navigation":     navigationJSON,
		"story-driving":        drivingJSON,
	}
}

type encounterApproach struct {
	Center        [3]float32  `json:"center"`
	Radius        float32     `json:"radius"`
	MinYExclusive *float32    `json:"minYExclusive"`
	Bearing       int         `json:"bearing"`
	Tolerance     int         `json:"tolerance"`
	Facing        *[2]int     `json:"facing"`
	Plane         *[2]float32 `json:"plane"`
}

func (a encounterApproach) contains(x, y, z, yaw float64) bool {
	nx, ny, nz := float32(-x), float32(y), float32(z)
	if a.MinYExclusive != nil && ny <= *a.MinYExclusive {
		return false
	}
	dx, dy, dz := nx-a.Center[0], ny-a.Center[1], nz-a.Center[2]
	distance := float32(math.Sqrt(float64(dx)*float64(dx) + float64(dy)*float64(dy) + float64(dz)*float64(dz)))
	if distance > a.Radius {
		return false
	}
	bearing := int(math.Atan2(float64(dx), float64(dz))*fullNativeTurn/(2*math.Pi)) & 65535
	if circularNativeDifference(bearing, a.Bearing) >= a.Tolerance {
		return false
	}
	if a.Facing != nil {
		facing := worldYawToNativeRaw(yaw)
		if facing <= a.Facing[0] || facing >= a.Facing[1] {
			return false
		}
	}
	return a.Plane == nil || nz > float32(a.Plane[0]*nx)+a.Plane[1]
}

type storyRegion struct {
	NativeStreetStrip *[5]float32        `json:"nativeStreetStrip"`
	NativeFacingRange *[2]int            `json:"nativeFacingRange"`
	NativeFloatBounds bool               `json:"nativeFloatBounds"`
	NativeHeightOnly  bool               `json:"nativeHeightOnly"`
	NativeWeatherMask uint8              `json:"nativeWeatherMask"`
	HorizontalOnly    bool               `json:"horizontalOnly"`
	NativeApproach    *encounterApproach `json:"nativeApproach"`
	ID                string             `json:"id"`
	WorldID           string             `json:"worldId"`
	Area              string             `json:"area"`
	Actor             string             `json:"actor"`
	Min               [3]float64         `json:"min"`
	Max               [3]float64         `json:"max"`
}

var storyRegions, nativeStepReceipts = func() ([]storyRegion, map[int]string) {
	var catalog struct {
		Schema             string         `json:"schema"`
		NativeStepReceipts map[int]string `json:"nativeStepReceipts"`
		Regions            []storyRegion  `json:"regions"`
	}
	if err := json.Unmarshal(storyRegionsJSON, &catalog); err != nil {
		panic(err)
	}
	if catalog.Schema != "new-yokosuka-story-regions-v1" {
		panic("unsupported story region schema")
	}
	seen := map[string]bool{}
	for _, region := range catalog.Regions {
		if region.ID == "" || region.Area == "" || region.Actor == "" || seen[region.ID] {
			panic("invalid or duplicate authored story region")
		}
		seen[region.ID] = true
		for axis := 0; axis < 3; axis++ {
			if !finite(region.Min[axis]) || !finite(region.Max[axis]) || region.Min[axis] >= region.Max[axis] {
				panic(fmt.Sprintf("invalid bounds for story region %s", region.ID))
			}
		}
	}
	return catalog.Regions, catalog.NativeStepReceipts
}()

// Authored regions use browser world coordinates, unlike the mirrored native
// interaction records. The client only requests evaluation; this position is
// the presence already accepted by the server, not coordinates in the request.
func addStoryActorBounds(result map[string]map[string]bool, worldID, area, actor string, x, y, z, yaw float64) {
	for _, region := range storyRegions {
		if region.Area != area || region.Actor != actor {
			continue
		}
		// Scripts are selected by native area, which can span several browser
		// worlds. A catalogued sibling-world region is known to be outside,
		// rather than missing authoritative data for the candidate guard.
		inside := region.WorldID == "" || region.WorldID == worldID
		if strip := region.NativeStreetStrip; strip != nil {
			// The native SH-4 multiplies and adds separately at single precision.
			nx, nz := float32(-x), float32(z)
			lower := float32(nx*strip[1]) + strip[2]
			upper := float32(nx*strip[3]) + strip[4]
			inside = inside && nz < strip[0] && nz > lower && nz < upper
		} else if region.NativeHeightOnly {
			// MS8S compares AKIR's native float32 Y independently of X/Z.
			height := float64(float32(y))
			inside = inside && height >= region.Min[1] && height <= region.Max[1]
		} else {
			for axis, value := range [3]float64{x, y, z} {
				if region.NativeFloatBounds {
					value = float64(float32(value))
				}
				if axis != 1 || !region.HorizontalOnly {
					inside = inside && value >= region.Min[axis] && value <= region.Max[axis]
				}
			}
		}
		if inside && region.NativeFacingRange != nil {
			start, end := region.NativeFacingRange[0], region.NativeFacingRange[1]
			facing := worldYawToNativeRaw(yaw)
			if start <= end {
				inside = finite(yaw) && facing >= start && facing <= end
			} else {
				inside = finite(yaw) && (facing >= start || facing <= end)
			}
		}
		if inside && region.NativeApproach != nil {
			inside = region.NativeApproach.contains(x, y, z, yaw)
		}
		if result[actor] == nil {
			result[actor] = map[string]bool{}
		}
		result[actor][region.ID] = inside
	}
}
