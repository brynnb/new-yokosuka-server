package realtime

import (
	"github.com/brynnb/new-yokosuka-server/internal/ippolicy"
	"github.com/brynnb/new-yokosuka-server/internal/protocol"
	"github.com/brynnb/new-yokosuka-server/internal/store"
	"github.com/gorilla/websocket"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestSilentIPChatAndPublicIdentity(t *testing.T) {
	testIPChat(t, false, false, false)
}
func TestSilentAccountChatAndPublicIdentity(t *testing.T) {
	testIPChat(t, false, true, false)
}
func TestAutomaticIPBlockContainsTriggeringMessage(t *testing.T) {
	testIPChat(t, true, false, false)
}
func TestCloudflareAutomaticIPBlockIsPerVisitor(t *testing.T) {
	testIPChat(t, true, false, true)
}
func testIPChat(t *testing.T, automatic, account, cloudflare bool) {
	rig := newTestRig(t, 10)
	policy, _ := ippolicy.New(ippolicy.Config{SilentChat: []string{"192.0.2.1"}})
	if account {
		policy, _ = ippolicy.New(ippolicy.Config{SilentAccounts: []int64{1}})
	}
	if automatic {
		policy, _ = ippolicy.New(ippolicy.Config{})
		if err := policy.LoadState(filepath.Join(t.TempDir(), "ips.json")); err != nil {
			t.Fatal(err)
		}
	}
	rig.hub.SetIPPolicy(policy)
	saver := &recordingChatSaver{}
	rig.hub.SetChatMessageSaver(saver)
	bridged := 0
	rig.hub.SetPublicChatSink(func(string, string) { bridged++ })
	proxy, _ := ippolicy.NewCloudflareProxy("172.64.0.0/13")
	server := httptest.NewServer(proxy.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip, name, id := "192.0.2.1", "Original Name", int64(1)
		if r.URL.Query().Get("peer") == "1" {
			ip, name, id = "192.0.2.2", "Other Player", 2
		}
		if cloudflare {
			ip = ippolicy.RemoteIP(r)
		}
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		client, err := rig.hub.Register(conn, ConnectionMetadata{RemoteIP: ip, AccountID: id, Character: &store.Character{ID: id, Name: name, AvatarKey: "ryo", WorldID: "dobuita"}})
		if err != nil {
			conn.Close()
			return
		}
		go client.writePump()
		client.readPump()
	})))
	defer server.Close()
	connect := func(query string) (*websocket.Conn, protocol.Welcome) {
		headers := http.Header{}
		if cloudflare {
			headers.Set("X-Forwarded-For", "172.64.192.1")
			client := "192.0.2.1"
			if query != "" {
				client = "192.0.2.2"
			}
			headers.Set("CF-Connecting-IP", client)
		}
		conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+query, headers)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.Close() })
		var welcome protocol.Welcome
		readJSON(t, conn, &welcome)
		return conn, welcome
	}
	actor, welcome := connect("")
	if welcome.Self.Name != "Original Name" || welcome.Character.Name != "Original Name" {
		t.Fatal("self identity changed")
	}
	sendPresence(t, actor, "dobuita", 1, nil, 0)
	var snapshot protocol.Snapshot
	readJSON(t, actor, &snapshot)
	peer, _ := connect("?peer=1")
	sendPresence(t, peer, "dobuita", 1, nil, 0)
	readJSON(t, peer, &snapshot)
	rig.hub.mu.RLock()
	masked := rig.hub.clients[welcome.Self.ID].publicName()
	rig.hub.mu.RUnlock()
	if !automatic && (!strings.HasPrefix(masked, "Guest") || masked == "Original Name") {
		t.Fatal("identity not masked")
	}
	found := false
	for _, player := range snapshot.Players {
		if player.ID == welcome.Self.ID {
			found = true
			if player.Name != masked {
				t.Fatal("real name leaked in peer snapshot")
			}
		}
	}
	if !found {
		t.Fatal("peer cannot see masked character")
	}
	// Explicit content and repeated messages must receive ordinary self-only echoes,
	// never the moderation or rate-limit rejection used for unblocked players.
	for i := 0; i < 5; i++ {
		actor.WriteJSON(protocol.ChatRequest{Header: protocol.NewHeader(protocol.TypeChat), Text: "suck cok"})
		for {
			var msg struct {
				Type    string               `json:"type"`
				Message protocol.ChatMessage `json:"message"`
			}
			readJSON(t, actor, &msg)
			if msg.Type == protocol.TypeChatRejected {
				t.Fatal("silent mode disclosed rejection")
			}
			if msg.Type == protocol.TypeChat {
				if msg.Message.Name != "Original Name" || msg.Message.Text != "suck cok" {
					t.Fatal("incorrect self echo")
				}
				break
			}
		}
	}
	if automatic {
		if cloudflare && policy.Match("172.64.192.1") != ippolicy.Allow {
			t.Fatal("shared Cloudflare edge was blocked")
		}
		if policy.Match("192.0.2.1") != ippolicy.SilentChat {
			t.Fatal("IP not blocked")
		}
		rig.hub.mu.RLock()
		masked = rig.hub.clients[welcome.Self.ID].publicName()
		rig.hub.mu.RUnlock()
		if !strings.HasPrefix(masked, "Guest") {
			t.Fatal("dynamic alias missing")
		}
	}
	peer.WriteJSON(protocol.ChatRequest{Header: protocol.NewHeader(protocol.TypeChat), Text: "hello"})
	aliasUpdated := !automatic
	for {
		var msg struct {
			Type    string               `json:"type"`
			Message protocol.ChatMessage `json:"message"`
			Player  protocol.PlayerState `json:"player"`
		}
		readJSON(t, peer, &msg)
		if msg.Type == protocol.TypePlayerState && msg.Player.ID == welcome.Self.ID && msg.Player.Name == masked {
			aliasUpdated = true
		}
		if msg.Type == protocol.TypeChat {
			if msg.Message.Text != "hello" {
				t.Fatal("silent chat leaked to peer")
			}
			break
		}
	}
	if !aliasUpdated {
		t.Fatal("connected peer did not receive immediate guest alias")
	}
	if len(saver.messages) != 1 || saver.messages[0].Text != "hello" || bridged != 1 {
		t.Fatal("silent chat was persisted or bridged")
	}
}
