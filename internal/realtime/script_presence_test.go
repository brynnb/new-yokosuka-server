package realtime

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/protocol"
	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptevent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/gorilla/websocket"
)

type scriptPresenceRecorder struct {
	fakeScriptEventEngine
	bounds chan bool
}

func (r *scriptPresenceRecorder) Start(_ context.Context, _, _ int64, _ scriptcontent.TriggerSelector, facts scriptevent.WorldFacts) (scriptevent.Yield, error) {
	r.bounds <- facts.ActorBounds["AKIR"]["s1.jhd0.first-dojo.entrance"]
	return scriptevent.Yield{RunID: 1, RuntimeEvent: scriptruntime.Event{Type: "declined"}}, nil
}

func TestScriptEntryUsesLatestValidatedPresenceInThrottledBurst(t *testing.T) {
	for _, tc := range []struct {
		name     string
		movement string
		inside   bool
	}{{"walk into the dojo", "walk", true}, {"invalid final pose", "unknown", false}} {
		t.Run(tc.name, func(t *testing.T) {
			engine := &scriptPresenceRecorder{bounds: make(chan bool, 1)}
			hub, client := scriptEventTestHub(t, engine)
			hub.SetScriptEngine(engine, map[string]string{"JHD0": "exterior"})
			pose := protocol.Presence{Header: protocol.NewHeader(protocol.TypePresence), WorldID: "exterior", AvatarID: "ryo", Sequence: 1, X: 4.6, Y: .96, Z: -17, Movement: "idle"}
			if !hub.HandlePresence(client, pose) {
				t.Fatal("outside pose rejected")
			}
			queued := make(chan struct{})
			upgrader := websocket.Upgrader{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				conn, err := upgrader.Upgrade(w, r, nil)
				if err != nil {
					return
				}
				defer conn.Close()
				client.conn = conn
				<-queued
				client.presenceTokens = 0
				client.presenceLast = time.Now()
				client.readPump()
			}))
			defer server.Close()
			ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
			if err != nil {
				t.Fatal(err)
			}
			defer ws.Close()
			// Simulate a socket backlog left by a slow room-entry script. The last
			// pose changes the spatial answer, and must pass normal validation.
			var writeErr error
			for pose.Sequence = 2; pose.Sequence <= 8; pose.Sequence++ {
				if pose.Sequence == 8 {
					pose.Z, pose.Movement = -20, tc.movement
				}
				if writeErr = ws.WriteJSON(pose); writeErr != nil {
					break
				}
			}
			if writeErr == nil {
				writeErr = ws.WriteJSON(protocol.ScriptEventStartRequest{Header: protocol.NewHeader(protocol.TypeScriptEventStart), RequestID: "dojo_entry", Kind: "enter"})
			}
			close(queued)
			if writeErr != nil {
				t.Fatal(writeErr)
			}
			select {
			case got := <-engine.bounds:
				if got != tc.inside {
					t.Fatalf("server evaluated dojo bounds as %t, want %t", got, tc.inside)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("entry did not reach the engine")
			}
		})
	}
}
