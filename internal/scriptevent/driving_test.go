package scriptevent

import (
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"math"
	"testing"
	"time"
)

func drivingFixture(t *testing.T) *drivingAttempt {
	t.Helper()
	a, e := drivingFromDefinition(drivingDefinition{ID: "test", Area: "NBIK", WorldID: "nbik", DurationMs: 120000, Player: [4]float64{0, 0, 0, 0}, MaxSpeed: 10, Acceleration: 5, Braking: 12, Drag: .5, SteeringRate: 1.2, Radius: .45,
		Checkpoints: []drivingCheckpoint{{Position: [3]float64{0, 0, 10}, Radius: 2}, {Position: [3]float64{0, 0, 20}, Radius: 2}},
		Triangles:   [][3][3]float64{{{-3, 0, -2}, {3, 0, -2}, {3, 0, 100}}, {{-3, 0, -2}, {3, 0, 100}, {-3, 0, 100}}}})
	if e != nil {
		t.Fatal(e)
	}
	return a
}
func TestDrivingIntentRejectsMalformedAndUnboundedControls(t *testing.T) {
	for _, i := range []*scriptruntime.DrivingIntent{nil, {}, {Sequence: 1, Throttle: math.NaN()}, {Sequence: 1, Brake: math.Inf(1)}, {Sequence: 1, Steering: -1.1}, {Sequence: 1, Throttle: 1.1}, {Sequence: 1, Brake: -.1}} {
		if ValidateDrivingIntent(i) {
			t.Fatal("accepted malformed controls", i)
		}
	}
	if !ValidateDrivingIntent(&scriptruntime.DrivingIntent{Sequence: 1, Throttle: 1, Brake: .3, Steering: -1}) {
		t.Fatal("rejected bounded controls")
	}
}
func TestDrivingReadyDeadlineRetryAndInputLease(t *testing.T) {
	now := time.Unix(10000, 0)
	a := drivingFixture(t)
	a.respond(scriptruntime.Input{Type: "challengePoll"}, now.Add(10*time.Minute))
	if a.ready || a.result != "" {
		t.Fatal("loading starts deadline")
	}
	a.respond(scriptruntime.Input{Type: "challengeReady"}, now)
	a.respond(scriptruntime.Input{Type: "challengeMove", Driving: &scriptruntime.DrivingIntent{Sequence: 1, Throttle: 1}}, now)
	a.respond(scriptruntime.Input{Type: "challengeReady"}, now.Add(300*time.Millisecond))
	if !a.started.Equal(now) || a.actor.Z <= 0 {
		t.Fatal("ready reset deadline or did not simulate movement")
	}
	last := a.lastInput
	a.respond(scriptruntime.Input{Type: "challengeMove", Driving: &scriptruntime.DrivingIntent{Sequence: 1, Throttle: 1}}, now.Add(500*time.Millisecond))
	if !a.lastInput.Equal(last) || a.intent.Throttle != 0 {
		t.Fatal("stale controls extended input lease")
	}
	result, _ := a.respond(scriptruntime.Input{Type: "challengePoll"}, now.Add(4*time.Second))
	if result != "interrupted" {
		t.Fatal("lost input won or remained active", result)
	}
	a = drivingFixture(t)
	a.respond(scriptruntime.Input{Type: "challengeReady"}, now)
	result, _ = a.respond(scriptruntime.Input{Type: "challengePoll"}, now.Add(120*time.Second))
	if result != "failure" || a.checkpoint != 0 {
		t.Fatal("deadline did not fail", result)
	}
	retry := drivingFixture(t)
	if retry.ready || retry.checkpoint != 0 || retry.actor.Z != 0 {
		t.Fatal("retry inherited failed attempt")
	}
}
func TestDrivingNeedsOrderedGatesAndCannotLeaveRoad(t *testing.T) {
	now := time.Unix(10000, 0)
	a := drivingFixture(t)
	a.respond(scriptruntime.Input{Type: "challengeReady"}, now)
	for seq := int64(1); seq < 100 && a.result == ""; seq++ {
		now = now.Add(100 * time.Millisecond)
		_, err := a.respond(scriptruntime.Input{Type: "challengeMove", Driving: &scriptruntime.DrivingIntent{Sequence: seq, Throttle: 1}}, now)
		if err != nil {
			t.Fatal(err)
		}
	}
	if a.result != "success" || a.checkpoint != 2 || a.actor.Z < 18 {
		t.Fatal("actual driving did not reach both gates", a.view(now), a.result)
	}
	a = drivingFixture(t)
	a.actor.Yaw = math.Pi / 2
	a.respond(scriptruntime.Input{Type: "challengeReady"}, now)
	scraped := false
	for seq := int64(1); seq < 80; seq++ {
		now = now.Add(100 * time.Millisecond)
		a.respond(scriptruntime.Input{Type: "challengeMove", Driving: &scriptruntime.DrivingIntent{Sequence: seq, Throttle: 1}}, now)
		scraped = scraped || a.scraping
	}
	if a.actor.X > 2.56 || a.result != "" || !scraped {
		t.Fatal("left original road or completed gates from elsewhere", a.view(now))
	}
	if y, ok := a.surface(0, 10, 0, 1); !ok || y != 0 {
		t.Fatal("lost road surface", y, ok)
	}
}
func TestOriginalMotorcycleRoadCanBeDrivenThroughAllGates(t *testing.T) {
	a, err := newDriving("s1.nbik.nozomi-ride")
	if err != nil {
		t.Fatal(err)
	}
	if len(a.definition.Centerline) < 100 || len(a.definition.Triangles) < 100 {
		t.Fatal("missing original road geometry")
	}
	now := time.Unix(10000, 0)
	a.respond(scriptruntime.Input{Type: "challengeReady"}, now)
	target := 1
	for seq := int64(1); seq <= 2400 && a.result == ""; seq++ {
		// The test driver supplies only controls, following the generated centre.
		for target < len(a.definition.Centerline)-1 && math.Hypot(a.definition.Centerline[target][0]-a.actor.X, a.definition.Centerline[target][2]-a.actor.Z) < 10 {
			target++
		}
		p := a.definition.Centerline[target]
		yaw := math.Atan2(p[0]-a.actor.X, p[2]-a.actor.Z)
		angle := math.Remainder(yaw-a.actor.Yaw, 2*math.Pi)
		steer := math.Max(-1, math.Min(1, angle*2))
		throttle, brake := 1.0, 0.0
		if a.speed > 10 {
			throttle = 0
		}
		if math.Abs(angle) > .3 && a.speed > 7 {
			brake = .5
		}
		now = now.Add(50 * time.Millisecond)
		_, err = a.respond(scriptruntime.Input{Type: "challengeMove", Driving: &scriptruntime.DrivingIntent{Sequence: seq, Throttle: throttle, Brake: brake, Steering: steer}}, now)
		if err != nil {
			t.Fatal(err)
		}
	}
	if a.result != "success" || a.checkpoint != len(a.definition.Checkpoints) {
		t.Fatalf("original road not driveable: result=%s view=%+v target=%d", a.result, a.view(now), target)
	}
}
