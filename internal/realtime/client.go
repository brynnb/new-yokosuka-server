package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"sync"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/npc"
	"github.com/brynnb/new-yokosuka-server/internal/protocol"
	"github.com/brynnb/new-yokosuka-server/internal/store"
	"github.com/brynnb/new-yokosuka-server/internal/worldstate"
	"github.com/gorilla/websocket"
)

const (
	presenceUpdatesPerSecond  = 20
	lightyearInputsPerSecond  = 80
	lightyearPingsPerSecond   = 20
	maxInboundMessageSize     = 4096
	writeWait                 = 10 * time.Second
	pongWait                  = 60 * time.Second
	pingPeriod                = 20 * time.Second
)

type Client struct {
	playMode              string
	modeRevision          int64
	storyClock            *worldstate.Clock
	storyNPCs             *npc.Engine
	lastLocation          store.Location
	lastStoryClockPublish int64
	storyDialogueRevision uint64
	storyTimeRevision     int64
	hub                   *Hub
	conn                  *websocket.Conn
	id                    string
	name                  string
	selfName              string
	silentChat            bool
	guestName             string
	// This is connection-scoped and deliberately survives map/room changes.
	announcedInitialEntry  bool
	connectedAt            time.Time
	remoteIP               string
	userAgent              string
	send                   chan []byte
	replace                chan []byte
	done                   chan struct{}
	closeOnce              sync.Once
	rateMu                 sync.Mutex
	presenceTokens         float64
	presenceLast           time.Time
	lyInputTokens          float64
	lyInputLast            time.Time
	lyPingTokens           float64
	lyPingLast             time.Time
	acceptedChatTimes      []time.Time
	forkliftSoundTimes     []time.Time
	lastVendingAt          time.Time
	lastDiagnosticAt       time.Time
	accountID              int64
	accountType            string
	characterID            int64
	avatarID               string
	initialWorldID         string
	persistent             bool
	inventory              []store.InventoryItem
	scriptMu               sync.Mutex
	activeScriptRun        int64
	automaticScriptWorldID string
	locationMu             sync.Mutex
	currentWorldID         string
	flushMu                sync.Mutex
	dirtyLocation          *store.Location
	locationVersion        uint64
	scriptLocationRevision int64
	storyArrival           *store.Location
	lastPlaytimeSave       time.Time
}

func newClient(
	hub *Hub,
	conn *websocket.Conn,
	id string,
	name string,
	connection ConnectionMetadata,
) *Client {
	now := time.Now()
	client := &Client{
		hub:              hub,
		conn:             conn,
		id:               id,
		name:             name,
		selfName:         name,
		silentChat:       connection.SilentChat,
		connectedAt:      now,
		remoteIP:         connection.RemoteIP,
		userAgent:        connection.UserAgent,
		send:             make(chan []byte, 512),
		replace:          make(chan []byte, 1),
		done:             make(chan struct{}),
		presenceTokens:   5,
		presenceLast:     now,
		lyInputTokens:    20,
		lyInputLast:      now,
		lyPingTokens:     5,
		lyPingLast:       now,
		lastPlaytimeSave: now,
	}
	if connection.Character != nil {
		if connection.SilentChat {
			client.selfName = connection.Character.Name
		}
		client.accountID = connection.AccountID
		client.accountType = connection.AccountType
		client.characterID = connection.Character.ID
		client.avatarID = connection.Character.EffectiveAvatar()
		client.playMode = connection.Character.PlayMode
		client.modeRevision = connection.Character.ModeRevision
		client.lastLocation = store.Location{WorldID: connection.Character.WorldID,
			X: connection.Character.X, Y: connection.Character.Y, Z: connection.Character.Z, Yaw: connection.Character.Yaw}
		client.scriptLocationRevision = connection.Character.ScriptStateRevision
		if client.playMode == store.StoryMode {
			client.storyClock = worldstate.NewPersonalClock(time.UnixMilli(connection.Character.StoryTimeMs))
			if hub.npcs != nil {
				client.storyNPCs = hub.npcs.Fork()
				if connection.DialogueState != nil {
					client.storyNPCs.SetStoryFlags(connection.DialogueState.State.Banks.Bank2)
					client.storyDialogueRevision = connection.DialogueState.Revision
				}
			}
		}
		client.initialWorldID = connection.Character.WorldID
		client.currentWorldID = connection.Character.WorldID
		client.persistent = true
		client.inventory = append([]store.InventoryItem(nil), connection.Inventory...)
	}
	return client
}

func (c *Client) markLocation(location store.Location) {
	if !c.persistent {
		return
	}
	c.locationMu.Lock()
	if c.storyArrival != nil {
		if location.WorldID != c.storyArrival.WorldID {
			c.locationMu.Unlock()
			return
		}
		location = *c.storyArrival
		c.storyArrival = nil
	}
	worldChanged := c.currentWorldID != location.WorldID
	c.currentWorldID = location.WorldID
	c.dirtyLocation = &location
	c.lastLocation = location
	c.locationVersion++
	c.locationMu.Unlock()
	if worldChanged {
		c.scriptMu.Lock()
		c.automaticScriptWorldID = ""
		c.scriptMu.Unlock()
	}
}

func (c *Client) worldID() string {
	c.locationMu.Lock()
	defer c.locationMu.Unlock()
	return c.currentWorldID
}

func (c *Client) scriptRun() int64 {
	c.scriptMu.Lock()
	defer c.scriptMu.Unlock()
	return c.activeScriptRun
}

func (c *Client) allowDiagnostic(now time.Time) bool {
	c.rateMu.Lock()
	defer c.rateMu.Unlock()
	if !c.lastDiagnosticAt.IsZero() && now.Sub(c.lastDiagnosticAt) < time.Second {
		return false
	}
	c.lastDiagnosticAt = now
	return true
}

func (c *Client) setScriptRun(runID int64) bool {
	c.scriptMu.Lock()
	defer c.scriptMu.Unlock()
	previous := c.activeScriptRun
	c.activeScriptRun = runID
	if c.storyClock != nil {
		if previous == 0 && runID != 0 {
			c.storyClock.Pause()
		}
		if previous != 0 && runID == 0 {
			c.storyClock.Resume()
		}
	}
	return c.storyClock != nil && (previous == 0) != (runID == 0)
}

func (c *Client) claimAutomaticScriptDispatch(worldID string) bool {
	c.scriptMu.Lock()
	defer c.scriptMu.Unlock()
	if worldID == "" || c.automaticScriptWorldID == worldID {
		return false
	}
	c.automaticScriptWorldID = worldID
	return true
}

func (c *Client) flushLocation(ctx context.Context, saver LocationSaver) error {
	if !c.persistent || saver == nil {
		return nil
	}
	c.flushMu.Lock()
	defer c.flushMu.Unlock()
	c.locationMu.Lock()
	if c.dirtyLocation == nil && c.storyClock == nil {
		c.locationMu.Unlock()
		return nil
	}
	location := c.lastLocation
	if c.dirtyLocation != nil {
		location = *c.dirtyLocation
	}
	location.ModeRevision = c.modeRevision
	revision := c.scriptLocationRevision
	location.ScriptStateRevision = &revision
	if c.storyClock != nil {
		location.StoryTimeMs = c.storyClock.Snapshot().GameTimeMs
	}
	version := c.locationVersion
	playtime := time.Since(c.lastPlaytimeSave)
	c.locationMu.Unlock()
	if err := saver.SaveLocation(ctx, c.characterID, location, playtime); err != nil {
		return err
	}
	c.locationMu.Lock()
	if c.locationVersion == version {
		c.dirtyLocation = nil
	}
	c.lastPlaytimeSave = time.Now()
	c.locationMu.Unlock()
	return nil
}

func (c *Client) ID() string {
	return c.id
}

func (c *Client) Name() string {
	c.hub.mu.RLock()
	defer c.hub.mu.RUnlock()
	return c.publicName()
}

func (c *Client) trySend(payload []byte) bool {
	select {
	case <-c.done:
		return false
	default:
	}
	select {
	case c.send <- payload:
		return true
	case <-c.done:
		return false
	default:
		return false
	}
}

func (c *Client) notifyReplacement(payload []byte) bool {
	select {
	case <-c.done:
		return false
	default:
	}
	select {
	case c.replace <- payload:
		return true
	case <-c.done:
		return false
	default:
		return false
	}
}

func (c *Client) close() {
	c.closeOnce.Do(func() {
		if c.storyClock != nil {
			c.storyClock.Pause()
		}
		close(c.done)
		if c.conn != nil {
			_ = c.conn.Close()
		}
	})
}

func (c *Client) allowPresence(now time.Time) bool {
	c.rateMu.Lock()
	defer c.rateMu.Unlock()
	elapsed := now.Sub(c.presenceLast).Seconds()
	c.presenceLast = now
	c.presenceTokens += elapsed * presenceUpdatesPerSecond
	if c.presenceTokens > 5 {
		c.presenceTokens = 5
	}
	if c.presenceTokens < 1 {
		return false
	}
	c.presenceTokens--
	return true
}

func (c *Client) allowLightyearInput(now time.Time) bool {
	c.rateMu.Lock()
	defer c.rateMu.Unlock()
	elapsed := now.Sub(c.lyInputLast).Seconds()
	c.lyInputLast = now
	c.lyInputTokens += elapsed * lightyearInputsPerSecond
	if c.lyInputTokens > 20 {
		c.lyInputTokens = 20
	}
	if c.lyInputTokens < 1 {
		return false
	}
	c.lyInputTokens--
	return true
}

func (c *Client) allowLightyearPing(now time.Time) bool {
	c.rateMu.Lock()
	defer c.rateMu.Unlock()
	elapsed := now.Sub(c.lyPingLast).Seconds()
	c.lyPingLast = now
	c.lyPingTokens += elapsed * lightyearPingsPerSecond
	if c.lyPingTokens > 5 {
		c.lyPingTokens = 5
	}
	if c.lyPingTokens < 1 {
		return false
	}
	c.lyPingTokens--
	return true
}

// A synchronous script lookup can leave several seconds of ordered movement
// queued on the socket. Once it finishes, the regular rate limiter coalesces
// that burst. Spend a normal presence token on the latest pose before an
// immediately following positional interaction takes its authoritative snapshot.
func (c *Client) applyPendingScriptPresence(pose *protocol.Presence) {
	if !c.allowPresence(time.Now()) {
		timer := time.NewTimer(time.Second / presenceUpdatesPerSecond)
		defer timer.Stop()
		select {
		case <-c.done:
			return
		case <-timer.C:
		}
		if !c.allowPresence(time.Now()) {
			return
		}
	}
	c.hub.HandlePresence(c, *pose)
}

func (c *Client) allowChat(now time.Time) (bool, string) {
	c.rateMu.Lock()
	defer c.rateMu.Unlock()
	minuteCutoff := now.Add(-time.Minute)
	kept := c.acceptedChatTimes[:0]
	for _, sentAt := range c.acceptedChatTimes {
		if sentAt.After(minuteCutoff) {
			kept = append(kept, sentAt)
		}
	}
	c.acceptedChatTimes = kept
	if len(c.acceptedChatTimes) >= 15 {
		return false, "You may send at most 15 messages per minute."
	}
	burstCutoff := now.Add(-10 * time.Second)
	burstCount := 0
	for _, sentAt := range c.acceptedChatTimes {
		if sentAt.After(burstCutoff) {
			burstCount++
		}
	}
	if burstCount >= 3 {
		return false, "You may send at most 3 messages every 10 seconds."
	}
	// Rejected attempts return above and never enter the accounting window.
	c.acceptedChatTimes = append(c.acceptedChatTimes, now)
	return true, ""
}

func (c *Client) allowVending(now time.Time) bool {
	c.rateMu.Lock()
	defer c.rateMu.Unlock()
	if !c.lastVendingAt.IsZero() &&
		now.Sub(c.lastVendingAt) < time.Second {
		return false
	}
	c.lastVendingAt = now
	return true
}

func (c *Client) allowForkliftSound(now time.Time) bool {
	c.rateMu.Lock()
	defer c.rateMu.Unlock()
	cutoff := now.Add(-time.Second)
	kept := c.forkliftSoundTimes[:0]
	for _, sentAt := range c.forkliftSoundTimes {
		if sentAt.After(cutoff) {
			kept = append(kept, sentAt)
		}
	}
	c.forkliftSoundTimes = kept
	if len(c.forkliftSoundTimes) >= 8 {
		return false
	}
	c.forkliftSoundTimes = append(c.forkliftSoundTimes, now)
	return true
}

func (c *Client) readPump() {
	defer c.hub.Unregister(c)
	c.conn.SetReadLimit(maxInboundMessageSize)
	_ = c.conn.SetReadDeadline(time.Now().Add(pongWait))
	c.conn.SetPongHandler(func(string) error {
		return c.conn.SetReadDeadline(time.Now().Add(pongWait))
	})

	var pendingPresence *protocol.Presence
	for {
		messageType, payload, err := c.conn.ReadMessage()
		if err != nil {
			var closeErr *websocket.CloseError
			if !errors.As(err, &closeErr) && !errors.Is(err, net.ErrClosed) {
				c.hub.logf("websocket read failed for %s: %v", c.id, err)
			}
			return
		}
		if messageType != websocket.TextMessage {
			continue
		}
		var header protocol.Header
		if err := json.Unmarshal(payload, &header); err != nil {
			continue
		}
		if header.Version != protocol.Version {
			_ = c.conn.WriteControl(
				websocket.CloseMessage,
				websocket.FormatCloseMessage(websocket.CloseProtocolError, "unsupported protocol version"),
				time.Now().Add(writeWait),
			)
			return
		}

		// A pose belongs to the same contiguous sequence of presence packets.
		// In particular it may never cross a leave or a transition.
		if header.Type != protocol.TypePresence &&
			header.Type != protocol.TypeScriptEventStart &&
			header.Type != protocol.TypeLightyearPing &&
			header.Type != protocol.TypeLightyearInput {
			pendingPresence = nil
		}
		switch header.Type {
		case protocol.TypeLightyearPing:
			var message protocol.LightyearPing
			if json.Unmarshal(payload, &message) == nil &&
				c.allowLightyearPing(time.Now()) {
				c.hub.HandleLightyearPing(c, message)
			}
		case protocol.TypeLightyearInput:
			var message protocol.LightyearInput
			if json.Unmarshal(payload, &message) == nil &&
				c.allowLightyearInput(time.Now()) {
				c.hub.HandleLightyearInput(c, message)
			}
		case protocol.TypePresence:
			var message protocol.Presence
			pendingPresence = nil
			if json.Unmarshal(payload, &message) == nil {
				if c.allowPresence(time.Now()) {
					c.hub.HandlePresence(c, message)
				} else {
					pendingPresence = &message
				}
			}
		case protocol.TypeLeaveWorld:
			c.hub.LeaveWorld(c)
		case protocol.TypeTransitionRequest:
			var message protocol.TransitionRequest
			if json.Unmarshal(payload, &message) == nil {
				c.hub.HandleTransitionRequest(c, message)
			}
		case protocol.TypeTransitionCommit:
			var message protocol.TransitionCommit
			if json.Unmarshal(payload, &message) == nil {
				c.hub.HandleTransitionCommit(c, message)
			}
		case protocol.TypePlayerDirectoryRequest:
			c.hub.SendPlayerDirectory(c)
		case protocol.TypeChat:
			var message protocol.ChatRequest
			if json.Unmarshal(payload, &message) == nil {
				if message.TargetName != "" {
					c.hub.HandleTell(c, message.TargetName, message.Text)
				} else {
					c.hub.HandleChat(c, message.Text)
				}
			}
		case protocol.TypeForkliftUpdate:
			var message protocol.ForkliftUpdate
			if json.Unmarshal(payload, &message) == nil &&
				c.allowPresence(time.Now()) {
				c.hub.HandleForkliftUpdate(c, message)
			}
		case protocol.TypeForkliftSound:
			var message protocol.ForkliftSound
			if json.Unmarshal(payload, &message) == nil &&
				c.allowForkliftSound(time.Now()) {
				c.hub.HandleForkliftSound(c, message)
			}
		case protocol.TypeForkliftSpawn:
			var message protocol.ForkliftSpawn
			if json.Unmarshal(payload, &message) == nil {
				c.hub.HandleForkliftSpawn(c, message)
			}
		case protocol.TypeCargoClaim:
			var message protocol.CargoClaim
			if json.Unmarshal(payload, &message) == nil {
				c.hub.HandleCargoClaim(c, message)
			}
		case protocol.TypeCargoUpdate:
			var message protocol.CargoUpdate
			if json.Unmarshal(payload, &message) == nil &&
				c.allowPresence(time.Now()) {
				c.hub.HandleCargoUpdate(c, message)
			}
		case protocol.TypeVendingPurchase:
			var message protocol.VendingPurchaseRequest
			if json.Unmarshal(payload, &message) == nil {
				c.hub.HandleVendingPurchase(c, message)
			}
		case protocol.TypeCapsulePurchase:
			var message protocol.CapsulePurchaseRequest
			if json.Unmarshal(payload, &message) == nil {
				c.hub.HandleCapsulePurchase(c, message)
			}
		case protocol.TypeRaffleDraw:
			var message protocol.RaffleDrawRequest
			if json.Unmarshal(payload, &message) == nil {
				c.hub.HandleRaffleDraw(c, message)
			}
		case protocol.TypeSlotSpin:
			var message protocol.SlotSpinRequest
			if json.Unmarshal(payload, &message) == nil {
				c.hub.HandleSlotSpin(c, message)
			}
		case protocol.TypeKittenCare:
			var message protocol.KittenCareRequest
			if json.Unmarshal(payload, &message) == nil {
				c.hub.HandleKittenCare(c, message)
			}
		case protocol.TypeScriptEventStart:
			var message protocol.ScriptEventStartRequest
			if json.Unmarshal(payload, &message) == nil {
				if pendingPresence != nil && (message.Kind == "enter" || message.Kind == "use") {
					c.applyPendingScriptPresence(pendingPresence)
				}
				c.hub.HandleScriptEventStart(c, message)
			}
			pendingPresence = nil
		case protocol.TypeScriptEventAdvance:
			var message protocol.ScriptEventAdvanceRequest
			if json.Unmarshal(payload, &message) == nil {
				c.hub.HandleScriptEventAdvance(c, message)
			}
		case protocol.TypeClientDiagnostic:
			var message protocol.ClientDiagnostic
			if json.Unmarshal(payload, &message) == nil &&
				c.allowDiagnostic(time.Now()) &&
				message.Scope == "native-script-activity" &&
				len(message.Payload) > 0 {
				c.hub.logf(
					"client diagnostic character %d run %d %s: %s",
					c.characterID,
					message.RunID,
					message.Scope,
					string(message.Payload),
				)
			}
		}
	}
}

func (c *Client) writePump() {
	ticker := time.NewTicker(pingPeriod)
	defer ticker.Stop()
	defer c.hub.Unregister(c)
	for {
		select {
		case payload := <-c.replace:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.TextMessage, payload); err != nil {
				return
			}
			_ = c.conn.WriteControl(
				websocket.CloseMessage,
				websocket.FormatCloseMessage(
					websocket.ClosePolicyViolation,
					"session replaced",
				),
				time.Now().Add(writeWait),
			)
			return
		case payload := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.TextMessage, payload); err != nil {
				return
			}
		case <-ticker.C:
			if err := c.conn.WriteControl(
				websocket.PingMessage,
				nil,
				time.Now().Add(writeWait),
			); err != nil {
				return
			}
		case <-c.done:
			return
		}
	}
}
