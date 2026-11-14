package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"strings"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/protocol"
	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptevent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
	"github.com/brynnb/new-yokosuka-server/internal/worldstate"
)

type fakeScriptEventEngine struct {
	starts     int
	selector   scriptcontent.TriggerSelector
	facts      scriptevent.WorldFacts
	input      scriptruntime.Input
	start      scriptevent.Yield
	advance    scriptevent.Yield
	advanceErr error
}

func (engine *fakeScriptEventEngine) Start(
	_ context.Context, _, _ int64, selector scriptcontent.TriggerSelector, facts scriptevent.WorldFacts,
) (scriptevent.Yield, error) {
	engine.starts++
	engine.selector, engine.facts = selector, facts
	return engine.start, nil
}

func TestAutomaticScriptEventDispatchesOncePerWorldResidency(t *testing.T) {
	engine := &fakeScriptEventEngine{start: scriptevent.Yield{
		RunID: 41, ScriptID: 5, VersionID: 8, ScriptSlug: "automatic",
		RuntimeEvent: scriptruntime.Event{Type: "declined", Sequence: 2},
	}}
	hub, client := scriptEventTestHub(t, engine)
	for _, requestID := range []string{"automatic_1", "automatic_2"} {
		hub.HandleScriptEventStart(client, protocol.ScriptEventStartRequest{
			RequestID: requestID, Kind: "automatic",
		})
	}
	if engine.starts != 1 {
		t.Fatalf("automatic starts=%d, want 1", engine.starts)
	}
	<-client.send
	var duplicate protocol.ScriptEventRejected
	if err := json.Unmarshal(<-client.send, &duplicate); err != nil {
		t.Fatal(err)
	}
	if duplicate.Code != "automatic_already_dispatched" {
		t.Fatalf("duplicate response=%#v", duplicate)
	}

	client.markLocation(store.Location{WorldID: "exterior"})
	client.markLocation(store.Location{WorldID: "dobuita"})
	hub.HandleScriptEventStart(client, protocol.ScriptEventStartRequest{
		RequestID: "automatic_3", Kind: "automatic",
	})
	if engine.starts != 2 {
		t.Fatalf("automatic starts after re-entry=%d, want 2", engine.starts)
	}
}

func (engine *fakeScriptEventEngine) Advance(
	_ context.Context, _, _, _ int64, input scriptruntime.Input,
) (scriptevent.Yield, error) {
	engine.input = input
	return engine.advance, engine.advanceErr
}

func TestScriptCalendarTransitionsPublishBeforeYieldAndKeepWallTime(t *testing.T) {
	for _, ending := range []string{"complete", "cancelled", "declined", "error"} {
		t.Run(ending, func(t *testing.T) {
			engine := &fakeScriptEventEngine{start: scriptevent.Yield{
				RunID: 41, RuntimeEvent: scriptruntime.Event{Type: "line"},
			}}
			hub, client := scriptEventTestHub(t, engine)
			client.storyClock = worldstate.NewPersonalClock(store.StoryOpeningCompletedTime)
			now := time.Now()
			client.storyClock.SetNowForTest(func() time.Time { return now })
			readClock := func(paused bool) protocol.WorldState {
				t.Helper()
				var event protocol.WorldStateEvent
				select {
				case message := <-client.send:
					if err := json.Unmarshal(message, &event); err != nil {
						t.Fatal(err)
					}
				case <-time.After(time.Second):
					t.Fatal("missing immediate personal clock transition")
				}
				if event.Type != protocol.TypeWorldState || event.WorldState.Paused != paused || event.WorldState.ServerTimeMs != now.UnixMilli() {
					t.Fatal("incorrect clock transition", event)
				}
				return event.WorldState
			}
			hub.HandleScriptEventStart(client, protocol.ScriptEventStartRequest{RequestID: "clock_start", Kind: "talk", Actor: "HATO"})
			paused := readClock(true)
			<-client.send // Scene yield follows the pause snapshot.
			now = now.Add(30 * time.Second)
			engine.advance = engine.start
			hub.HandleScriptEventAdvance(client, protocol.ScriptEventAdvanceRequest{RequestID: "clock_line", RunID: 41, Action: "continue"})
			var line protocol.ScriptEventYield
			if err := json.Unmarshal(<-client.send, &line); err != nil || line.Type != protocol.TypeScriptEventYield || len(client.send) != 0 {
				t.Fatal("ordinary scene yield must not publish another transition", line, err)
			}
			engine.advance.RuntimeEvent.Type = ending
			if ending == "error" {
				engine.advanceErr = errors.New("failed presentation")
			}
			hub.HandleScriptEventAdvance(client, protocol.ScriptEventAdvanceRequest{RequestID: "clock_end", RunID: 41, Action: "continue"})
			resumed := readClock(false)
			if resumed.GameTimeMs != paused.GameTimeMs || client.scriptRun() != 0 {
				t.Fatal("event exit charged paused time or retained its run", resumed)
			}
			now = now.Add(time.Second)
			if client.worldState().GameTimeMs <= resumed.GameTimeMs {
				t.Fatal("calendar did not resume after event exit")
			}
		})
	}
}

func scriptEventTestHub(t *testing.T, engine ScriptEventEngine) (*Hub, *Client) {
	t.Helper()
	clock, err := worldstate.NewClock(time.Now(), "summer")
	if err != nil {
		t.Fatal(err)
	}
	hub := NewHub(5, worldstate.NewManager(clock), log.New(io.Discard, "", 0), nil)
	hub.SetScriptEngine(engine, map[string]string{"D000": "dobuita"})
	character := &store.Character{ID: 20, AccountID: 10, Name: "Ryo", WorldID: "dobuita"}
	client := newClient(hub, nil, "player", "Ryo", ConnectionMetadata{
		AccountID: 10, AccountType: "registered", Character: character,
	})
	hub.clients[client.id] = client
	hub.activeCharacters[character.ID] = client.id
	return hub, client
}

func TestNavigationRequestAcceptsOnlyBoundedIntentForCurrentRun(t *testing.T) {
	for _, kind := range []string{"valid", "missing", "unbounded", "wrong_action", "wrong_run", "mixed_combat"} {
		t.Run(kind, func(t *testing.T) {
			engine := &fakeScriptEventEngine{advance: scriptevent.Yield{RunID: 41, RuntimeEvent: scriptruntime.Event{Type: "challenge"}}}
			hub, client := scriptEventTestHub(t, engine)
			client.setScriptRun(41)
			request := protocol.ScriptEventAdvanceRequest{RequestID: "navigation_1", RunID: 41, Action: "challenge_move", ChallengeToken: strings.Repeat("a", 32), Navigation: &scriptruntime.NavigationIntent{Sequence: 1, MoveX: .5, Hide: true}}
			switch kind {
			case "missing":
				request.Navigation = nil
			case "unbounded":
				request.Navigation.MoveX = 2
			case "wrong_action":
				request.Action = "continue"
			case "wrong_run":
				request.RunID = 42
			case "mixed_combat":
				request.Combat = &scriptruntime.CombatResult{}
			}
			hub.HandleScriptEventAdvance(client, request)
			if kind == "valid" {
				if engine.input.Type != "challengeMove" || engine.input.Navigation.Sequence != 1 {
					t.Fatal("navigation intent not forwarded", engine.input)
				}
				return
			}
			if engine.input.Type != "" {
				t.Fatal("invalid request reached engine", engine.input)
			}
			var rejected protocol.ScriptEventRejected
			if err := json.Unmarshal(<-client.send, &rejected); err != nil || rejected.Code != "invalid_request" {
				t.Fatal("invalid request not rejected", err, rejected)
			}
		})
	}
}

func TestChallengeRequestsCarryOnlyCurrentAttemptLifecycleOrResult(t *testing.T) {
	for _, kind := range []string{"ready", "poll", "success", "partial", "failure", "old_input", "missing", "unknown", "mixed_navigation", "mixed_combat", "button", "wrong_run", "wrong_action", "ready_with_result"} {
		t.Run(kind, func(t *testing.T) {
			engine := &fakeScriptEventEngine{advance: scriptevent.Yield{RunID: 41, RuntimeEvent: scriptruntime.Event{Type: "challenge"}}}
			hub, client := scriptEventTestHub(t, engine)
			client.setScriptRun(41)
			r := protocol.ScriptEventAdvanceRequest{RequestID: "qte_result_1", RunID: 41, Action: "challenge_result", ChallengeToken: strings.Repeat("a", 32), ChallengeOutcome: "success"}
			switch kind {
			case "ready", "poll":
				r.Action = "challenge_" + kind
				r.ChallengeOutcome = ""
			case "failure", "partial":
				r.ChallengeOutcome = kind
			case "old_input":
				r.Action = "challenge_input"
				r.ChallengeOutcome = ""
				r.Button = "A"
			case "missing":
				r.ChallengeOutcome = ""
			case "unknown":
				r.ChallengeOutcome = "anything"
			case "mixed_navigation":
				r.Navigation = &scriptruntime.NavigationIntent{Sequence: 1}
			case "mixed_combat":
				r.Combat = &scriptruntime.CombatResult{Outcome: "success"}
			case "button":
				r.Button = "A"
			case "wrong_run":
				r.RunID = 42
			case "wrong_action":
				r.Action = "continue"
			case "ready_with_result":
				r.Action = "challenge_ready"
			}
			hub.HandleScriptEventAdvance(client, r)
			if kind == "ready" || kind == "poll" || kind == "success" || kind == "partial" || kind == "failure" {
				want := map[string]string{"ready": "challengeReady", "poll": "challengePoll", "success": "challengeResult", "partial": "challengeResult", "failure": "challengeResult"}[kind]
				if engine.input.Type != want || engine.input.ChallengeToken != r.ChallengeToken || engine.input.ChallengeOutcome != r.ChallengeOutcome {
					t.Fatal("challenge request not forwarded", engine.input)
				}
			} else if engine.input.Type != "" {
				t.Fatal("invalid challenge request reached engine", engine.input)
			}
		})
	}
}

func TestCombatRequestsCarryOnlyCurrentAttemptLifecycleOrResult(t *testing.T) {
	for _, kind := range []string{"ready", "poll", "result", "old_input", "missing", "unknown_result", "mixed_navigation", "mixed_driving", "wrong_run", "wrong_action", "ready_with_result"} {
		t.Run(kind, func(t *testing.T) {
			engine := &fakeScriptEventEngine{advance: scriptevent.Yield{RunID: 41, RuntimeEvent: scriptruntime.Event{Type: "combat"}}}
			hub, client := scriptEventTestHub(t, engine)
			client.setScriptRun(41)
			r := protocol.ScriptEventAdvanceRequest{RequestID: "combat_1", RunID: 41, Action: "combat_result", CombatToken: strings.Repeat("a", 32), Combat: &scriptruntime.CombatResult{Outcome: "success"}}
			switch kind {
			case "ready", "poll":
				r.Action = "combat_" + kind
				r.Combat = nil
			case "old_input":
				r.Action = "combat_input"
			case "missing":
				r.Combat = nil
			case "unknown_result":
				r.Combat.Outcome = "anything"
			case "mixed_navigation":
				r.Navigation = &scriptruntime.NavigationIntent{Sequence: 1}
			case "mixed_driving":
				r.Driving = &scriptruntime.DrivingIntent{Sequence: 1}
			case "wrong_run":
				r.RunID = 42
			case "wrong_action":
				r.Action = "continue"
			case "ready_with_result":
				r.Action = "combat_ready"
			}
			hub.HandleScriptEventAdvance(client, r)
			if kind == "ready" || kind == "poll" || kind == "result" {
				want := map[string]string{"ready": "combatReady", "poll": "combatPoll", "result": "combatResult"}[kind]
				if engine.input.Type != want || engine.input.CombatToken != r.CombatToken {
					t.Fatal("combat request not forwarded", engine.input)
				}
			} else if engine.input.Type != "" {
				t.Fatal("invalid combat request reached engine", engine.input)
			}
		})
	}
}

func TestDrivingRequestAcceptsOnlyOneBoundedIntentForCurrentRun(t *testing.T) {
	for _, kind := range []string{"valid", "missing", "unbounded", "wrong_action", "wrong_run", "mixed_navigation", "mixed_combat"} {
		t.Run(kind, func(t *testing.T) {
			engine := &fakeScriptEventEngine{advance: scriptevent.Yield{RunID: 41, RuntimeEvent: scriptruntime.Event{Type: "challenge"}}}
			hub, client := scriptEventTestHub(t, engine)
			client.setScriptRun(41)
			r := protocol.ScriptEventAdvanceRequest{RequestID: "driving_1", RunID: 41, Action: "challenge_move", ChallengeToken: strings.Repeat("a", 32), Driving: &scriptruntime.DrivingIntent{Sequence: 1, Throttle: 1, Steering: -.5}}
			switch kind {
			case "missing":
				r.Driving = nil
			case "unbounded":
				r.Driving.Throttle = 2
			case "wrong_action":
				r.Action = "continue"
			case "wrong_run":
				r.RunID = 42
			case "mixed_navigation":
				r.Navigation = &scriptruntime.NavigationIntent{Sequence: 1}
			case "mixed_combat":
				r.Combat = &scriptruntime.CombatResult{Outcome: "success"}
			}
			hub.HandleScriptEventAdvance(client, r)
			if kind == "valid" {
				if engine.input.Type != "challengeMove" || engine.input.Driving.Sequence != 1 {
					t.Fatal("driving controls not forwarded", engine.input)
				}
				return
			}
			if engine.input.Type != "" {
				t.Fatal("invalid movement reached engine", engine.input)
			}
			var rejected protocol.ScriptEventRejected
			if err := json.Unmarshal(<-client.send, &rejected); err != nil || rejected.Code != "invalid_request" {
				t.Fatal("invalid driving request not rejected", err, rejected)
			}
		})
	}
}

type lateScriptCancellation struct {
	accountID, characterID, runID int64
	input                         scriptruntime.Input
	contextErr                    error
	hasDeadline                   bool
	remaining                     time.Duration
}

type blockedScriptStartEngine struct {
	started       chan context.Context
	release       chan struct{}
	cancellations chan lateScriptCancellation
}

func (engine *blockedScriptStartEngine) Start(
	ctx context.Context, _, _ int64, _ scriptcontent.TriggerSelector, _ scriptevent.WorldFacts,
) (scriptevent.Yield, error) {
	engine.started <- ctx
	<-engine.release
	// Deliberately return a live run after cancellation, as a start that won
	// its durable creation race can do. The hub must clean up this exact run.
	return scriptevent.Yield{RunID: 41, RuntimeEvent: scriptruntime.Event{Type: "line"}}, nil
}

func (engine *blockedScriptStartEngine) Advance(
	ctx context.Context, accountID, characterID, runID int64, input scriptruntime.Input,
) (scriptevent.Yield, error) {
	deadline, hasDeadline := ctx.Deadline()
	engine.cancellations <- lateScriptCancellation{
		accountID: accountID, characterID: characterID, runID: runID, input: input,
		contextErr: ctx.Err(), hasDeadline: hasDeadline, remaining: time.Until(deadline),
	}
	return scriptevent.Yield{RunID: runID, RuntimeEvent: scriptruntime.Event{Type: "cancelled"}}, nil
}

func TestScriptEventStartCancelsRunAfterClientOwnershipEnds(t *testing.T) {
	for _, ending := range []string{"unregistered", "closed", "replaced"} {
		t.Run(ending, func(t *testing.T) {
			engine := &blockedScriptStartEngine{
				started: make(chan context.Context, 1), release: make(chan struct{}),
				cancellations: make(chan lateScriptCancellation, 2),
			}
			defer func() {
				select {
				case <-engine.release:
				default:
					close(engine.release)
				}
			}()
			hub, client := scriptEventTestHub(t, engine)
			client.storyClock = worldstate.NewPersonalClock(store.StoryOpeningCompletedTime)
			result := make(chan bool, 1)
			go func() {
				result <- hub.HandleScriptEventStart(client, protocol.ScriptEventStartRequest{
					RequestID: "late_start", Kind: "talk", Actor: "HATO",
				})
			}()
			var startContext context.Context
			select {
			case startContext = <-engine.started:
			case <-time.After(5 * time.Second):
				t.Fatal("script start did not reach the engine")
			}
			switch ending {
			case "unregistered":
				hub.Unregister(client)
			case "closed":
				// A writer can close done before Unregister removes membership.
				client.close()
			}
			if ending != "replaced" {
				select {
				case <-startContext.Done():
				case <-time.After(5 * time.Second):
					t.Fatal("client closure did not cancel its pending script start")
				}
			}
			var replacement *Client
			var replacementClock protocol.WorldState
			if ending != "closed" {
				character := &store.Character{ID: 20, AccountID: 10, Name: "Ryo", WorldID: "dobuita"}
				replacement = newClient(hub, nil, "replacement", "Ryo", ConnectionMetadata{
					AccountID: 10, AccountType: "registered", Character: character,
				})
				replacement.storyClock = worldstate.NewPersonalClock(store.StoryOpeningCompletedTime)
				replacement.setScriptRun(99)
				replacementClock = replacement.worldState()
				hub.mu.Lock()
				hub.clients[replacement.id] = replacement
				hub.activeCharacters[character.ID] = replacement.id
				hub.mu.Unlock()
				if ending == "replaced" {
					// Match Register's interval: old membership and done are still
					// live, but the character already belongs to the new client.
					if hub.clients[client.id] != client || startContext.Err() != nil {
						t.Fatal("replacement fixture lost the old registered start")
					}
					select {
					case <-client.done:
						t.Fatal("replacement fixture prematurely closed the old client")
					default:
					}
				}
			}
			close(engine.release)
			select {
			case accepted := <-result:
				if accepted {
					t.Fatal("start returned a playable yield after losing its client")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("late start cleanup did not finish")
			}
			var cancellation lateScriptCancellation
			select {
			case cancellation = <-engine.cancellations:
			default:
				t.Fatal("late run was not cancelled")
			}
			if cancellation.accountID != 10 || cancellation.characterID != 20 || cancellation.runID != 41 || cancellation.input.Type != "cancel" {
				t.Fatal("cleanup did not cancel the exact old run", cancellation)
			}
			if cancellation.contextErr != nil || !cancellation.hasDeadline || cancellation.remaining <= 0 || cancellation.remaining > scriptEventRequestTimeout {
				t.Fatal("cleanup did not use a fresh bounded context", cancellation)
			}
			if client.scriptRun() != 0 || len(client.send) != 0 {
				t.Fatal("late start retained a run or queued a stale yield/clock transition")
			}
			// The reader's later deferred unregister must not cancel again or
			// alter a replacement client's already-owned run and paused clock.
			hub.Unregister(client)
			if len(engine.cancellations) != 0 {
				t.Fatal("late run was cancelled more than once")
			}
			if replacement != nil {
				clock := replacement.worldState()
				if replacement.scriptRun() != 99 || !clock.Paused || clock.GameTimeMs != replacementClock.GameTimeMs {
					t.Fatal("late cleanup changed the replacement run or clock", clock)
				}
			}
		})
	}
}

func TestScriptEventStartDerivesNativeAreaAndYields(t *testing.T) {
	engine := &fakeScriptEventEngine{start: scriptevent.Yield{
		RunID: 41, ScriptID: 5, VersionID: 8, ScriptSlug: "hato",
		RuntimeEvent: scriptruntime.Event{Type: "line", Sequence: 2, LineID: "line:test"},
	}}
	hub, client := scriptEventTestHub(t, engine)
	if !hub.HandleScriptEventStart(client, protocol.ScriptEventStartRequest{
		RequestID: "request_123", Kind: "talk", Actor: "HATO",
	}) {
		t.Fatal("start response was not queued")
	}
	if engine.selector != (scriptcontent.TriggerSelector{Kind: "talk", Area: "D000", Actor: "HATO"}) {
		t.Fatalf("selector=%#v", engine.selector)
	}
	if engine.facts.GameHour == nil || engine.facts.GameDate == nil || client.scriptRun() != 41 {
		t.Fatalf("facts=%#v activeRun=%d", engine.facts, client.scriptRun())
	}
	var response protocol.ScriptEventYield
	if err := json.Unmarshal(<-client.send, &response); err != nil {
		t.Fatal(err)
	}
	if response.Header.Type != protocol.TypeScriptEventYield || response.RunID != 41 || response.Event.Type != "line" {
		t.Fatalf("response=%#v", response)
	}
}

func TestScriptEventAdvanceClearsCompletedRun(t *testing.T) {
	state := &store.CharacterScriptState{Revision: 4, Yen: 500}
	engine := &fakeScriptEventEngine{advance: scriptevent.Yield{
		RunID: 41, ScriptID: 5, VersionID: 8, ScriptSlug: "hato", State: state,
		RuntimeEvent: scriptruntime.Event{Type: "complete", Sequence: 9},
	}}
	hub, client := scriptEventTestHub(t, engine)
	client.setScriptRun(41)
	if !hub.HandleScriptEventAdvance(client, protocol.ScriptEventAdvanceRequest{
		RequestID: "request_456", RunID: 41, Action: "continue",
	}) {
		t.Fatal("advance response was not queued")
	}
	if engine.input.Type != "continue" || client.scriptRun() != 0 {
		t.Fatalf("input=%#v activeRun=%d", engine.input, client.scriptRun())
	}
	var response protocol.ScriptEventYield
	if err := json.Unmarshal(<-client.send, &response); err != nil {
		t.Fatal(err)
	}
	if response.State == nil || response.State.Revision != 4 {
		t.Fatalf("response=%#v", response)
	}
}

func TestScriptEventOptionsCarryCompiledTextAndAcceptSelection(t *testing.T) {
	text := "Ask about the harbor"
	engine := &fakeScriptEventEngine{advance: scriptevent.Yield{
		RunID: 41, ScriptID: 5, VersionID: 8, ScriptSlug: "choice",
		RuntimeEvent: scriptruntime.Event{Type: "options", Sequence: 3},
		Options: []scriptcontent.PresentedOption{{
			ID: 2, IsAvailable: true,
			Line: scriptcontent.CompiledLine{ID: "line:choice", Text: &text},
		}},
	}}
	hub, client := scriptEventTestHub(t, engine)
	client.setScriptRun(41)
	optionID := 2
	hub.HandleScriptEventAdvance(client, protocol.ScriptEventAdvanceRequest{
		RequestID: "request_option", RunID: 41, Action: "select", OptionID: &optionID,
	})
	if engine.input.Type != "select" || engine.input.OptionID == nil || *engine.input.OptionID != 2 {
		t.Fatalf("input=%#v", engine.input)
	}
	var response protocol.ScriptEventYield
	if err := json.Unmarshal(<-client.send, &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Options) != 1 || response.Options[0].Line.Text == nil || *response.Options[0].Line.Text != text {
		t.Fatalf("response options=%#v", response.Options)
	}
}

func TestScriptEventRejectsAmbiguousWorldArea(t *testing.T) {
	engine := &fakeScriptEventEngine{}
	hub, client := scriptEventTestHub(t, engine)
	hub.SetScriptEngine(engine, map[string]string{"D000": "dobuita", "D001": "dobuita"})
	hub.HandleScriptEventStart(client, protocol.ScriptEventStartRequest{
		RequestID: "request_789", Kind: "enter",
	})
	var response protocol.ScriptEventRejected
	if err := json.Unmarshal(<-client.send, &response); err != nil {
		t.Fatal(err)
	}
	if response.Code != "area_unavailable" {
		t.Fatalf("response=%#v", response)
	}
}
