package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/dialoguestate"
	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
)

const ScriptEventLeaseDuration = 5 * time.Minute

// The ship's staff roll has no intermediate controller responses during its
// 16,040 ticks at 30 Hz. Allow its playback plus the usual load/response grace.
func initialScriptEventLease(slug string) time.Duration {
	if slug == "story-s1-closing-credits" {
		return 9*time.Minute + ScriptEventLeaseDuration
	}
	return ScriptEventLeaseDuration
}

type PublishedScriptEvent struct {
	RunID        int64                         `json:"runId"`
	LeaseToken   string                        `json:"-"`
	LeaseExpires time.Time                     `json:"leaseExpiresAt"`
	AccountID    int64                         `json:"accountId"`
	CharacterID  int64                         `json:"characterId"`
	ModeRevision int64                         `json:"-"`
	ScriptID     int64                         `json:"scriptId"`
	ScriptSlug   string                        `json:"scriptSlug"`
	VersionID    int64                         `json:"versionId"`
	EntryNode    string                        `json:"entryNode"`
	Trigger      scriptcontent.TriggerSelector `json:"trigger"`
	Program      []byte                        `json:"-"`
	Lines        []scriptcontent.CompiledLine  `json:"lines"`
	State        CharacterScriptState          `json:"state"`
}

type CharacterScriptState struct {
	Destination      *scriptcontent.StoryDestination `json:"destination,omitempty"`
	PlayMode         string                          `json:"playMode"`
	OpeningCompleted bool                            `json:"openingCompleted"`
	Revision         int64                           `json:"revision"`
	Scene            string                          `json:"scene"`
	Yen              int64                           `json:"yen"`
	Flags            map[string]bool                 `json:"flags"`
	Progress         map[string]float64              `json:"progress"`
	Inventory        map[string]int                  `json:"inventory"`
	NativeDialogue   *dialoguestate.Snapshot         `json:"nativeDialogue,omitempty"`
	StoryTimeMs      *int64                          `json:"storyTimeMs,omitempty"`
}

type ScriptEffect struct {
	Sequence  int                              `json:"sequence"`
	Name      string                           `json:"name"`
	Arguments []scriptcontent.CompiledArgument `json:"arguments"`
}

// ScriptEventTraceStep is one immutable runtime emission or controller input
// in the exact order observed by the authoritative event engine.
type ScriptEventTraceStep struct {
	Ordinal         int
	RuntimeSequence int
	Direction       string
	Kind            string
	Payload         json.RawMessage
}

type triggerCandidate struct {
	scriptID, versionID int64
	slug, entryNode     string
	priority            int
	sourceText          string
	usesNativeState     bool
}

// TriggerCandidateMeta describes a published trigger candidate before a run
// row is created, allowing the engine to pre-filter pure leading pass guards.
type TriggerCandidateMeta struct {
	ScriptID        int64
	VersionID       int64
	Slug            string
	EntryNode       string
	SourceText      string
	UsesNativeState bool
}

// TriggerCandidateFilter returns true when a candidate is provably guaranteed
// to pass with zero side effects under the given character state.
type TriggerCandidateFilter func(meta TriggerCandidateMeta, state CharacterScriptState) bool

func listPublishedTriggers(
	ctx context.Context,
	tx *sql.Tx,
	selector scriptcontent.TriggerSelector,
	excludedVersionIDs map[int64]bool,
) ([]triggerCandidate, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT s.id, s.slug, v.id, t.node_id, t.priority, COALESCE(v.source_text, ''),
		       EXISTS (SELECT 1 FROM script_version_dependencies d
		               WHERE d.version_id=v.id AND d.kind='native-value')
		FROM scripts s
		JOIN script_versions v ON v.id = s.current_published_version_id
		JOIN script_version_triggers t ON t.version_id = v.id
		WHERE v.status = 'published'
		  AND s.archived_at IS NULL
		  AND v.content_format = 'yarn'
		  AND v.compile_status = 'valid'
		  AND v.command_schema_version = $1
		  AND t.kind = $2
		  AND t.area IS NOT DISTINCT FROM NULLIF($3, '')
		  AND t.actor IS NOT DISTINCT FROM NULLIF($4, '')
		  AND t.object_key IS NOT DISTINCT FROM NULLIF($5, '')
		  AND t.activity_key IS NOT DISTINCT FROM NULLIF($6, '')
		ORDER BY t.priority DESC, v.id`,
		scriptcontent.YarnCommandSchemaVersion, selector.Kind, selector.Area,
		selector.Actor, selector.Object, selector.Activity,
	)
	if err != nil {
		return nil, fmt.Errorf("resolve published script trigger: %w", err)
	}
	defer rows.Close()
	candidates := make([]triggerCandidate, 0, 4)
	for rows.Next() {
		var candidate triggerCandidate
		if err := rows.Scan(
			&candidate.scriptID, &candidate.slug, &candidate.versionID,
			&candidate.entryNode, &candidate.priority, &candidate.sourceText, &candidate.usesNativeState,
		); err != nil {
			return nil, fmt.Errorf("scan published script trigger: %w", err)
		}
		if excludedVersionIDs[candidate.versionID] {
			continue
		}
		candidates = append(candidates, candidate)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return candidates, nil
}

func loadCompiledScriptVersion(ctx context.Context, tx *sql.Tx, versionID int64) ([]byte, []scriptcontent.CompiledLine, error) {
	var program []byte
	var encodedLines []byte
	if err := tx.QueryRowContext(ctx, `
		SELECT compiled_program, compiler_lines
		FROM script_versions
		WHERE id = $1`, versionID,
	).Scan(&program, &encodedLines); err != nil {
		return nil, nil, fmt.Errorf("load compiled script version %d: %w", versionID, err)
	}
	var lines []scriptcontent.CompiledLine
	if err := json.Unmarshal(encodedLines, &lines); err != nil {
		return nil, nil, fmt.Errorf("decode published script lines: %w", err)
	}
	return program, lines, nil
}

func (s *Store) StartPublishedScriptEvent(
	ctx context.Context,
	accountID, characterID int64,
	requested scriptcontent.TriggerSelector,
) (PublishedScriptEvent, error) {
	return s.StartPublishedScriptEventExcluding(ctx, accountID, characterID, requested, nil)
}

// StartPublishedScriptEventExcluding starts the highest-priority matching
// candidate not already passed during the same trigger dispatch.
func (s *Store) StartPublishedScriptEventExcluding(
	ctx context.Context,
	accountID, characterID int64,
	requested scriptcontent.TriggerSelector,
	excludedVersionIDs []int64,
) (PublishedScriptEvent, error) {
	event, _, _, _, err := s.StartPublishedScriptEventFiltered(
		ctx, accountID, characterID, requested, excludedVersionIDs, nil,
	)
	return event, err
}

// StartPublishedScriptEventFiltered resolves matching trigger candidates in
// priority order within a single transaction, optionally skipping candidates
// whose pure leading pass guards already hold under the character's current
// state. When all matching candidates are skipped by shouldSkip, allSkipped is
// true and no script_event_runs row is inserted.
func (s *Store) StartPublishedScriptEventFiltered(
	ctx context.Context,
	accountID, characterID int64,
	requested scriptcontent.TriggerSelector,
	excludedVersionIDs []int64,
	shouldSkip TriggerCandidateFilter,
) (PublishedScriptEvent, TriggerCandidateMeta, CharacterScriptState, bool, error) {
	selector, err := scriptcontent.NormalizeTriggerSelector(requested)
	if err != nil {
		return PublishedScriptEvent{}, TriggerCandidateMeta{}, CharacterScriptState{}, false, err
	}
	ownerKey, err := s.scriptEventOwner(ctx)
	if err != nil {
		return PublishedScriptEvent{}, TriggerCandidateMeta{}, CharacterScriptState{}, false, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return PublishedScriptEvent{}, TriggerCandidateMeta{}, CharacterScriptState{}, false, err
	}
	defer tx.Rollback()

	var state CharacterScriptState
	var mode string
	var modeRevision int64
	if err := tx.QueryRowContext(ctx, `
		SELECT character.world_id, character.yen, character.play_mode, character.mode_revision, character.opening_completed
		FROM characters character
		WHERE character.id=$1 AND character.account_id=$2 AND character.deleted_at IS NULL
		FOR UPDATE`, characterID, accountID).Scan(&state.Scene, &state.Yen, &mode, &modeRevision, &state.OpeningCompleted); errors.Is(err, sql.ErrNoRows) {
		return PublishedScriptEvent{}, TriggerCandidateMeta{}, CharacterScriptState{}, false, ErrNotFound
	} else if err != nil {
		return PublishedScriptEvent{}, TriggerCandidateMeta{}, CharacterScriptState{}, false, err
	}
	state.PlayMode = mode
	if err := expireAbandonedScriptEvent(ctx, tx, characterID); err != nil {
		return PublishedScriptEvent{}, TriggerCandidateMeta{}, CharacterScriptState{}, false, err
	}
	excluded := make(map[int64]bool, len(excludedVersionIDs))
	for _, versionID := range excludedVersionIDs {
		excluded[versionID] = true
	}
	candidates, err := listPublishedTriggers(ctx, tx, selector, excluded)
	if err != nil {
		return PublishedScriptEvent{}, TriggerCandidateMeta{}, CharacterScriptState{}, false, err
	}
	if len(candidates) == 0 {
		return PublishedScriptEvent{}, TriggerCandidateMeta{}, CharacterScriptState{}, false, ErrNotFound
	}
	if selector.Area != "" {
		state.Scene = selector.Area
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO character_script_state (character_id) VALUES ($1)
		ON CONFLICT (character_id) DO NOTHING`, characterID); err != nil {
		return PublishedScriptEvent{}, TriggerCandidateMeta{}, CharacterScriptState{}, false, err
	}
	if err := tx.QueryRowContext(ctx, `
		SELECT revision FROM character_script_state WHERE character_id=$1 FOR UPDATE`,
		characterID,
	).Scan(&state.Revision); err != nil {
		return PublishedScriptEvent{}, TriggerCandidateMeta{}, CharacterScriptState{}, false, err
	}
	state.Flags, state.Progress, state.Inventory = map[string]bool{}, map[string]float64{}, map[string]int{}
	if err := loadCharacterScriptState(ctx, tx, characterID, &state); err != nil {
		return PublishedScriptEvent{}, TriggerCandidateMeta{}, CharacterScriptState{}, false, err
	}

	var cachedNative *dialoguestate.Snapshot
	var selected *triggerCandidate
	var lastSkipped TriggerCandidateMeta
	skippedAny := false

	for i := range candidates {
		if i+1 < len(candidates) && candidates[i].priority == candidates[i+1].priority {
			return PublishedScriptEvent{}, TriggerCandidateMeta{}, CharacterScriptState{}, false, ErrAmbiguousTrigger
		}
		candidate := candidates[i]
		if candidate.usesNativeState && cachedNative == nil {
			snapshot, err := loadDialogueStateTx(ctx, tx, characterID, mode)
			if err != nil {
				return PublishedScriptEvent{}, TriggerCandidateMeta{}, CharacterScriptState{}, false, err
			}
			cachedNative = &snapshot
		}
		if candidate.usesNativeState {
			state.NativeDialogue = cachedNative
		} else {
			state.NativeDialogue = nil
		}
		meta := TriggerCandidateMeta{
			ScriptID:        candidate.scriptID,
			VersionID:       candidate.versionID,
			Slug:            candidate.slug,
			EntryNode:       candidate.entryNode,
			SourceText:      candidate.sourceText,
			UsesNativeState: candidate.usesNativeState,
		}
		if shouldSkip != nil && shouldSkip(meta, state) {
			lastSkipped = meta
			skippedAny = true
			continue
		}
		selected = &candidates[i]
		break
	}

	if selected == nil {
		// Preserve ErrScriptEventActive even when all candidates were pre-filtered.
		var activeExists bool
		if err := tx.QueryRowContext(ctx, `
			SELECT EXISTS (SELECT 1 FROM script_event_runs WHERE character_id=$1 AND status='running')`,
			characterID,
		).Scan(&activeExists); err != nil {
			return PublishedScriptEvent{}, TriggerCandidateMeta{}, CharacterScriptState{}, false, err
		}
		if activeExists {
			return PublishedScriptEvent{}, TriggerCandidateMeta{}, CharacterScriptState{}, false, ErrScriptEventActive
		}
		if !skippedAny {
			return PublishedScriptEvent{}, TriggerCandidateMeta{}, CharacterScriptState{}, false, ErrNotFound
		}
		if !lastSkipped.UsesNativeState {
			state.NativeDialogue = nil
		}
		return PublishedScriptEvent{}, lastSkipped, state, true, nil
	}

	var nativeRevision *uint64
	if selected.usesNativeState && cachedNative != nil {
		state.NativeDialogue = cachedNative
		nativeRevision = &cachedNative.Revision
	} else {
		state.NativeDialogue = nil
	}
	program, lines, err := loadCompiledScriptVersion(ctx, tx, selected.versionID)
	if err != nil {
		return PublishedScriptEvent{}, TriggerCandidateMeta{}, CharacterScriptState{}, false, err
	}
	token, err := newLeaseToken()
	if err != nil {
		return PublishedScriptEvent{}, TriggerCandidateMeta{}, CharacterScriptState{}, false, err
	}
	expires := time.Now().UTC().Add(initialScriptEventLease(selected.slug))
	var runID int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO script_event_runs (
			character_id,version_id,entry_node,trigger_kind,lease_token,
			lease_expires_at,state_revision,native_dialogue_revision,owner_lock_key
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		RETURNING id`, characterID, selected.versionID, selected.entryNode,
		selector.Kind, token, expires, state.Revision, nativeRevision, ownerKey).Scan(&runID)
	if isUniqueViolation(err) {
		return PublishedScriptEvent{}, TriggerCandidateMeta{}, CharacterScriptState{}, false, ErrScriptEventActive
	}
	if err != nil {
		return PublishedScriptEvent{}, TriggerCandidateMeta{}, CharacterScriptState{}, false, fmt.Errorf("start script event: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return PublishedScriptEvent{}, TriggerCandidateMeta{}, CharacterScriptState{}, false, err
	}
	return PublishedScriptEvent{
		RunID: runID, LeaseToken: token, LeaseExpires: expires,
		AccountID: accountID, CharacterID: characterID,
		ModeRevision: modeRevision,
		ScriptID:     selected.scriptID, ScriptSlug: selected.slug,
		VersionID: selected.versionID, EntryNode: selected.entryNode,
		Trigger: selector, Program: program, Lines: lines, State: state,
	}, TriggerCandidateMeta{}, CharacterScriptState{}, false, nil
}

func loadCharacterScriptState(ctx context.Context, tx *sql.Tx, characterID int64, state *CharacterScriptState) error {
	flagRows, err := tx.QueryContext(ctx, `SELECT key,value FROM character_story_flags WHERE character_id=$1`, characterID)
	if err != nil {
		return err
	}
	for flagRows.Next() {
		var key string
		var value bool
		if err := flagRows.Scan(&key, &value); err != nil {
			flagRows.Close()
			return err
		}
		state.Flags[key] = value
	}
	if err := flagRows.Close(); err != nil {
		return err
	}
	progressRows, err := tx.QueryContext(ctx, `SELECT key,value FROM character_story_progress WHERE character_id=$1`, characterID)
	if err != nil {
		return err
	}
	for progressRows.Next() {
		var key string
		var value float64
		if err := progressRows.Scan(&key, &value); err != nil {
			progressRows.Close()
			return err
		}
		state.Progress[key] = value
	}
	if err := progressRows.Close(); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT item_key,quantity FROM character_inventory WHERE character_id=$1`, characterID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		var quantity int
		if err := rows.Scan(&key, &quantity); err != nil {
			return err
		}
		state.Inventory[key] = quantity
	}
	return rows.Err()
}

func (s *Store) RenewScriptEvent(ctx context.Context, runID int64, token string) (time.Time, error) {
	ownerKey, err := s.scriptEventOwner(ctx)
	if err != nil {
		return time.Time{}, err
	}
	expires := time.Now().UTC().Add(ScriptEventLeaseDuration)
	var saved time.Time
	err = s.db.QueryRowContext(ctx, `
		UPDATE script_event_runs SET lease_expires_at=$3,updated_at=now()
		WHERE id=$1 AND lease_token=$2 AND status='active' AND lease_expires_at > now() AND owner_lock_key=$4
		RETURNING lease_expires_at`, runID, token, expires, ownerKey).Scan(&saved)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, ErrScriptEventEnded
	}
	return saved, err
}

func (s *Store) RecordScriptEventStep(ctx context.Context, runID int64, token string, step ScriptEventTraceStep) error {
	if step.Ordinal <= 0 || step.RuntimeSequence < 0 ||
		(step.Direction != "runtime" && step.Direction != "controller") ||
		strings.TrimSpace(step.Kind) == "" || !json.Valid(step.Payload) {
		return errors.New("invalid script event trace step")
	}
	var payloadObject map[string]any
	if err := json.Unmarshal(step.Payload, &payloadObject); err != nil || payloadObject == nil {
		return errors.New("script event trace payload must be a JSON object")
	}
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO script_event_trace (
			run_id,ordinal,runtime_sequence,direction,kind,payload
		)
		SELECT id,$3,$4,$5,$6,$7
		FROM script_event_runs
		WHERE id=$1 AND lease_token=$2 AND status='active'
		  AND lease_expires_at > now()`, runID, token, step.Ordinal,
		step.RuntimeSequence, step.Direction, step.Kind, step.Payload)
	if err != nil {
		return fmt.Errorf("record script event trace step: %w", err)
	}
	if count, _ := result.RowsAffected(); count != 1 {
		return ErrScriptEventEnded
	}
	return nil
}

func (s *Store) CancelScriptEvent(ctx context.Context, runID int64, token string) error {
	result, err := s.db.ExecContext(ctx, `
		UPDATE script_event_runs
		SET status='cancelled',finished_at=now(),updated_at=now()
		WHERE id=$1 AND lease_token=$2 AND status='active'`, runID, token)
	if err != nil {
		return err
	}
	if count, _ := result.RowsAffected(); count != 1 {
		return ErrScriptEventEnded
	}
	return nil
}

func (s *Store) FailScriptEvent(ctx context.Context, runID int64, token, code, message string) error {
	code, message = strings.TrimSpace(code), strings.TrimSpace(message)
	if code == "" || message == "" {
		return errors.New("script event failure code and message are required")
	}
	result, err := s.db.ExecContext(ctx, `
		UPDATE script_event_runs
		SET status='failed',failure_code=$3,failure_message=$4,finished_at=now(),updated_at=now()
		WHERE id=$1 AND lease_token=$2 AND status='active'`, runID, token, code, message)
	if err != nil {
		return err
	}
	if count, _ := result.RowsAffected(); count != 1 {
		return ErrScriptEventEnded
	}
	return nil
}

func (s *Store) CompleteScriptEvent(
	ctx context.Context,
	runID int64,
	token string,
	expectedRevision int64,
	effects []ScriptEffect,
) (int64, error) {
	return s.finishScriptEvent(ctx, runID, token, expectedRevision, effects, "completed", true)
}

// PassScriptEvent commits explicit gate-state effects while recording that the
// candidate declined the trigger so dispatch may continue at lower priority.
func (s *Store) PassScriptEvent(
	ctx context.Context,
	runID int64,
	token string,
	expectedRevision int64,
	effects []ScriptEffect,
) (int64, error) {
	return s.finishScriptEvent(ctx, runID, token, expectedRevision, effects, "passed", false)
}

func (s *Store) finishScriptEvent(
	ctx context.Context,
	runID int64,
	token string,
	expectedRevision int64,
	effects []ScriptEffect,
	status string,
	completionRequested bool,
) (int64, error) {
	if status != "completed" && status != "passed" {
		return 0, errors.New("invalid script event terminal status")
	}
	ownerKey, err := s.scriptEventOwner(ctx)
	if err != nil {
		return 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var characterID, revision int64
	// Match event-start and mode-switch lock order: character, then run/state.
	// A settlement can also update character money/location; taking state first
	// would deadlock against a mode swap holding the character row.
	if err = tx.QueryRowContext(ctx,
		"SELECT character_id FROM script_event_runs WHERE id=$1 AND lease_token=$2",
		runID, token).Scan(&characterID); errors.Is(err, sql.ErrNoRows) {
		return 0, ErrScriptEventEnded
	} else if err != nil {
		return 0, err
	}
	var mode string
	if err = tx.QueryRowContext(ctx, "SELECT play_mode FROM characters WHERE id=$1 AND deleted_at IS NULL FOR UPDATE",
		characterID).Scan(&mode); err != nil {
		return 0, err
	}
	var nativeRevision sql.NullInt64
	err = tx.QueryRowContext(ctx, `
		SELECT run.character_id,state.revision,run.native_dialogue_revision
		FROM script_event_runs run
		JOIN character_script_state state ON state.character_id=run.character_id
		WHERE run.id=$1 AND run.lease_token=$2 AND run.status='active'
		  AND run.lease_expires_at > now() AND run.state_revision=$3 AND run.owner_lock_key=$4
		FOR UPDATE OF run,state`, runID, token, expectedRevision, ownerKey).Scan(&characterID, &revision, &nativeRevision)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrScriptEventEnded
	}
	if err != nil {
		return 0, err
	}
	if revision != expectedRevision {
		return 0, ErrRevisionConflict
	}
	var nativeSnapshot *dialoguestate.Snapshot
	if nativeRevision.Valid {
		snapshot, err := loadDialogueStateTx(ctx, tx, characterID, mode)
		if err != nil {
			return 0, err
		}
		if snapshot.Revision != uint64(nativeRevision.Int64) {
			return 0, ErrRevisionConflict
		}
		nativeSnapshot = &snapshot
	}
	nativeChanged := false
	lastSequence := 0
	for _, effect := range effects {
		if effect.Sequence <= lastSequence {
			return 0, errors.New("script effects must have strictly increasing sequence numbers")
		}
		lastSequence = effect.Sequence
		arguments, _ := json.Marshal(effect.Arguments)
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO script_event_effects (run_id,sequence,command_name,arguments)
			VALUES ($1,$2,$3,$4)`, runID, effect.Sequence, effect.Name, arguments); err != nil {
			return 0, err
		}
		var effectErr error
		if effect.Name == "set_native_value" {
			effectErr = applyNativeScriptEffect(nativeSnapshot, effect)
			nativeChanged = true
		} else {
			effectErr = applyScriptEffect(ctx, tx, characterID, runID, effect)
		}
		if effectErr != nil {
			return 0, fmt.Errorf("apply %s at sequence %d: %w", effect.Name, effect.Sequence, effectErr)
		}
	}
	if nativeChanged {
		if err := saveScriptDialogueState(ctx, tx, characterID, *nativeSnapshot); err != nil {
			return 0, err
		}
	}
	newRevision := revision
	if len(effects) > 0 {
		newRevision++
		if _, err := tx.ExecContext(ctx, `
			UPDATE character_script_state SET revision=$2,updated_at=now() WHERE character_id=$1`,
			characterID, newRevision); err != nil {
			return 0, err
		}
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE script_event_runs
		SET status=$2,completion_requested=$3,finished_at=now(),updated_at=now()
		WHERE id=$1`, runID, status, completionRequested); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return newRevision, nil
}

func applyScriptEffect(ctx context.Context, tx *sql.Tx, characterID, runID int64, effect ScriptEffect) error {
	argument := func(index int, expected string) (string, error) {
		if index >= len(effect.Arguments) || !effect.Arguments[index].IsStatic ||
			effect.Arguments[index].Value == nil || effect.Arguments[index].Type != expected {
			return "", fmt.Errorf("argument %d must be a static %s", index+1, expected)
		}
		return *effect.Arguments[index].Value, nil
	}
	switch effect.Name {
	case "travel_story":
		id, err := argument(0, "string")
		if err != nil || len(effect.Arguments) != 1 {
			return errors.New("expected one reviewed Story destination")
		}
		destination, err := scriptcontent.ResolveStoryDestination(id)
		if err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, `UPDATE characters SET world_id=$2,x=$3,y=$4,z=$5,yaw=$6,location_updated_at=now(),updated_at=now()
			WHERE id=$1 AND play_mode='story' AND opening_completed`, characterID, destination.WorldID, destination.Position[0], destination.Position[1], destination.Position[2], destination.Yaw)
		if err != nil {
			return err
		}
		if count, _ := result.RowsAffected(); count != 1 {
			return ErrRevisionConflict
		}
		return nil
	case "set_story_clock":
		if len(effect.Arguments) != 1 {
			return errors.New("expected one resolved Story timestamp")
		}
		value, err := argument(0, "string")
		if err != nil {
			return err
		}
		target, err := time.Parse(time.RFC3339, value)
		if err != nil || target.Location() != time.UTC {
			return errors.New("invalid resolved Story timestamp")
		}
		result, err := tx.ExecContext(ctx, `UPDATE characters SET story_time_ms=$2,updated_at=now()
			WHERE id=$1 AND play_mode='story' AND opening_completed AND story_time_ms<=$2`, characterID, target.UnixMilli())
		if err != nil {
			return err
		}
		if count, _ := result.RowsAffected(); count != 1 {
			return ErrRevisionConflict
		}
		return nil
	case "set_flag", "clear_flag":
		if len(effect.Arguments) != 1 {
			return errors.New("expected one argument")
		}
		key, err := argument(0, "string")
		if err != nil {
			return err
		}
		if effect.Name == "clear_flag" {
			_, err = tx.ExecContext(ctx, `DELETE FROM character_story_flags WHERE character_id=$1 AND key=$2`, characterID, key)
		} else {
			_, err = tx.ExecContext(ctx, `INSERT INTO character_story_flags (character_id,key,value) VALUES ($1,$2,true)
				ON CONFLICT (character_id,key) DO UPDATE SET value=true,updated_at=now()`, characterID, key)
		}
		return err
	case "set_progress", "increment_progress":
		if len(effect.Arguments) != 2 {
			return errors.New("expected two arguments")
		}
		key, err := argument(0, "string")
		if err != nil {
			return err
		}
		valueText, err := argument(1, "number")
		if err != nil {
			return err
		}
		value, err := strconv.ParseFloat(valueText, 64)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
			return errors.New("progress value must be a finite number")
		}
		if effect.Name == "increment_progress" {
			if value <= 0 {
				return errors.New("progress increment must be a positive finite number")
			}
			_, err = tx.ExecContext(ctx, `INSERT INTO character_story_progress (character_id,key,value) VALUES ($1,$2,$3)
				ON CONFLICT (character_id,key) DO UPDATE SET value=character_story_progress.value+EXCLUDED.value,updated_at=now()`, characterID, key, value)
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO character_story_progress (character_id,key,value) VALUES ($1,$2,$3)
			ON CONFLICT (character_id,key) DO UPDATE SET value=EXCLUDED.value,updated_at=now()`, characterID, key, value)
		return err
	case "grant_yen", "spend_yen":
		if len(effect.Arguments) != 2 {
			return errors.New("expected amount and reason")
		}
		amount, err := integerArgument(argument, 0)
		if err != nil || amount <= 0 {
			return errors.New("yen amount must be a positive integer")
		}
		reason, err := argument(1, "string")
		if err != nil || strings.TrimSpace(reason) == "" {
			return errors.New("yen reason is required")
		}
		delta := amount
		kind := "yen_credit"
		if effect.Name == "spend_yen" {
			delta, kind = -amount, "yen_spend"
		}
		var balance int64
		err = tx.QueryRowContext(ctx, `UPDATE characters SET yen=yen+$2,updated_at=now()
			WHERE id=$1 AND deleted_at IS NULL AND yen+$2 >= 0 RETURNING yen`, characterID, delta).Scan(&balance)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrInsufficient
		}
		if err != nil {
			return err
		}
		return recordEconomyEvent(ctx, tx, characterID, effectEventKey(runID, effect.Sequence), kind, "", 0, delta, reason)
	case "give_item", "remove_item":
		if len(effect.Arguments) != 2 {
			return errors.New("expected item and quantity")
		}
		item, err := argument(0, "string")
		if err != nil {
			return err
		}
		quantity, err := integerArgument(argument, 1)
		if err != nil || quantity <= 0 || quantity > math.MaxInt32 {
			return errors.New("item quantity must be a positive integer")
		}
		return applyItemEffect(ctx, tx, characterID, runID, effect, item, int(quantity))
	default:
		return fmt.Errorf("command %q is not a durable script effect", effect.Name)
	}
}

func integerArgument(argument func(int, string) (string, error), index int) (int64, error) {
	text, err := argument(index, "number")
	if err != nil {
		return 0, err
	}
	value, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) || math.Trunc(value) != value ||
		value > float64(scriptcontent.YarnMaxSafeInteger) || value < -float64(scriptcontent.YarnMaxSafeInteger) {
		return 0, errors.New("value must be an exactly representable Yarn integer")
	}
	return int64(value), nil
}

func applyItemEffect(ctx context.Context, tx *sql.Tx, characterID, runID int64, effect ScriptEffect, item string, quantity int) error {
	if effect.Name == "give_item" {
		var newQuantity int
		err := tx.QueryRowContext(ctx, `INSERT INTO character_inventory (character_id,item_key,quantity)
			SELECT $1,key,$3 FROM item_definitions WHERE key=$2 AND $3 <= max_stack
			ON CONFLICT (character_id,item_key) DO UPDATE
			SET quantity=character_inventory.quantity+EXCLUDED.quantity,updated_at=now()
			WHERE character_inventory.quantity+EXCLUDED.quantity <=
				(SELECT max_stack FROM item_definitions WHERE key=EXCLUDED.item_key)
			RETURNING quantity`, characterID, item, quantity).Scan(&newQuantity)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrInsufficient
		}
		if err != nil {
			return err
		}
		return recordEconomyEvent(ctx, tx, characterID, effectEventKey(runID, effect.Sequence), "item_grant", item, quantity, 0, "script event")
	}
	var current int
	err := tx.QueryRowContext(ctx, `SELECT quantity FROM character_inventory
		WHERE character_id=$1 AND item_key=$2 FOR UPDATE`, characterID, item).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) || current < quantity {
		return ErrInsufficient
	}
	if err != nil {
		return err
	}
	if current == quantity {
		_, err = tx.ExecContext(ctx, `DELETE FROM character_inventory WHERE character_id=$1 AND item_key=$2`, characterID, item)
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE character_inventory SET quantity=quantity-$3,updated_at=now()
			WHERE character_id=$1 AND item_key=$2`, characterID, item, quantity)
	}
	if err != nil {
		return err
	}
	return recordEconomyEvent(ctx, tx, characterID, effectEventKey(runID, effect.Sequence), "item_consume", item, -quantity, 0, "script event")
}

func effectEventKey(runID int64, sequence int) string {
	return fmt.Sprintf("script:%d:%d", runID, sequence)
}

func newLeaseToken() (string, error) {
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return "", fmt.Errorf("create script event lease: %w", err)
	}
	return hex.EncodeToString(bytes), nil
}
