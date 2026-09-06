package realtime

import (
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/protocol"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestExplicitChatIsNotBroadcastSavedOrBridged(t *testing.T) {
	rig := newTestRig(t, 10)
	saver := &recordingChatSaver{}
	rig.hub.SetChatMessageSaver(saver)
	bridged := 0
	rig.hub.SetPublicChatSink(func(string, string) { bridged++ })
	conn, _ := rig.connect(t)
	sendPresence(t, conn, "dobuita", 1, nil, 0)
	var snapshot protocol.Snapshot
	readJSON(t, conn, &snapshot)
	if err := conn.WriteJSON(protocol.ChatRequest{Header: protocol.NewHeader(protocol.TypeChat), Text: "suck cok"}); err != nil {
		t.Fatal(err)
	}
	var rejection protocol.ChatRejected
	readJSON(t, conn, &rejection)
	if rejection.Type != protocol.TypeChatRejected {
		t.Fatalf("message was not rejected: %+v", rejection)
	}
	if len(saver.messages) != 0 || bridged != 0 {
		t.Fatal("rejected message escaped into public history or bridge")
	}
	if err := rig.hub.BroadcastExternalChat("Friendly", "suck cok"); err == nil {
		t.Fatal("external explicit message accepted")
	}
	if err := rig.hub.BroadcastExternalChat("Creampiedmysister", "hello"); err == nil {
		t.Fatal("external offensive name accepted")
	}
}

func TestWelcomeFiltersOldChatWithoutChangingOrdinaryMessages(t *testing.T) {
	rig := newTestRig(t, 10)
	rig.hub.SetChatMessageSaver(&recordingChatSaver{history: []store.ChatMessageLog{
		{PlayerID: "one", PlayerName: "Nice", Text: "suck cok", SentAt: time.Now()},
		{PlayerID: "two", PlayerName: "Creampiedmysister", Text: "hello :) load the map", SentAt: time.Now()},
	}})
	_, welcome := rig.connect(t)
	if len(welcome.ChatHistory) != 1 || welcome.ChatHistory[0].Text != "hello :) load the map" || welcome.ChatHistory[0].Name != "Player" {
		t.Fatalf("unexpected history: %+v", welcome.ChatHistory)
	}
}
