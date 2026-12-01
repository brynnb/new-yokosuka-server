package npc

import (
	"encoding/json"
	"testing"

	"github.com/brynnb/new-yokosuka-server/internal/npcdata"
)

func TestOp16SubordinateStreamSeatedMotions(t *testing.T) {
	rawOp := json.RawMessage(`{
		"operation": 22,
		"fileOffset": "0x1000",
		"activationSecond": 3600,
		"minimumDelaySeconds": 0,
		"waitingPlacement": {"position": [1.5, 0, -2.5]},
		"subordinateStream": {
			"operations": [
				{"operation": 45, "objectCode": "COUCH"},
				{"operation": 26, "motionStateId": 33312},
				{"operation": 7, "durationSeconds": 600},
				{"operation": 26, "motionStateId": 33315}
			]
		}
	}`)
	actor := npcdata.Actor{
		InstanceID:                "TEST:subordinate",
		ActorCode:                 "YONG",
		ModelCode:                 "YNG_L",
		DefaultScheduleVariantID:  "v1",
		NativeDefaultMotionStateID: 33282,
		ScheduleVariants: []npcdata.ScheduleVariant{{
			ScheduleVariantID: "v1",
			Journeys: []npcdata.Journey{{
				StartSecond: 0,
				Areas:       []string{"DBYO"},
				Operations: []npcdata.Operation{
					{Code: 8, FileOffset: "0x0ff0", Payload: json.RawMessage(`{"operation":8,"area":"DBYO"}`)},
					{Code: 22, FileOffset: "0x1000", Payload: rawOp},
				},
			}},
		}},
	}

	interp := NewInterpreter(map[string]string{"DBYO": "dbyo"})
	state1, err := interp.Evaluate(actor, 300)
	if err != nil {
		t.Fatalf("evaluate at t=300: %v", err)
	}
	if state1.Mode != ModeWaiting {
		t.Fatalf("expected ModeWaiting, got %v", state1.Mode)
	}
	if state1.MotionStateID != 33312 {
		t.Fatalf("expected initial seated motion 33312, got %d", state1.MotionStateID)
	}

	state2, err := interp.Evaluate(actor, 900)
	if err != nil {
		t.Fatalf("evaluate at t=900: %v", err)
	}
	if state2.MotionStateID != 33315 {
		t.Fatalf("expected post-timer seated motion 33315, got %d", state2.MotionStateID)
	}
}
