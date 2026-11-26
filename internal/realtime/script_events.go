package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/protocol"
	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptevent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

const scriptEventRequestTimeout = 10 * time.Second

var scriptEventRequestIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{7,79}$`)

type ScriptEventEngine interface {
	Start(context.Context, int64, int64, scriptcontent.TriggerSelector, scriptevent.WorldFacts) (scriptevent.Yield, error)
	Advance(context.Context, int64, int64, int64, scriptruntime.Input) (scriptevent.Yield, error)
}

func (h *Hub) SetScriptEngine(engine ScriptEventEngine, areaWorlds map[string]string) {
	inverse := make(map[string]string, len(areaWorlds))
	add := func(area, worldID string) {
		if existing, found := inverse[worldID]; found && existing != area {
			// An ambiguous browser world cannot safely select a native-area trigger.
			inverse[worldID] = ""
			return
		}
		inverse[worldID] = area
	}
	for area, worldID := range areaWorlds {
		add(area, worldID)
	}
	// Reviewed Story rooms may have no ambient NPCs. Derive their routing from
	// the same destination catalog that authorizes settlement, not a second
	// hardcoded room map or a browser-supplied native area.
	destinations, err := scriptcontent.StoryDestinations()
	if err != nil {
		panic(err)
	}
	for _, destination := range destinations {
		if _, ok := validWorlds[destination.WorldID]; !ok {
			panic("Story destination refers to an unregistered world: " + destination.WorldID)
		}
		add(destination.Area, destination.WorldID)
	}
	h.mu.Lock()
	h.scriptEvents = engine
	h.nativeAreaForWorld = inverse
	h.mu.Unlock()
}

// Publish transitions before their yield so every calendar consumer stops or
// resumes together. Waiting for a periodic snapshot leaves the HUD advancing
// during scenes, and a calendar pause must never freeze wall-clock deadlines.
func (h *Hub) setScriptRun(client *Client, runID int64) {
	if client.setScriptRun(runID) {
		h.sendOne(client, protocol.WorldStateEvent{
			Header: protocol.NewHeader(protocol.TypeWorldState), WorldState: client.worldState(),
		})
	}
}

func (h *Hub) sendScriptYield(client *Client, requestID string, yield scriptevent.Yield) bool {
	var combat json.RawMessage
	if yield.Combat != nil {
		encoded, err := json.Marshal(yield.Combat)
		if err != nil {
			return false
		}
		combat = encoded
	}
	var challenge json.RawMessage
	if yield.Challenge != nil {
		encoded, err := json.Marshal(yield.Challenge)
		if err != nil {
			return false
		}
		challenge = encoded
	}
	return h.sendOne(client, protocol.ScriptEventYield{
		Header: protocol.NewHeader(protocol.TypeScriptEventYield), RequestID: requestID,
		RunID: yield.RunID, ScriptID: yield.ScriptID, VersionID: yield.VersionID,
		ScriptSlug: yield.ScriptSlug, Event: yield.RuntimeEvent,
		Line: yield.Line, Options: yield.Options, State: yield.State, Challenge: challenge, Combat: combat,
	})
}

// Called after the transaction, independently of presentation success. Mode
// fencing prevents an old event's receipt entering a replacement mode/session.
func (h *Hub) PublishScriptSettlement(settlement scriptevent.Settlement) {
	h.mu.RLock()
	client := h.clients[h.activeCharacters[settlement.CharacterID]]
	h.mu.RUnlock()
	if client == nil || client.accountID != settlement.AccountID || client.modeRevision != settlement.ModeRevision {
		return
	}
	client.locationMu.Lock()
	if settlement.State.Destination != nil && settlement.State.Revision <= client.scriptLocationRevision {
		client.locationMu.Unlock()
		return
	}
	if settlement.State.Revision > client.scriptLocationRevision {
		client.scriptLocationRevision = settlement.State.Revision
	}
	client.locationVersion++
	sourceWorld := client.currentWorldID
	var arrival *store.Location
	if destination := settlement.State.Destination; destination != nil {
		location := store.Location{WorldID: destination.WorldID, X: destination.Position[0], Y: destination.Position[1], Z: destination.Position[2], Yaw: destination.Yaw}
		client.lastLocation = location
		client.dirtyLocation = nil
		client.currentWorldID = destination.WorldID
		client.storyArrival = &location
		arrival = &location
	}
	client.locationMu.Unlock()
	if arrival != nil {
		h.mu.Lock()
		h.authorizedArrivals[client.id] = authorizedArrival{sourceWorldID: sourceWorld, destinationWorldID: arrival.WorldID, storyLocation: arrival, storyRevision: settlement.State.Revision}
		h.mu.Unlock()
		h.leaveWorld(client, true)
	}
	if snapshot := settlement.State.NativeDialogue; snapshot != nil {
		client.applyPersonalDialogue(*snapshot)
	}
	if target := settlement.State.StoryTimeMs; target != nil && client.applyStoryTime(*target, settlement.State.Revision) {
		world := client.worldState()
		h.sendOne(client, protocol.WorldStateEvent{Header: protocol.NewHeader(protocol.TypeWorldState), WorldState: world})
		if client.storyNPCs != nil {
			client.storyNPCs.ResetScheduleState()
		}
	}
	h.sendOne(client, protocol.ScriptEventCommitted{
		Header: protocol.NewHeader(protocol.TypeScriptEventCommitted),
		RunID:  settlement.RunID, CharacterID: settlement.CharacterID,
		ModeRevision: settlement.ModeRevision, State: settlement.State,
	})
}

func (h *Hub) rejectScriptEvent(client *Client, requestID string, runID int64, code, message string) bool {
	return h.sendOne(client, protocol.ScriptEventRejected{
		Header:    protocol.NewHeader(protocol.TypeScriptEventRejected),
		RequestID: requestID, RunID: runID, Code: code, Message: message,
	})
}

func (h *Hub) HandleScriptEventStart(client *Client, request protocol.ScriptEventStartRequest) bool {
	if !scriptEventRequestIDPattern.MatchString(request.RequestID) {
		return h.rejectScriptEvent(client, request.RequestID, 0, "invalid_request", "Invalid script event request.")
	}
	h.mu.RLock()
	current := h.clients[client.id]
	engine := h.scriptEvents
	area := h.nativeAreaForWorld[client.worldID()]
	npcs := h.npcs
	if client.storyNPCs != nil {
		npcs = client.storyNPCs
	}
	presence, hasPresence := h.presences[client.id]
	h.mu.RUnlock()
	if current != client || !client.persistent || engine == nil {
		return h.rejectScriptEvent(client, request.RequestID, 0, "unavailable", "Scripted interactions are unavailable.")
	}
	if client.scriptRun() != 0 {
		return h.rejectScriptEvent(client, request.RequestID, client.scriptRun(), "event_active", "Finish the current interaction first.")
	}
	selector := scriptcontent.TriggerSelector{
		Kind: request.Kind, Actor: request.Actor, Object: request.Object, Activity: request.Activity,
	}
	if request.Kind != "activity" {
		if area == "" {
			return h.rejectScriptEvent(client, request.RequestID, 0, "area_unavailable", "This location has no unambiguous native script area.")
		}
		selector.Area = area
	}
	selector, err := scriptcontent.NormalizeTriggerSelector(selector)
	if err != nil {
		return h.rejectScriptEvent(client, request.RequestID, 0, "invalid_request", "Invalid script trigger selector.")
	}
	if selector.Kind == "automatic" && !client.claimAutomaticScriptDispatch(client.worldID()) {
		return h.rejectScriptEvent(client, request.RequestID, 0, "automatic_already_dispatched", "Automatic story events have already been evaluated for this room entry.")
	}
	world := client.worldState()
	gameTime := time.UnixMilli(world.GameTimeMs).UTC()
	gameHour := float64(gameTime.Hour()) + float64(gameTime.Minute())/60 + float64(gameTime.Second())/3600
	gameDate := scriptevent.CalendarDateFromTime(gameTime)
	facts := scriptevent.WorldFacts{GameHour: &gameHour, GameDate: &gameDate}
	if hasPresence && presence.state.WorldID == client.worldID() {
		facts.ActorBounds = scriptevent.AuthoritativeActorBounds(
			client.worldID(), area, "AKIR", presence.state.X, presence.state.Y,
			presence.state.Z, presence.state.Yaw,
		)
	}
	if npcs != nil {
		facts.ActorPresence = npcs.ActorPresence(client.worldID())
	}
	accountID, characterID := client.accountID, client.characterID
	ctx, cancel := context.WithTimeout(context.Background(), scriptEventRequestTimeout)
	defer cancel()
	go func() {
		select {
		case <-client.done:
			cancel()
		case <-ctx.Done():
		}
	}()
	yield, err := engine.Start(ctx, accountID, characterID, selector, facts)
	if err != nil {
		return h.handleScriptError(client, request.RequestID, 0, err)
	}
	if !terminalScriptYield(yield.RuntimeEvent.Type) {
		// Unregister must either see this run or finish before we adopt it.
		// Register can also replace the character before removing its old client.
		h.mu.RLock()
		adopted := h.clients[client.id] == client &&
			h.activeCharacters[characterID] == client.id && ctx.Err() == nil
		select {
		case <-client.done:
			adopted = false
		default:
		}
		clockChanged := false
		if adopted {
			clockChanged = client.setScriptRun(yield.RunID)
		}
		h.mu.RUnlock()
		if !adopted {
			// Start may return a live run even after cancellation. Its cleanup
			// needs a fresh context and must not touch a replacement client's run.
			h.cancelScriptRun(engine, accountID, characterID, yield.RunID)
			return false
		}
		if clockChanged {
			h.sendOne(client, protocol.WorldStateEvent{
				Header: protocol.NewHeader(protocol.TypeWorldState), WorldState: client.worldState(),
			})
		}
	}
	return h.sendScriptYield(client, request.RequestID, yield)
}

func (h *Hub) HandleScriptEventAdvance(client *Client, request protocol.ScriptEventAdvanceRequest) bool {
	if !scriptEventRequestIDPattern.MatchString(request.RequestID) || request.RunID <= 0 || request.RunID != client.scriptRun() {
		return h.rejectScriptEvent(client, request.RequestID, request.RunID, "invalid_request", "Invalid script event response.")
	}
	var input scriptruntime.Input
	if request.ParkInputs != nil && (request.Action != "continue" || len(request.ParkInputs) > 230) {
		return h.rejectScriptEvent(client, request.RequestID, request.RunID, "invalid_request", "Invalid park film input.")
	}
	if request.ChallengeOutcome != "" && request.Action != "challenge_result" {
		return h.rejectScriptEvent(client, request.RequestID, request.RunID, "invalid_request", "Unexpected challenge result.")
	}
	if (request.Combat != nil || request.CombatToken != "") && request.Action != "combat_ready" && request.Action != "combat_poll" && request.Action != "combat_result" {
		return h.rejectScriptEvent(client, request.RequestID, request.RunID, "invalid_request", "Unexpected combat response.")
	}
	if request.Navigation != nil && request.Action != "challenge_move" {
		return h.rejectScriptEvent(client, request.RequestID, request.RunID, "invalid_request", "Unexpected navigation intent.")
	}
	if request.Driving != nil && request.Action != "challenge_move" {
		return h.rejectScriptEvent(client, request.RequestID, request.RunID, "invalid_request", "Unexpected driving intent.")
	}
	switch request.Action {
	case "challenge_move":
		validNavigation := request.Driving == nil && scriptevent.ValidateNavigationIntent(request.Navigation)
		validDriving := request.Navigation == nil && scriptevent.ValidateDrivingIntent(request.Driving)
		if len(request.ChallengeToken) != 32 || request.OptionID != nil || request.Button != "" || request.CombatToken != "" || request.Combat != nil || (!validNavigation && !validDriving) {
			return h.rejectScriptEvent(client, request.RequestID, request.RunID, "invalid_request", "Invalid movement intent.")
		}
		input = scriptruntime.Input{Type: "challengeMove", ChallengeToken: request.ChallengeToken, Navigation: request.Navigation, Driving: request.Driving}
	case "combat_ready", "combat_poll", "combat_result":
		if len(request.CombatToken) != 32 || request.OptionID != nil || request.ChallengeToken != "" || request.Button != "" || request.Action == "combat_result" && !scriptevent.ValidateCombatResult(request.Combat) || request.Action != "combat_result" && request.Combat != nil {
			return h.rejectScriptEvent(client, request.RequestID, request.RunID, "invalid_request", "Invalid combat intent.")
		}
		kind := map[string]string{"combat_ready": "combatReady", "combat_poll": "combatPoll", "combat_result": "combatResult"}[request.Action]
		input = scriptruntime.Input{Type: kind, CombatToken: request.CombatToken, Combat: request.Combat}
	case "challenge_ready", "challenge_result", "challenge_poll":
		if request.OptionID != nil || len(request.ChallengeToken) != 32 || request.Button != "" || request.Action == "challenge_result" && request.ChallengeOutcome != "success" && request.ChallengeOutcome != "failure" && request.ChallengeOutcome != "partial" {
			return h.rejectScriptEvent(client, request.RequestID, request.RunID, "invalid_request", "Invalid challenge response.")
		}
		kind := map[string]string{"challenge_ready": "challengeReady", "challenge_result": "challengeResult", "challenge_poll": "challengePoll"}[request.Action]
		input = scriptruntime.Input{Type: kind, ChallengeToken: request.ChallengeToken, ChallengeOutcome: request.ChallengeOutcome}
	case "continue":
		if request.OptionID != nil {
			return h.rejectScriptEvent(client, request.RequestID, request.RunID, "invalid_request", "Continue does not accept an option.")
		}
		input = scriptruntime.Continue()
		input.ParkInputs = request.ParkInputs
	case "select":
		if request.OptionID == nil {
			return h.rejectScriptEvent(client, request.RequestID, request.RunID, "invalid_request", "An option is required.")
		}
		input = scriptruntime.Select(*request.OptionID)
	case "cancel":
		if request.OptionID != nil {
			return h.rejectScriptEvent(client, request.RequestID, request.RunID, "invalid_request", "Cancel does not accept an option.")
		}
		input = scriptruntime.Cancel()
	default:
		return h.rejectScriptEvent(client, request.RequestID, request.RunID, "invalid_request", "Unknown script event response.")
	}
	h.mu.RLock()
	engine := h.scriptEvents
	h.mu.RUnlock()
	if engine == nil {
		return h.rejectScriptEvent(client, request.RequestID, request.RunID, "unavailable", "Scripted interactions are unavailable.")
	}
	ctx, cancel := context.WithTimeout(context.Background(), scriptEventRequestTimeout)
	defer cancel()
	yield, err := engine.Advance(ctx, client.accountID, client.characterID, request.RunID, input)
	if err != nil {
		if errors.Is(err, scriptevent.ErrStaleCombatInput) || errors.Is(err, scriptevent.ErrInvalidCombatInput) {
			return h.rejectScriptEvent(client, request.RequestID, request.RunID, "invalid_combat", err.Error())
		}
		if errors.Is(err, scriptevent.ErrStaleChallengeInput) {
			return h.rejectScriptEvent(client, request.RequestID, request.RunID, "stale_challenge", err.Error())
		}
		h.setScriptRun(client, 0)
		return h.handleScriptError(client, request.RequestID, request.RunID, err)
	}
	if terminalScriptYield(yield.RuntimeEvent.Type) {
		h.setScriptRun(client, 0)
	}
	return h.sendScriptYield(client, request.RequestID, yield)
}

func terminalScriptYield(eventType string) bool {
	return eventType == "complete" || eventType == "cancelled" || eventType == "declined"
}

func (h *Hub) handleScriptError(client *Client, requestID string, runID int64, err error) bool {
	code, message := "runtime_error", "The scripted interaction could not continue."
	switch {
	case errors.Is(err, store.ErrNotFound):
		code, message = "no_script", "No published script matches this interaction."
	case errors.Is(err, store.ErrScriptEventActive):
		code, message = "event_active", "Finish the current interaction first."
	case errors.Is(err, store.ErrAmbiguousTrigger):
		code, message = "ambiguous_trigger", "This interaction has conflicting published scripts."
	case errors.Is(err, store.ErrScriptEventEnded):
		code, message = "event_ended", "This interaction has expired or already ended."
	case errors.Is(err, store.ErrInsufficient):
		code, message = "insufficient_state", "The required money or item is no longer available."
	}
	h.logf("script event failed for character %d run %d: %v", client.characterID, runID, err)
	return h.rejectScriptEvent(client, requestID, runID, code, message)
}

func (h *Hub) cancelClientScript(client *Client) {
	runID := client.scriptRun()
	if runID == 0 {
		return
	}
	h.mu.RLock()
	engine := h.scriptEvents
	h.mu.RUnlock()
	h.setScriptRun(client, 0)
	h.cancelScriptRun(engine, client.accountID, client.characterID, runID)
}

func (h *Hub) cancelScriptRun(engine ScriptEventEngine, accountID, characterID, runID int64) {
	if engine == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), scriptEventRequestTimeout)
	defer cancel()
	if _, err := engine.Advance(ctx, accountID, characterID, runID, scriptruntime.Cancel()); err != nil && !errors.Is(err, store.ErrNotFound) {
		h.logf("cancel disconnected character script event %d: %v", runID, err)
	}
}
