package scriptevent

import (
	"math"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
)

func TestNavigationIntentAndVisionBoundaries(t *testing.T) {
	for _, i := range []*scriptruntime.NavigationIntent{nil, {Sequence: 0}, {Sequence: 1, MoveX: math.NaN()}, {Sequence: 1, MoveZ: math.Inf(1)}, {Sequence: 1, MoveX: 2}} {
		if ValidateNavigationIntent(i) {
			t.Fatal("invalid movement accepted", i)
		}
	}
	if !ValidateNavigationIntent(&scriptruntime.NavigationIntent{Sequence: 1, MoveX: .5, Hide: true}) {
		t.Fatal("bounded intent rejected")
	}
	wall := []navWall{{{-1, 0}, {1, 0}}}
	if !navSightBlocked(navPoint{0, -1}, navPoint{0, 1}, wall) || navSightBlocked(navPoint{2, -1}, navPoint{2, 1}, wall) {
		t.Fatal("vision does not respect an actual wall")
	}
}

func TestNavigationCannotTunnelSkipReplayOrWinFromAfar(t *testing.T) {
	a := &navigationAttempt{definition: navigationDefinition{Bounds: [4]float64{-5, 5, -5, 5}, Radius: .28, Speed: 2, SprintSpeed: 3, UseRadius: 1, TimeoutMs: 10000, DetectionMs: 500, Walls: []navWall{{{0, -5}, {0, 5}}}, Goal: [3]float64{3, 0, 0}}, player: NavigationActorView{Tag: "AKIR", X: -1}}
	now := time.Unix(1000, 0)
	a.respond(scriptruntime.Input{Type: "challengeReady"}, now)
	for seq := int64(1); seq < 30; seq++ {
		now = now.Add(100 * time.Millisecond)
		result, err := a.respond(scriptruntime.Input{Type: "challengeMove", Navigation: &scriptruntime.NavigationIntent{Sequence: seq, MoveX: 1, Use: true}}, now)
		if err != nil || result != "" {
			t.Fatal("wall bypass or distant success", result, err)
		}
	}
	if a.player.X > -.279 {
		t.Fatal("tunneled through wall", a.player.X)
	}
	last := a.lastInput
	a.respond(scriptruntime.Input{Type: "challengeMove", Navigation: &scriptruntime.NavigationIntent{Sequence: 1}}, now)
	if !a.lastInput.Equal(last) {
		t.Fatal("replay renewed input lease")
	}
	result, _ := a.respond(scriptruntime.Continue(), now.Add(4*time.Second))
	if result != "interrupted" {
		t.Fatal("missing input was treated as success/capture", result)
	}
}

func TestNavigationPatrolDetectsVisiblePlayerButNotThroughWalls(t *testing.T) {
	fixture := func(walls []navWall) *navigationAttempt {
		a := &navigationAttempt{definition: navigationDefinition{Bounds: [4]float64{-5, 5, -5, 5}, Radius: .28, Speed: 2, SprintSpeed: 3, TimeoutMs: 10000, DetectionMs: 550, ViewDistance: 9, HideViewDistance: 4, ViewAngle: 100, Walls: walls, Guards: []navigationGuard{{Tag: "GUAR", Route: []navPoint{{-2, -1}, {2, -1}}, Speed: 1}}}, player: NavigationActorView{Tag: "AKIR", X: 0, Z: -1}}
		a.updateGuards()
		return a
	}
	for _, blocked := range []bool{false, true} {
		walls := []navWall{{{-5, -5}, {5, -5}}}
		if blocked {
			walls = append(walls, navWall{{-1, -2}, {-1, 0}})
		}
		a := fixture(walls)
		now := time.Unix(1000, 0)
		a.respond(scriptruntime.Input{Type: "challengeReady"}, now)
		for seq := int64(1); seq <= 7; seq++ {
			now = now.Add(100 * time.Millisecond)
			a.respond(scriptruntime.Input{Type: "challengeMove", Navigation: &scriptruntime.NavigationIntent{Sequence: seq}}, now)
		}
		if blocked && a.result != "" || !blocked && a.result != "failure" {
			t.Fatal("incorrect wall/vision detection", blocked, a.result)
		}
	}
}

func TestOriginalDistrictCanBeNavigatedWithCoverAndDoorUse(t *testing.T) {
	a, err := newNavigation("s1.mksg.patrols")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(10000, 0)
	a.respond(scriptruntime.Input{Type: "challengeReady"}, now)
	sequence := int64(0)
	step := func(x, z float64, hide, sprint, use bool) {
		t.Helper()
		sequence++
		now = now.Add(50 * time.Millisecond)
		result, e := a.respond(scriptruntime.Input{Type: "challengeMove", Navigation: &scriptruntime.NavigationIntent{Sequence: sequence, MoveX: x, MoveZ: z, Hide: hide, Sprint: sprint, Use: use}}, now)
		if e != nil || result != "" && !use {
			t.Fatalf("navigation stopped at %.2f,%.2f t=%.2f: %s %v", a.player.X, a.player.Z, a.elapsed, result, e)
		}
	}
	walk := func(x, z float64, sprint bool) {
		t.Helper()
		for n := 0; n < 1200 && math.Hypot(x-a.player.X, z-a.player.Z) > .15; n++ {
			dx, dz := x-a.player.X, z-a.player.Z
			length := math.Max(1, math.Hypot(dx, dz))
			step(dx/length, dz/length, false, sprint, false)
		}
		if math.Hypot(x-a.player.X, z-a.player.Z) > .2 {
			t.Fatal("blocked intended route", a.player, x, z)
		}
	}
	step(0, 0, false, false, true)
	if a.result != "" {
		t.Fatal("used distant door")
	}
	walk(17, -23.5, false)
	walk(26, -23.5, false)
	walk(23.1, -32.5, false)
	if !a.nearCover() {
		t.Fatal("intended cover is not near a real wall")
	}
	for n := 0; n < 600 && a.guards[1].Z < a.player.Z+1; n++ {
		step(0, 0, true, false, false)
	}
	if a.guards[1].Z < a.player.Z+1 {
		t.Fatal("patrol never passed cover")
	}
	walk(26, -51.8, true)
	walk(24, -55.8, true)
	walk(22.9, -60.5, true)
	if a.result != "" || !a.nearGoal() {
		t.Fatal("route did not reach door", a.result, a.player)
	}
	step(0, 0, false, false, true)
	if a.result != "success" {
		t.Fatal("actual nearby door use did not win", a.result)
	}
}
