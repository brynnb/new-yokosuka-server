package scriptevent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

type Repository interface {
	StartPublishedScriptEventExcluding(context.Context, int64, int64, scriptcontent.TriggerSelector, []int64) (store.PublishedScriptEvent, error)
	RenewScriptEvent(context.Context, int64, string) (time.Time, error)
	CancelScriptEvent(context.Context, int64, string) error
	FailScriptEvent(context.Context, int64, string, string, string) error
	CompleteScriptEvent(context.Context, int64, string, int64, []store.ScriptEffect) (int64, error)
	PassScriptEvent(context.Context, int64, string, int64, []store.ScriptEffect) (int64, error)
	RecordScriptEventStep(context.Context, int64, string, store.ScriptEventTraceStep) error
}

type filteredRepository interface {
	StartPublishedScriptEventFiltered(
		context.Context, int64, int64,
		scriptcontent.TriggerSelector, []int64,
		store.TriggerCandidateFilter,
	) (store.PublishedScriptEvent, store.TriggerCandidateMeta, store.CharacterScriptState, bool, error)
}

type RuntimeSession interface {
	Exchange(context.Context, *scriptruntime.Input) (scriptruntime.Event, error)
	Close() error
}

type RuntimeStarter func(scriptruntime.StartRequest) (RuntimeSession, error)

type Yield struct {
	RunID        int64                           `json:"runId"`
	ScriptID     int64                           `json:"scriptId"`
	VersionID    int64                           `json:"versionId"`
	ScriptSlug   string                          `json:"scriptSlug"`
	RuntimeEvent scriptruntime.Event             `json:"event"`
	Line         *scriptcontent.CompiledLine     `json:"line,omitempty"`
	Options      []scriptcontent.PresentedOption `json:"options,omitempty"`
	State        *store.CharacterScriptState     `json:"state,omitempty"`
	Challenge    *ChallengePrompt                `json:"challenge,omitempty"`
	Combat       *CombatView                     `json:"combat,omitempty"`
}

// Settlement is already durable. Notification failure cannot roll it back or
// make it safe to replay; reconnect loads the same committed store snapshot.
type Settlement struct {
	AccountID, CharacterID, ModeRevision, RunID int64
	State                                       store.CharacterScriptState
}

type activeEvent struct {
	parkLeadFrames      int
	mu                  sync.Mutex
	record              store.PublishedScriptEvent
	session             RuntimeSession
	state               eventState
	completionRequested bool
	visibleYielded      bool
	excludedVersionIDs  []int64
	lines               map[string]scriptcontent.CompiledLine
	traceOrdinal        int
	lastRuntimeSequence int
	challenge           *challengeAttempt
	combat              *combatAttempt
}

type Engine struct {
	repository      Repository
	start           RuntimeStarter
	randomInteger   func(int64, int64) (int64, error)
	mu              sync.Mutex
	active          map[int64]*activeEvent
	guardCacheMu    sync.RWMutex
	guardCache      map[guardCacheKey][]guardExpr
	onCommitted     func(Settlement)
	deliveryService DeliveryService
	raceService     RaceService
	now             func() time.Time
}

func (engine *Engine) SetDeliveryService(service DeliveryService) {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	engine.deliveryService = service
}

func (engine *Engine) SetRaceService(service RaceService) {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	engine.raceService = service
}

func (engine *Engine) SetCommitObserver(observer func(Settlement)) {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	engine.onCommitted = observer
}

func (engine *Engine) notifyCommitted(active *activeEvent) {
	engine.mu.Lock()
	observer := engine.onCommitted
	engine.mu.Unlock()
	if observer != nil && len(active.state.effects) != 0 {
		observer(Settlement{
			AccountID: active.record.AccountID, CharacterID: active.record.CharacterID,
			ModeRevision: active.record.ModeRevision, RunID: active.record.RunID,
			State: cloneState(active.state.CharacterScriptState),
		})
	}
}

func New(repository Repository, bridge *scriptruntime.Bridge) (*Engine, error) {
	if bridge == nil {
		return nil, errors.New("Yarn runtime bridge is required")
	}
	return newEngine(repository, func(request scriptruntime.StartRequest) (RuntimeSession, error) {
		return bridge.Start(request)
	})
}

func newEngine(repository Repository, start RuntimeStarter) (*Engine, error) {
	if repository == nil || start == nil {
		return nil, errors.New("script event repository and runtime starter are required")
	}
	registry, err := scriptcontent.Registry()
	if err != nil {
		return nil, err
	}
	if err := validateReviewedBoundsCapabilities(registry); err != nil {
		return nil, err
	}
	for _, entry := range registry.Entries {
		if entry.Kind == "function" && !queryNames[entry.Name] {
			return nil, fmt.Errorf("registry query %q has no authoritative resolver", entry.Name)
		}
		if entry.Kind == "command" && !durableCommands[entry.Name] &&
			!externalCommands[entry.Name] && entry.Name != "complete" && entry.Name != "pass_trigger" {
			return nil, fmt.Errorf("registry command %q has no runtime disposition", entry.Name)
		}
	}
	return &Engine{
		repository:    repository,
		start:         start,
		randomInteger: secureRandomInteger,
		active:        map[int64]*activeEvent{},
		guardCache:    map[guardCacheKey][]guardExpr{},
	}, nil
}

func (engine *Engine) leadingPassGuards(meta store.TriggerCandidateMeta) []guardExpr {
	if meta.SourceText == "" || meta.EntryNode == "" {
		return nil
	}
	if meta.VersionID <= 0 {
		return parseLeadingPassGuards(meta.SourceText, meta.EntryNode)
	}
	key := guardCacheKey{versionID: meta.VersionID, entryNode: meta.EntryNode}
	engine.guardCacheMu.RLock()
	guards, cached := engine.guardCache[key]
	engine.guardCacheMu.RUnlock()
	if cached {
		return guards
	}
	guards = parseLeadingPassGuards(meta.SourceText, meta.EntryNode)
	engine.guardCacheMu.Lock()
	if engine.guardCache == nil {
		engine.guardCache = map[guardCacheKey][]guardExpr{}
	}
	engine.guardCache[key] = guards
	engine.guardCacheMu.Unlock()
	return guards
}

func (engine *Engine) shouldSkipCandidate(meta store.TriggerCandidateMeta, state store.CharacterScriptState, facts WorldFacts) bool {
	guards := engine.leadingPassGuards(meta)
	return evaluateLeadingPassGuards(guards, state, facts)
}

func (engine *Engine) Start(
	ctx context.Context,
	accountID, characterID int64,
	selector scriptcontent.TriggerSelector,
	facts WorldFacts,
) (Yield, error) {
	return engine.startCandidate(ctx, accountID, characterID, selector, facts, nil)
}

func (engine *Engine) startCandidate(
	ctx context.Context,
	accountID, characterID int64,
	selector scriptcontent.TriggerSelector,
	facts WorldFacts,
	excludedVersionIDs []int64,
) (Yield, error) {
	var (
		record store.PublishedScriptEvent
		err    error
	)
	if filtered, ok := engine.repository.(filteredRepository); ok {
		var (
			lastSkipped  store.TriggerCandidateMeta
			skippedState store.CharacterScriptState
			allSkipped   bool
		)
		record, lastSkipped, skippedState, allSkipped, err = filtered.StartPublishedScriptEventFiltered(
			ctx, accountID, characterID, selector, excludedVersionIDs,
			func(meta store.TriggerCandidateMeta, state store.CharacterScriptState) bool {
				return engine.shouldSkipCandidate(meta, state, facts)
			},
		)
		if err != nil {
			return Yield{}, err
		}
		if allSkipped {
			if len(excludedVersionIDs) > 0 {
				return Yield{}, store.ErrNotFound
			}
			stateCopy := cloneState(skippedState)
			return Yield{
				ScriptID:   lastSkipped.ScriptID,
				VersionID:  lastSkipped.VersionID,
				ScriptSlug: lastSkipped.Slug,
				RuntimeEvent: scriptruntime.Event{
					Type: "declined",
					Name: "pass_trigger",
				},
				State: &stateCopy,
			}, nil
		}
	} else {
		record, err = engine.repository.StartPublishedScriptEventExcluding(
			ctx, accountID, characterID, selector, excludedVersionIDs,
		)
		if err != nil {
			return Yield{}, err
		}
	}
	session, err := engine.start(scriptruntime.StartRequest{Program: record.Program, StartNode: record.EntryNode})
	if err != nil {
		return Yield{}, engine.recordFailure(ctx, record, "runtime_start", err)
	}
	active := &activeEvent{
		record: record, session: session,
		state: eventState{
			CharacterScriptState: cloneState(record.State),
			facts:                cloneFacts(facts),
			randomInteger:        engine.randomInteger,
		},
		excludedVersionIDs: append([]int64(nil), excludedVersionIDs...),
		lines:              make(map[string]scriptcontent.CompiledLine, len(record.Lines)),
	}
	for _, line := range record.Lines {
		active.lines[line.ID] = line
	}
	engine.mu.Lock()
	engine.active[record.RunID] = active
	engine.mu.Unlock()
	active.mu.Lock()
	defer active.mu.Unlock()
	return engine.pump(ctx, active, nil)
}

func (engine *Engine) Advance(
	ctx context.Context,
	accountID, characterID, runID int64,
	input scriptruntime.Input,
) (Yield, error) {
	engine.mu.Lock()
	active := engine.active[runID]
	engine.mu.Unlock()
	if active == nil || active.record.CharacterID != characterID || active.record.AccountID != accountID {
		return Yield{}, store.ErrNotFound
	}
	active.mu.Lock()
	defer active.mu.Unlock()
	now := time.Now()
	if engine.now != nil {
		now = engine.now()
	}
	if input.ParkInputs != nil && (input.Type != "continue" || active.parkLeadFrames == 0 || len(input.ParkInputs) > active.parkLeadFrames) {
		return Yield{}, errors.New("unexpected park film input")
	}
	if input.Type == "continue" && active.parkLeadFrames > 0 {
		outcome := "failure"
		// 0x01af(44) sign-extends the original 16-bit care counter.
		care := int16(uint16(int64(active.state.Progress["story.s1.kitten-care.points"])))
		if care >= 500 && parkAllyInputMatches(input.ParkInputs, active.parkLeadFrames) {
			outcome = "success"
		}
		if active.state.facts.ActivityResults == nil {
			active.state.facts.ActivityResults = map[string]string{}
		}
		active.state.facts.ActivityResults["s1.jd00.nozomi-park-rescue-code"] = outcome
		active.parkLeadFrames = 0
		input.ParkInputs = nil
	}
	if active.combat != nil && input.Type != "cancel" {
		// Client combat sends lifecycle messages and sparse lease keepalives.
		// Settlement still validates the exact lease/mode/revision transactionally.
		if err := engine.renewEventLease(ctx, active, &active.combat.lastRenew, now); err != nil {
			return Yield{}, err
		}
		result, err := active.combat.respond(input, now)
		if err != nil {
			return Yield{}, err
		}
		if result == "" {
			return active.combatYield(now), nil
		}
		if err := engine.recordTrace(ctx, active, active.lastRuntimeSequence, "runtime", "combat_"+result, active.combat.view()); err != nil {
			return Yield{}, engine.fail(ctx, active, "trace", err)
		}
		if active.state.facts.ActivityResults == nil {
			active.state.facts.ActivityResults = map[string]string{}
		}
		active.state.facts.ActivityResults[active.combat.definition.ID] = result
		active.combat = nil
		continued := scriptruntime.Continue()
		return engine.pump(ctx, active, &continued)
	}
	if active.combat == nil && (input.Type == "combatReady" || input.Type == "combatPoll" || input.Type == "combatResult") {
		return Yield{}, ErrStaleCombatInput
	}
	navigation := active.challenge != nil && active.challenge.navigation != nil && input.Type != "cancel"
	delivery := active.challenge != nil && active.challenge.delivery != nil && input.Type != "cancel"
	race := active.challenge != nil && active.challenge.race != nil && input.Type != "cancel"
	driving := active.challenge != nil && active.challenge.driving != nil && input.Type != "cancel"
	var renewal *time.Time
	if driving {
		renewal = &active.challenge.driving.lastRenew
	}
	if navigation {
		renewal = &active.challenge.navigation.lastRenew
	}
	if delivery {
		renewal = &active.challenge.delivery.lastRenew
	}
	if race {
		renewal = &active.challenge.race.lastRenew
	}
	if err := engine.renewEventLease(ctx, active, renewal, now); err != nil {
		return Yield{}, err
	}
	if active.challenge == nil && (input.Type == "challengeReady" || input.Type == "challengeResult" || input.Type == "challengePoll" || input.Type == "challengeMove") {
		return Yield{}, ErrStaleChallengeInput
	}
	if active.challenge != nil && input.Type != "cancel" {
		// Continuous navigation follows combat's bounded lease/terminal trace
		// policy, rather than writing every 10 Hz movement snapshot to PostgreSQL.
		if !navigation && !delivery && !race && !driving {
			if err := engine.recordTrace(ctx, active, active.lastRuntimeSequence, "controller", input.Type, input); err != nil {
				return Yield{}, engine.fail(ctx, active, "trace", err)
			}
		}
		result, err := active.challenge.respondInput(input, now)
		if err != nil {
			return Yield{}, engine.fail(ctx, active, "challenge", err)
		}
		if result == "" {
			return active.challengeYield(now), nil
		}
		if navigation {
			if err := engine.recordTrace(ctx, active, active.lastRuntimeSequence, "runtime", "navigation_"+result, active.challenge.navigation.view(now)); err != nil {
				return Yield{}, engine.fail(ctx, active, "trace", err)
			}
		}
		if driving {
			// Record the authoritative terminal pose, not every movement tick.
			if err := engine.recordTrace(ctx, active, active.lastRuntimeSequence, "runtime", "driving_"+result, active.challenge.driving.view(now)); err != nil {
				return Yield{}, engine.fail(ctx, active, "trace", err)
			}
		}
		if active.state.facts.ActivityResults == nil {
			active.state.facts.ActivityResults = map[string]string{}
		}
		active.state.facts.ActivityResults[active.challenge.definition.ID] = result
		active.challenge.close()
		active.challenge = nil
		input = scriptruntime.Continue()
	}
	return engine.pump(ctx, active, &input)
}

// A nil clock requests ordinary renewal; continuous mechanics renew at most
// once per second. Final settlement still validates the exact durable lease.
func (engine *Engine) renewEventLease(ctx context.Context, active *activeEvent, lastRenew *time.Time, now time.Time) error {
	if lastRenew != nil && now.Sub(*lastRenew) <= time.Second {
		return nil
	}
	if _, err := engine.repository.RenewScriptEvent(ctx, active.record.RunID, active.record.LeaseToken); err != nil {
		return engine.fail(ctx, active, "lease", err)
	}
	if lastRenew != nil {
		*lastRenew = now
	}
	return nil
}

func (engine *Engine) pump(ctx context.Context, active *activeEvent, input *scriptruntime.Input) (Yield, error) {
	for {
		if input != nil {
			if err := engine.recordTrace(ctx, active, active.lastRuntimeSequence, "controller", input.Type, input); err != nil {
				return Yield{}, engine.fail(ctx, active, "trace", err)
			}
		}
		event, err := active.session.Exchange(ctx, input)
		input = nil
		if err != nil {
			return Yield{}, engine.fail(ctx, active, "runtime", err)
		}
		if err := engine.recordTrace(ctx, active, event.Sequence, "runtime", event.Type, event); err != nil {
			return Yield{}, engine.fail(ctx, active, "trace", err)
		}
		active.lastRuntimeSequence = event.Sequence
		switch event.Type {
		case "nodeStart", "nodeComplete":
			continue
		case "query":
			value, err := active.state.resolveQuery(event)
			if err != nil {
				return Yield{}, engine.fail(ctx, active, "query", err)
			}
			inputValue := scriptruntime.QueryResult(*event.QueryID, value)
			input = &inputValue
		case "command":
			switch {
			case event.Name == "start_combat":
				if len(event.Arguments) != 1 || event.Arguments[0].Value == nil {
					return Yield{}, engine.fail(ctx, active, "combat", errors.New("combat ID missing"))
				}
				attempt, err := newCombat(*event.Arguments[0].Value)
				if err != nil {
					return Yield{}, engine.fail(ctx, active, "combat", err)
				}
				now := time.Now()
				if engine.now != nil {
					now = engine.now()
				}
				attempt.lastRenew = now
				attempt.created = now
				active.combat = attempt
				active.visibleYielded = true
				return active.combatYield(now), nil
			case event.Name == "start_challenge":
				if len(event.Arguments) != 1 || event.Arguments[0].Value == nil {
					return Yield{}, engine.fail(ctx, active, "challenge", errors.New("challenge ID is missing"))
				}
				attempt, err := newChallenge(*event.Arguments[0].Value)
				if err != nil {
					return Yield{}, engine.fail(ctx, active, "challenge", err)
				}
				active.challenge = attempt
				if attempt.race != nil {
					engine.mu.Lock()
					service := engine.raceService
					engine.mu.Unlock()
					if service == nil {
						return Yield{}, engine.fail(ctx, active, "race", errors.New("race service unavailable"))
					}
					attempt.race.service, attempt.race.token = service, attempt.token
					attempt.race.accountID, attempt.race.characterID, attempt.race.runID = active.record.AccountID, active.record.CharacterID, active.record.RunID
				}
				if attempt.delivery != nil {
					engine.mu.Lock()
					service := engine.deliveryService
					engine.mu.Unlock()
					if service == nil {
						return Yield{}, engine.fail(ctx, active, "delivery", errors.New("delivery service unavailable"))
					}
					attempt.delivery.service = service
					attempt.delivery.token = attempt.token
					attempt.delivery.accountID = active.record.AccountID
					attempt.delivery.characterID = active.record.CharacterID
					attempt.delivery.runID = active.record.RunID
				}
				delete(active.state.facts.ActivityResults, attempt.definition.ID)
				active.visibleYielded = true
				now := time.Now()
				if engine.now != nil {
					now = engine.now()
				}
				return active.challengeYield(now), nil
			case durableCommands[event.Name]:
				if err := active.state.stage(event); err != nil {
					return Yield{}, engine.fail(ctx, active, "effect", err)
				}
				continued := scriptruntime.Continue()
				input = &continued
			case event.Name == "complete":
				active.completionRequested = true
				continued := scriptruntime.Continue()
				input = &continued
			case event.Name == "pass_trigger":
				if active.visibleYielded {
					return Yield{}, engine.fail(ctx, active, "late_trigger_pass", errors.New("trigger candidates may only pass before a player-visible yield"))
				}
				newRevision, err := engine.repository.PassScriptEvent(
					ctx, active.record.RunID, active.record.LeaseToken,
					active.record.State.Revision, active.state.effects,
				)
				if err != nil {
					return Yield{}, engine.fail(ctx, active, "pass", err)
				}
				active.state.committed(newRevision)
				engine.notifyCommitted(active)
				engine.remove(active)
				_ = active.session.Close()
				excluded := append(append([]int64(nil), active.excludedVersionIDs...), active.record.VersionID)
				next, err := engine.startCandidate(
					ctx, active.record.AccountID, active.record.CharacterID,
					active.record.Trigger, active.state.facts, excluded,
				)
				if errors.Is(err, store.ErrNotFound) {
					yield := active.yield(scriptruntime.Event{
						Type: "declined", Sequence: event.Sequence, Name: "pass_trigger",
					})
					state := cloneState(active.state.CharacterScriptState)
					yield.State = &state
					return yield, nil
				}
				return next, err
			case externalCommands[event.Name]:
				if event.Name == "start_activity" && active.record.ScriptSlug == "story-s1-nozomi-park-rescue" && len(event.Arguments) == 1 && event.Arguments[0].Value != nil {
					switch *event.Arguments[0].Value {
					case "s1.jd00.nozomi-park-rescue-main.scene":
						active.parkLeadFrames = 230
					case "s1.jd00.nozomi-park-rescue-alternate.scene":
						active.parkLeadFrames = 220
					}
				}
				active.visibleYielded = true
				return active.yield(event), nil
			default:
				return Yield{}, engine.fail(ctx, active, "command", fmt.Errorf("command %q has no runtime disposition", event.Name))
			}
		case "line":
			if _, found := active.lines[event.LineID]; !found {
				return Yield{}, engine.fail(ctx, active, "line", fmt.Errorf("compiled line %q is unavailable", event.LineID))
			}
			active.visibleYielded = true
			return active.yield(event), nil
		case "options":
			options, err := presentOptions(active.lines, event.Options)
			if err != nil {
				return Yield{}, engine.fail(ctx, active, "options", err)
			}
			active.visibleYielded = true
			yield := active.yield(event)
			yield.Options = options
			return yield, nil
		case "cancelled":
			if err := engine.repository.CancelScriptEvent(ctx, active.record.RunID, active.record.LeaseToken); err != nil {
				return Yield{}, engine.fail(ctx, active, "cancel", err)
			}
			engine.remove(active)
			_ = active.session.Close()
			return active.yield(event), nil
		case "complete":
			if !active.completionRequested {
				return Yield{}, engine.fail(ctx, active, "completion_required", errors.New("script ended without the explicit complete command"))
			}
			newRevision, err := engine.repository.CompleteScriptEvent(
				ctx, active.record.RunID, active.record.LeaseToken,
				active.record.State.Revision, active.state.effects,
			)
			if err != nil {
				return Yield{}, engine.fail(ctx, active, "commit", err)
			}
			active.state.committed(newRevision)
			engine.notifyCommitted(active)
			engine.remove(active)
			_ = active.session.Close()
			yield := active.yield(event)
			state := cloneState(active.state.CharacterScriptState)
			yield.State = &state
			return yield, nil
		default:
			return Yield{}, engine.fail(ctx, active, "protocol", fmt.Errorf("unexpected runtime event %q", event.Type))
		}
	}
}

func (engine *Engine) recordTrace(
	ctx context.Context,
	active *activeEvent,
	runtimeSequence int,
	direction, kind string,
	payload any,
) error {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode script event trace: %w", err)
	}
	step := store.ScriptEventTraceStep{
		Ordinal: active.traceOrdinal + 1, RuntimeSequence: runtimeSequence,
		Direction: direction, Kind: kind, Payload: encoded,
	}
	if err := engine.repository.RecordScriptEventStep(
		ctx, active.record.RunID, active.record.LeaseToken, step,
	); err != nil {
		return err
	}
	active.traceOrdinal = step.Ordinal
	return nil
}

func presentOptions(lines map[string]scriptcontent.CompiledLine, options []scriptruntime.Option) ([]scriptcontent.PresentedOption, error) {
	presented := make([]scriptcontent.PresentedOption, 0, len(options))
	seen := make(map[int]bool, len(options))
	available := false
	for _, option := range options {
		if seen[option.ID] {
			return nil, fmt.Errorf("Yarn runtime emitted duplicate option ID %d", option.ID)
		}
		seen[option.ID] = true
		line, found := lines[option.LineID]
		if !found || line.Text == nil {
			return nil, fmt.Errorf("compiled option line %q is unavailable", option.LineID)
		}
		available = available || option.IsAvailable
		presented = append(presented, scriptcontent.PresentedOption{
			ID: option.ID, IsAvailable: option.IsAvailable,
			Substitutions: append([]string(nil), option.Substitutions...),
			Line:          line,
		})
	}
	if !available {
		return nil, errors.New("Yarn runtime emitted no available options")
	}
	return presented, nil
}

func (active *activeEvent) yield(event scriptruntime.Event) Yield {
	yield := Yield{
		RunID: active.record.RunID, ScriptID: active.record.ScriptID,
		VersionID: active.record.VersionID, ScriptSlug: active.record.ScriptSlug,
		RuntimeEvent: event,
	}
	if event.Type == "line" {
		if line, found := active.lines[event.LineID]; found {
			lineCopy := line
			yield.Line = &lineCopy
		}
	}
	return yield
}

func (engine *Engine) fail(ctx context.Context, active *activeEvent, code string, cause error) error {
	engine.remove(active)
	_ = active.session.Close()
	return engine.recordFailure(ctx, active.record, code, cause)
}

func (engine *Engine) recordFailure(ctx context.Context, record store.PublishedScriptEvent, code string, cause error) error {
	// A request deadline can itself be the cause. Using that expired context
	// here leaves the durable lease active after the in-memory session is gone,
	// blocking retries until expiry. Failure settlement needs its own bounded
	// cleanup deadline; it never commits the event's staged effects.
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := engine.repository.FailScriptEvent(cleanupCtx, record.RunID, record.LeaseToken, code, cause.Error()); err != nil && !errors.Is(err, store.ErrScriptEventEnded) {
		return fmt.Errorf("%v; record script failure: %w", cause, err)
	}
	return cause
}

func (engine *Engine) remove(active *activeEvent) {
	engine.mu.Lock()
	delete(engine.active, active.record.RunID)
	engine.mu.Unlock()
	active.challenge.close()
}

func cloneState(input store.CharacterScriptState) store.CharacterScriptState {
	result := input
	if input.NativeDialogue != nil {
		snapshot := input.NativeDialogue.Clone()
		result.NativeDialogue = &snapshot
	}
	result.Flags = make(map[string]bool, len(input.Flags))
	for key, value := range input.Flags {
		result.Flags[key] = value
	}
	result.Progress = make(map[string]float64, len(input.Progress))
	for key, value := range input.Progress {
		result.Progress[key] = value
	}
	result.Inventory = make(map[string]int, len(input.Inventory))
	for key, value := range input.Inventory {
		result.Inventory[key] = value
	}
	return result
}

func cloneFacts(input WorldFacts) WorldFacts {
	result := input
	result.ActorPresence = cloneMap(input.ActorPresence)
	result.ObjectExistence = cloneMap(input.ObjectExistence)
	result.ActivityResults = cloneMap(input.ActivityResults)
	result.ActorStates = cloneNestedMap(input.ActorStates)
	result.ActorBounds = cloneNestedMap(input.ActorBounds)
	return result
}

func cloneMap[K comparable, V any](input map[K]V) map[K]V {
	result := make(map[K]V, len(input))
	for key, value := range input {
		result[key] = value
	}
	return result
}

func cloneNestedMap[V any](input map[string]map[string]V) map[string]map[string]V {
	result := make(map[string]map[string]V, len(input))
	for key, values := range input {
		result[key] = cloneMap(values)
	}
	return result
}

var queryNames = map[string]bool{
	"combat_result":    true,
	"challenge_result": true,
	"play_mode":        true, "opening_completed": true, "game_day": true,
	"game_minute":       true,
	"native_value":      true,
	"native_story_step": true,
	"flag_set":          true, "progress_value": true, "has_item": true, "yen": true,
	"actor_present": true, "in_scene": true, "game_hour": true,
	"game_date_on_or_after": true,
	"random_integer":        true,
	"actor_in_bounds":       true,
}

var durableCommands = map[string]bool{
	"travel_story":       true,
	"advance_story_time": true,
	"record_game_day":    true,
	"record_game_minute": true,
	"set_native_value":   true,
	"set_flag":           true, "clear_flag": true, "set_progress": true, "increment_progress": true,
	"give_item": true, "remove_item": true, "grant_yen": true, "spend_yen": true,
}

var externalCommands = map[string]bool{
	"start_combat":       true,
	"start_challenge":    true,
	"play_player_motion": true, "look_at_actor": true, "clear_actor_look": true,
	"start_camera": true, "stop_camera": true,
	"play_sequence": true, "start_activity": true,
}
