package scriptcontent

import (
	"encoding/json"
	"testing"
)

func TestStoryDestinationsIncludeReviewedS2Arrivals(t *testing.T) {
	want := map[string]struct {
		worldID string
		area    string
		scene   int
	}{
		"s2.opening.arrival-stage":          {worldID: "s2ar01", area: "AR01", scene: 1},
		"s2.aberdeen.workers-pier-arrival":  {worldID: "s2ar02", area: "AR02", scene: 1},
		"s2.wan-chai.come-over-guest-house": {worldID: "s2wsy0", area: "WSY0", scene: 1},
		"s2.wan-chai.man-mo-temple":         {worldID: "s2wb01", area: "WB01", scene: 1},
		"s2.wan-chai.da-yuan":               {worldID: "s2wta0", area: "WTA0", scene: 1},
		"s2.wan-chai.south-carmain":         {worldID: "s2wk00", area: "WK00", scene: 1},
		"s2.wan-chai.lucky-charm":           {worldID: "s2wn00", area: "WN00", scene: 1},
		"s2.wan-chai.golden-mall":           {worldID: "s2wesm", area: "WESM", scene: 1},
		"s2.wan-chai.wise-mens":             {worldID: "s2wt00", area: "WT00", scene: 1},
		"s2.wan-chai.airing-books":          {worldID: "s2d2wbbk", area: "WBBK", scene: 2},
		"s2.wan-chai.man-mo-bistro":         {worldID: "s2d2tofb", area: "TOFB", scene: 2},
		"s2.aberdeen.beverly-hills-wharf":   {worldID: "s2d2ab00", area: "AB00", scene: 2},
		"s2.aberdeen.fortunes-pier-d2":      {worldID: "s2d2ak00", area: "AK00", scene: 2},
		"s2.kowloon.arrival":                {worldID: "s2d3q100", area: "Q100", scene: 3},
		"s2.kowloon.rens-hideout":           {worldID: "s2d3qrr0", area: "QRR0", scene: 3},
		"s2.kowloon.yuans-room":             {worldID: "s2d3qedj", area: "QEDJ", scene: 3},
		"s2.kowloon.yuanda-zhu":             {worldID: "s2d3qdkj", area: "QDKJ", scene: 3},
		"s2.kowloon.yellow-head-rooftop":    {worldID: "s2d3qfrr", area: "QFRR", scene: 3},
		"s2.guilin.langhuishan":             {worldID: "s2d4krh1", area: "KRH1", scene: 4},
		"s2.guilin.path-to-bailu":           {worldID: "s2d4kww1", area: "KWW1", scene: 4},
		"s2.guilin.shenhuas-house":          {worldID: "s2d4ksh1", area: "KSH1", scene: 4},
	}
	for id, expected := range want {
		dest, err := ResolveStoryDestination(id)
		if err != nil {
			t.Fatalf("ResolveStoryDestination(%q) failed: %v", id, err)
		}
		if dest.WorldID != expected.worldID || dest.Area != expected.area || dest.Scene != expected.scene {
			t.Fatalf("destination %q = %+v, want worldId=%q area=%q scene=%d", id, dest, expected.worldID, expected.area, expected.scene)
		}
	}
}

func TestStoryDestinationValidationSupportsS1AndS2Discs1To4(t *testing.T) {
	encode := func(rows []StoryDestination) []byte {
		b, err := json.Marshal(map[string]any{"schema": "new-yokosuka-story-travel-v1", "destinations": rows})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}

	valid := []StoryDestination{
		{ID: "s1.harbor.test", WorldID: "mfsy", Area: "MFSY", Scene: 1},
		{ID: "s2.aberdeen.test", WorldID: "s2ar02", Area: "AR02", Scene: 1},
		{ID: "s2.kowloon.test", WorldID: "s2wk00", Area: "WK00", Scene: 3},
		{ID: "s2.guilin.test", WorldID: "s2gl00", Area: "GL00", Scene: 4},
	}
	if _, err := parseStoryDestinations(encode(valid)); err != nil {
		t.Fatalf("valid S1/S2 catalog rejected: %v", err)
	}

	invalid := []StoryDestination{
		{ID: "s3.bailu.test", WorldID: "s3bl00", Area: "BL00", Scene: 1},
		{ID: "s2.bad.scene-zero", WorldID: "s2ar01", Area: "AR01", Scene: 0},
		{ID: "s2.bad.scene-five", WorldID: "s2ar01", Area: "AR01", Scene: 5},
	}
	for _, row := range invalid {
		if _, err := parseStoryDestinations(encode([]StoryDestination{row})); err == nil {
			t.Fatalf("invalid S2 destination accepted: %+v", row)
		}
	}
}
