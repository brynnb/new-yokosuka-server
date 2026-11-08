package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
)

func TestPostgresScriptEventTransactionLifecycle(t *testing.T) {
	databaseURL := os.Getenv("NEW_YOKOSUKA_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("NEW_YOKOSUKA_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	database, err := Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	database.SetScriptCompiler(integrationYarnCompiler{})

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	actor := "HATO_TEST_" + suffix
	account, err := database.CreateRegisteredAccount(
		ctx, "script-event-"+suffix+"@example.test",
		"$2a$10$N9qo8uLOickgx2ZMRZoMyeIjZAgcfl7p92ldGxad68LJZdL17lhWy",
	)
	if err != nil {
		t.Fatal(err)
	}
	character, err := database.CreateCharacter(ctx, account.ID, "Event"+suffix, "ryo", "D000", 0, 0, 0, 0, 20)
	if err != nil {
		t.Fatal(err)
	}
	created, err := database.CreateYarnScript(ctx, account.ID, YarnScriptCreateInput{
		Slug: "script-event-" + suffix, Title: "Script event integration",
		SourceText: "title: Start\n---\nRyo: Hello\n===\n",
		Triggers: []scriptcontent.Trigger{{
			NodeID: "Start", Kind: "talk", Area: "D000", Actor: actor, Priority: 50,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := database.db.Exec(`DELETE FROM characters WHERE id=$1`, character.ID); err != nil {
			t.Errorf("delete script-event character: %v", err)
		}
		if _, err := database.db.Exec(`UPDATE scripts SET current_published_version_id=NULL WHERE id=$1`, created.ID); err != nil {
			t.Errorf("clear script-event pointer: %v", err)
		}
		if _, err := database.db.Exec(`DELETE FROM scripts WHERE id=$1`, created.ID); err != nil {
			t.Errorf("delete script-event script: %v", err)
		}
		if _, err := database.db.Exec(`DELETE FROM accounts WHERE id=$1`, account.ID); err != nil {
			t.Errorf("delete script-event account: %v", err)
		}
	})
	if _, err := database.SubmitScriptVersion(ctx, account.ID, created.ID, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := database.db.ExecContext(ctx, `UPDATE accounts SET role='admin' WHERE id=$1`, account.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := database.PublishScriptVersion(ctx, account.ID, created.ID, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := database.db.ExecContext(ctx, `UPDATE characters SET mode_revision=7 WHERE id=$1`, character.ID); err != nil {
		t.Fatal(err)
	}

	selector := scriptcontent.TriggerSelector{Kind: "talk", Area: "D000", Actor: actor}
	event, err := database.StartPublishedScriptEvent(ctx, account.ID, character.ID, selector)
	if err != nil {
		t.Fatal(err)
	}
	if event.ScriptID != created.ID || event.EntryNode != "Start" || event.State.Yen != 2000 || event.State.Scene != "D000" || event.ModeRevision != 7 {
		t.Fatalf("unexpected started event: %#v", event)
	}
	if _, err := database.StartPublishedScriptEvent(ctx, account.ID, character.ID, selector); !errors.Is(err, ErrScriptEventActive) {
		t.Fatalf("second active event err=%v, want ErrScriptEventActive", err)
	}
	if _, err := database.RenewScriptEvent(ctx, event.RunID, event.LeaseToken); err != nil {
		t.Fatal(err)
	}
	if _, err := database.CompleteOpening(ctx, account.ID, character.ID, 7); !errors.Is(err, ErrModeBusy) {
		t.Fatalf("opening settled through active event: %v", err)
	}
	if err := database.RecordScriptEventStep(ctx, event.RunID, event.LeaseToken, ScriptEventTraceStep{
		Ordinal: 1, RuntimeSequence: 1, Direction: "runtime", Kind: "nodeStart",
		Payload: json.RawMessage(`{"type":"nodeStart","sequence":1,"node":"Start"}`),
	}); err != nil {
		t.Fatal(err)
	}
	if err := database.RecordScriptEventStep(ctx, event.RunID, event.LeaseToken, ScriptEventTraceStep{
		Ordinal: 2, RuntimeSequence: 1, Direction: "controller", Kind: "continue",
		Payload: json.RawMessage(`{"type":"continue"}`),
	}); err != nil {
		t.Fatal(err)
	}
	newRevision, err := database.CompleteScriptEvent(ctx, event.RunID, event.LeaseToken, event.State.Revision, []ScriptEffect{
		{Sequence: 3, Name: "set_flag", Arguments: []scriptcontent.CompiledArgument{staticArgument("string", "hato.met")}},
		{Sequence: 4, Name: "set_progress", Arguments: []scriptcontent.CompiledArgument{staticArgument("string", "hato.stage"), staticArgument("number", "2")}},
		{Sequence: 5, Name: "increment_progress", Arguments: []scriptcontent.CompiledArgument{staticArgument("string", "hato.stage"), staticArgument("number", "1")}},
		{Sequence: 6, Name: "spend_yen", Arguments: []scriptcontent.CompiledArgument{staticArgument("number", "100"), staticArgument("string", "telephone")}},
		{Sequence: 7, Name: "give_item", Arguments: []scriptcontent.CompiledArgument{staticArgument("string", "toy_capsule"), staticArgument("number", "2")}},
	})
	if err != nil || newRevision != event.State.Revision+1 {
		t.Fatalf("complete event revision=%d err=%v", newRevision, err)
	}
	var flag bool
	var progress float64
	var yen int64
	var quantity int
	if err := database.db.QueryRowContext(ctx, `SELECT value FROM character_story_flags WHERE character_id=$1 AND key='hato.met'`, character.ID).Scan(&flag); err != nil {
		t.Fatal(err)
	}
	if err := database.db.QueryRowContext(ctx, `SELECT value FROM character_story_progress WHERE character_id=$1 AND key='hato.stage'`, character.ID).Scan(&progress); err != nil {
		t.Fatal(err)
	}
	if err := database.db.QueryRowContext(ctx, `SELECT yen FROM characters WHERE id=$1`, character.ID).Scan(&yen); err != nil {
		t.Fatal(err)
	}
	if err := database.db.QueryRowContext(ctx, `SELECT quantity FROM character_inventory WHERE character_id=$1 AND item_key='toy_capsule'`, character.ID).Scan(&quantity); err != nil {
		t.Fatal(err)
	}
	if !flag || progress != 3 || yen != 1900 || quantity != 2 {
		t.Fatalf("committed state flag=%v progress=%v yen=%d quantity=%d", flag, progress, yen, quantity)
	}
	var traceCount int
	if err := database.db.QueryRowContext(ctx, `SELECT count(*) FROM script_event_trace WHERE run_id=$1`, event.RunID).Scan(&traceCount); err != nil {
		t.Fatal(err)
	}
	if traceCount != 2 {
		t.Fatalf("trace count=%d, want 2", traceCount)
	}
	if err := database.RecordScriptEventStep(ctx, event.RunID, event.LeaseToken, ScriptEventTraceStep{
		Ordinal: 3, RuntimeSequence: 2, Direction: "runtime", Kind: "complete",
		Payload: json.RawMessage(`{"type":"complete","sequence":2}`),
	}); !errors.Is(err, ErrScriptEventEnded) {
		t.Fatalf("terminal run accepted trace step: %v", err)
	}

	cancelled, err := database.StartPublishedScriptEvent(ctx, account.ID, character.ID, selector)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.CancelScriptEvent(ctx, cancelled.RunID, cancelled.LeaseToken); err != nil {
		t.Fatal(err)
	}
	if _, err := database.CompleteScriptEvent(ctx, cancelled.RunID, cancelled.LeaseToken, cancelled.State.Revision, nil); !errors.Is(err, ErrScriptEventEnded) {
		t.Fatalf("cancelled completion err=%v, want ErrScriptEventEnded", err)
	}
	t.Run("abandoned owner recovery", func(t *testing.T) {
		other, err := Open(ctx, databaseURL)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = other.Close() })
		old, err := other.StartPublishedScriptEvent(ctx, account.ID, character.ID, selector)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := database.StartPublishedScriptEvent(ctx, account.ID, character.ID, selector); !errors.Is(err, ErrScriptEventActive) {
			t.Fatalf("live owner was displaced: %v", err)
		}
		if _, err := database.RenewScriptEvent(ctx, old.RunID, old.LeaseToken); !errors.Is(err, ErrScriptEventEnded) {
			t.Fatalf("different owner renewed event: %v", err)
		}
		if _, err := database.CompleteScriptEvent(ctx, old.RunID, old.LeaseToken, old.State.Revision, nil); !errors.Is(err, ErrScriptEventEnded) {
			t.Fatalf("different owner settled event: %v", err)
		}
		if _, err := other.RenewScriptEvent(ctx, old.RunID, old.LeaseToken); err != nil {
			t.Fatalf("live owner lost its event: %v", err)
		}
		if _, err := database.StartPublishedScriptEvent(ctx, account.ID+999999, character.ID, selector); !errors.Is(err, ErrNotFound) {
			t.Fatalf("other account accessed event: %v", err)
		}
		if err := other.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := database.StartPublishedScriptEvent(ctx, account.ID+999999, character.ID, selector); !errors.Is(err, ErrNotFound) {
			t.Fatalf("other account reclaimed abandoned event: %v", err)
		}
		replacement, err := database.StartPublishedScriptEvent(ctx, account.ID, character.ID, selector)
		if err != nil {
			t.Fatalf("abandoned event not reclaimed: %v", err)
		}
		var status string
		if err := database.db.QueryRowContext(ctx, `SELECT status FROM script_event_runs WHERE id=$1`, old.RunID).Scan(&status); err != nil || status != "expired" {
			t.Fatalf("old event status=%q err=%v", status, err)
		}
		if _, err := database.CompleteScriptEvent(ctx, old.RunID, old.LeaseToken, old.State.Revision, []ScriptEffect{{Sequence: 1, Name: "grant_yen", Arguments: []scriptcontent.CompiledArgument{staticArgument("number", "500"), staticArgument("string", "stale")}}}); !errors.Is(err, ErrScriptEventEnded) {
			t.Fatalf("abandoned event could settle: %v", err)
		}
		if err := database.CancelScriptEvent(ctx, replacement.RunID, replacement.LeaseToken); err != nil {
			t.Fatal(err)
		}
		var currentYen int64
		if err := database.db.QueryRowContext(ctx, `SELECT yen FROM characters WHERE id=$1`, character.ID).Scan(&currentYen); err != nil || currentYen != 1900 {
			t.Fatalf("abandoned event changed money: yen=%d err=%v", currentYen, err)
		}
	})
	t.Run("lost owner lock fails closed", func(t *testing.T) {
		other, err := Open(ctx, databaseURL)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = other.Close() })
		old, err := other.StartPublishedScriptEvent(ctx, account.ID, character.ID, selector)
		if err != nil {
			t.Fatal(err)
		}
		var unlocked bool
		if err := other.scriptOwnerConn.QueryRowContext(ctx, `SELECT pg_advisory_unlock($1::integer,$2::integer)`, scriptOwnerNamespace, other.scriptOwnerKey).Scan(&unlocked); err != nil || !unlocked {
			t.Fatalf("simulate lost owner lock: unlocked=%v err=%v", unlocked, err)
		}
		if _, err := other.RenewScriptEvent(ctx, old.RunID, old.LeaseToken); err == nil {
			t.Fatal("owner without a lock renewed its event")
		}
		if _, err := other.CompleteScriptEvent(ctx, old.RunID, old.LeaseToken, old.State.Revision, nil); err == nil {
			t.Fatal("owner without a lock settled its event")
		}
		replacement, err := database.StartPublishedScriptEvent(ctx, account.ID, character.ID, selector)
		if err != nil {
			t.Fatalf("lost owner not reclaimed: %v", err)
		}
		if err := database.CancelScriptEvent(ctx, replacement.RunID, replacement.LeaseToken); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("terminated owner session releases orphan", func(t *testing.T) {
		other, err := Open(ctx, databaseURL)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = other.Close() })
		old, err := other.StartPublishedScriptEvent(ctx, account.ID, character.ID, selector)
		if err != nil {
			t.Fatal(err)
		}
		// Terminate only this test Store's exact dedicated backend, simulating
		// abrupt process/session loss without touching other connections.
		var pid int
		if err := other.scriptOwnerConn.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
			t.Fatal(err)
		}
		var terminated bool
		if err := database.db.QueryRowContext(ctx, `SELECT pg_terminate_backend($1)`, pid).Scan(&terminated); err != nil || !terminated {
			t.Fatalf("terminate test owner backend: terminated=%v err=%v", terminated, err)
		}
		if _, err := other.RenewScriptEvent(ctx, old.RunID, old.LeaseToken); err == nil {
			t.Fatal("terminated owner renewed its event")
		}
		replacement, err := database.StartPublishedScriptEvent(ctx, account.ID, character.ID, selector)
		if err != nil {
			t.Fatalf("terminated owner not reclaimed: %v", err)
		}
		if _, err := database.CompleteScriptEvent(ctx, old.RunID, old.LeaseToken, old.State.Revision, nil); !errors.Is(err, ErrScriptEventEnded) {
			t.Fatalf("orphan settled: %v", err)
		}
		if err := database.CancelScriptEvent(ctx, replacement.RunID, replacement.LeaseToken); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("concurrent recovery admits one event", func(t *testing.T) {
		orphan, err := Open(ctx, databaseURL)
		if err != nil {
			t.Fatal(err)
		}
		old, err := orphan.StartPublishedScriptEvent(ctx, account.ID, character.ID, selector)
		if err != nil {
			_ = orphan.Close()
			t.Fatal(err)
		}
		if err := orphan.Close(); err != nil {
			t.Fatal(err)
		}
		competitor, err := Open(ctx, databaseURL)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = competitor.Close() })
		type attempt struct {
			event PublishedScriptEvent
			store *Store
			err   error
		}
		results := make(chan attempt, 2)
		start := make(chan struct{})
		for _, candidate := range []*Store{database, competitor} {
			go func(candidate *Store) {
				<-start
				event, err := candidate.StartPublishedScriptEvent(ctx, account.ID, character.ID, selector)
				results <- attempt{event, candidate, err}
			}(candidate)
		}
		close(start)
		a, b := <-results, <-results
		var winner *attempt
		for _, result := range []*attempt{&a, &b} {
			if result.err == nil {
				if winner != nil {
					t.Fatal("both servers started an event")
				}
				winner = result
			} else if !errors.Is(result.err, ErrScriptEventActive) {
				t.Fatalf("unexpected recovery error: %v", result.err)
			}
		}
		if winner == nil {
			t.Fatal("neither server recovered the event")
		}
		if _, err := database.CompleteScriptEvent(ctx, old.RunID, old.LeaseToken, old.State.Revision, nil); !errors.Is(err, ErrScriptEventEnded) {
			t.Fatalf("orphan settled: %v", err)
		}
		if err := winner.store.CancelScriptEvent(ctx, winner.event.RunID, winner.event.LeaseToken); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("legacy event keeps its time lease", func(t *testing.T) {
		legacy, err := database.StartPublishedScriptEvent(ctx, account.ID, character.ID, selector)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := database.db.ExecContext(ctx, `UPDATE script_event_runs SET owner_lock_key=NULL WHERE id=$1`, legacy.RunID); err != nil {
			t.Fatal(err)
		}
		if _, err := database.StartPublishedScriptEvent(ctx, account.ID, character.ID, selector); !errors.Is(err, ErrScriptEventActive) {
			t.Fatalf("legacy event displaced before expiry: %v", err)
		}
		if err := database.CancelScriptEvent(ctx, legacy.RunID, legacy.LeaseToken); err != nil {
			t.Fatal(err)
		}
	})
	for _, action := range []string{"dialogue", "mode", "opening", "scroll"} {
		t.Run("abandoned owner before "+action, func(t *testing.T) {
			fresh, err := database.CreateCharacter(ctx, account.ID, fmt.Sprintf("Recover%d", time.Now().UnixNano()), "ryo", "D000", 0, 0, 0, 0, 20)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if _, err := database.db.ExecContext(ctx, `DELETE FROM characters WHERE id=$1`, fresh.ID); err != nil {
					t.Error(err)
				}
			})
			if action == "scroll" {
				fresh, err = database.CompleteOpening(ctx, account.ID, fresh.ID, fresh.ModeRevision)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := database.db.ExecContext(ctx, `INSERT INTO character_inventory(character_id,item_key,quantity) VALUES($1,'scroll_twin_blades',1)`, fresh.ID); err != nil {
					t.Fatal(err)
				}
			}
			snapshot, err := database.DialogueState(ctx, account.ID, fresh.ID)
			if err != nil {
				t.Fatal(err)
			}
			other, err := Open(ctx, databaseURL)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = other.Close() })
			event, err := other.StartPublishedScriptEvent(ctx, account.ID, fresh.ID, selector)
			if err != nil {
				t.Fatal(err)
			}
			if action == "dialogue" {
				if _, err := database.db.ExecContext(ctx, `UPDATE script_event_runs SET native_dialogue_revision=$2 WHERE id=$1`, event.RunID, snapshot.Revision); err != nil {
					t.Fatal(err)
				}
			}
			run := func() error {
				switch action {
				case "dialogue":
					_, err := database.SaveDialogueState(ctx, account.ID, fresh.ID, snapshot)
					return err
				case "mode":
					_, err := database.ChangePlayMode(ctx, account.ID, fresh.ID, FreeRoamMode, fresh.ModeRevision)
					return err
				case "opening":
					_, err := database.CompleteOpening(ctx, account.ID, fresh.ID, fresh.ModeRevision)
					return err
				default:
					return database.ReadMoveScroll(ctx, account.ID, fresh.ID, fresh.ModeRevision, "scroll_twin_blades")
				}
			}
			want := ErrScriptEventActive
			if action == "mode" || action == "opening" {
				want = ErrModeBusy
			}
			if err := run(); !errors.Is(err, want) {
				t.Fatalf("live owner err=%v, want %v", err, want)
			}
			if err := other.Close(); err != nil {
				t.Fatal(err)
			}
			if err := run(); err != nil {
				t.Fatalf("after owner loss: %v", err)
			}
			var status string
			if err := database.db.QueryRowContext(ctx, `SELECT status FROM script_event_runs WHERE id=$1`, event.RunID).Scan(&status); err != nil || status != "expired" {
				t.Fatalf("event status=%q err=%v", status, err)
			}
		})
	}
	if _, err := database.StartPublishedScriptEvent(ctx, account.ID, character.ID,
		scriptcontent.TriggerSelector{Kind: "talk", Area: "D000", Actor: "INE_"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("inexact trigger err=%v, want ErrNotFound", err)
	}
	t.Run("native snapshot transaction", func(t *testing.T) {
		verifyNativeScriptTransactions(t, database, account.ID, character.ID, created.ID, selector)
	})
	if _, err := database.SetScriptArchived(ctx, account.ID, created.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := database.StartPublishedScriptEvent(ctx, account.ID, character.ID, selector); !errors.Is(err, ErrNotFound) {
		t.Fatalf("archived trigger err=%v, want ErrNotFound", err)
	}
}

func staticArgument(kind, value string) scriptcontent.CompiledArgument {
	return scriptcontent.CompiledArgument{Type: kind, IsStatic: true, Value: &value}
}

// Publish a real compiled version before testing native PostgreSQL settlements;
// publication indexes, rather than ad hoc flags, determine snapshot ownership.
func verifyNativeScriptTransactions(t *testing.T, database *Store, accountID, characterID, scriptID int64, selector scriptcontent.TriggerSelector) {
	t.Helper()
	compilerPath := os.Getenv("NEW_YOKOSUKA_YARN_COMPILER")
	if compilerPath == "" {
		t.Skip("NEW_YOKOSUKA_YARN_COMPILER is not set")
	}
	compiler, err := scriptcontent.NewProcessCompiler(compilerPath)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	start := func() PublishedScriptEvent {
		t.Helper()
		event, err := database.StartPublishedScriptEvent(ctx, accountID, characterID, selector)
		if err != nil {
			t.Fatal(err)
		}
		return event
	}
	load := func() CharacterScriptState {
		t.Helper()
		snapshot, err := database.DialogueState(ctx, accountID, characterID)
		if err != nil {
			t.Fatal(err)
		}
		var state CharacterScriptState
		state.NativeDialogue = &snapshot
		if err := database.db.QueryRowContext(ctx, `SELECT yen FROM characters WHERE id=$1`, characterID).Scan(&state.Yen); err != nil {
			t.Fatal(err)
		}
		return state
	}
	bankEffect := func(sequence int, address, value string) ScriptEffect {
		return ScriptEffect{Sequence: sequence, Name: "set_native_value", Arguments: []scriptcontent.CompiledArgument{staticArgument("string", address), staticArgument("number", value)}}
	}
	effects := []ScriptEffect{
		{Sequence: 1, Name: "grant_yen", Arguments: []scriptcontent.CompiledArgument{staticArgument("number", "500"), staticArgument("string", "native transaction fixture")}},
		bankEffect(2, "2:832", "1"), bankEffect(3, "4:31", "255"),
		bankEffect(4, "01c7:2", "1"),
	}
	// Unrelated scripts do not seize native persistence, but cannot submit a
	// native effect without compiler-indexed native dependencies either.
	legacy := start()
	if legacy.State.NativeDialogue != nil {
		t.Fatal("legacy script unexpectedly pinned native state")
	}
	if _, err := database.CompleteScriptEvent(ctx, legacy.RunID, legacy.LeaseToken, legacy.State.Revision, effects); err == nil {
		t.Fatal("unindexed native effect committed")
	}
	initial := load()
	initial.NativeDialogue.State.Banks.Bank2[104] = 2 // Neighbor bit must survive.
	initial.NativeDialogue.Progress[0] = 71
	initial.NativeDialogue.GameState.ActorBytes["INE_"] = 9
	initial.NativeDialogue.GameState.SceneParameters[3] = 57
	if _, err := database.SaveDialogueState(ctx, accountID, characterID, *initial.NativeDialogue); err != nil {
		t.Fatal(err)
	}
	if err := database.CancelScriptEvent(ctx, legacy.RunID, legacy.LeaseToken); err != nil {
		t.Fatal(err)
	}
	database.SetScriptCompiler(compiler)
	fork, err := database.CreateScriptVersion(ctx, accountID, scriptID, 1)
	if err != nil {
		t.Fatal(err)
	}
	_, err = database.SaveYarnScriptDraft(ctx, accountID, scriptID, fork.Version, YarnDraftUpdateInput{
		Revision:   fork.Revision,
		SourceText: "title: Start\n---\n<<if native_value(\"2:832\") == 0 && native_value(\"01c7:2\") == 0>>\n<<set_native_value \"2:832\" 1>>\n<<set_native_value \"01c7:2\" 1>>\n<<grant_yen 500 \"native transaction fixture\">>\n<<endif>>\n<<complete>>\n===\n",
		Triggers:   []scriptcontent.Trigger{{NodeID: "Start", Kind: selector.Kind, Area: selector.Area, Actor: selector.Actor, Priority: 50}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = database.SubmitScriptVersion(ctx, accountID, scriptID, fork.Version); err != nil {
		t.Fatal(err)
	}
	if _, err = database.PublishScriptVersion(ctx, accountID, scriptID, fork.Version); err != nil {
		t.Fatal(err)
	}
	before := load()
	event := start()
	if event.State.NativeDialogue == nil || !reflect.DeepEqual(event.State.NativeDialogue, before.NativeDialogue) {
		t.Fatal("start did not pin exact native snapshot")
	}
	if _, err := database.SaveDialogueState(ctx, accountID, characterID, *before.NativeDialogue); !errors.Is(err, ErrScriptEventActive) {
		t.Fatalf("concurrent save err=%v", err)
	}
	if _, err := database.CompleteScriptEvent(ctx, event.RunID, event.LeaseToken, event.State.Revision, effects); err != nil {
		t.Fatal(err)
	}
	after := load()
	expected := before.NativeDialogue.Clone()
	expected.Revision++
	expected.State.Banks.Bank2[104] = 3
	expected.State.Banks.Bank4[31] = 255
	expected.GameState.SceneParameters[2] = 1
	if !reflect.DeepEqual(*after.NativeDialogue, expected) || after.Yen != before.Yen+500 {
		t.Fatalf("non-atomic settlement: got=%#v yen=%d", after.NativeDialogue, after.Yen)
	}
	if _, err := database.CompleteScriptEvent(ctx, event.RunID, event.LeaseToken, event.State.Revision, effects); !errors.Is(err, ErrScriptEventEnded) {
		t.Fatalf("duplicate err=%v", err)
	}
	if _, err := database.SaveDialogueState(ctx, accountID, characterID, *before.NativeDialogue); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("stale save err=%v", err)
	}
	if current := load(); !reflect.DeepEqual(current, after) {
		t.Fatal("duplicate completion or stale save changed state")
	}

	failed := start()
	badEffects := append(append([]ScriptEffect(nil), effects...), bankEffect(5, "01c7:32", "1"))
	if _, err := database.CompleteScriptEvent(ctx, failed.RunID, failed.LeaseToken, failed.State.Revision, badEffects); err == nil {
		t.Fatal("invalid effect committed")
	}
	if current := load(); !reflect.DeepEqual(current, after) {
		t.Fatal("failed transaction leaked reward or native state")
	}
	var effectCount int
	if err := database.db.QueryRowContext(ctx, `SELECT count(*) FROM script_event_effects WHERE run_id=$1`, failed.RunID).Scan(&effectCount); err != nil || effectCount != 0 {
		t.Fatalf("failed effect log=%d err=%v", effectCount, err)
	}
	if err := database.FailScriptEvent(ctx, failed.RunID, failed.LeaseToken, "fixture", "invalid native address"); err != nil {
		t.Fatal(err)
	}

	// Even a writer which bypasses the live-lease guard cannot settle decisions
	// evaluated against an older snapshot. Simulate that writer at the DB boundary.
	stale := start()
	if _, err := database.db.ExecContext(ctx, `UPDATE character_dialogue_state SET revision=revision+1,snapshot=jsonb_set(snapshot,'{revision}',to_jsonb(revision+1)) WHERE character_id=$1`, characterID); err != nil {
		t.Fatal(err)
	}
	if _, err := database.CompleteScriptEvent(ctx, stale.RunID, stale.LeaseToken, stale.State.Revision, effects); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("stale event err=%v", err)
	}
	if err := database.CancelScriptEvent(ctx, stale.RunID, stale.LeaseToken); err != nil {
		t.Fatal(err)
	}

	for _, terminal := range []string{"cancelled", "failed", "expired"} {
		t.Run(terminal, func(t *testing.T) {
			before := load()
			event := start()
			var err error
			switch terminal {
			case "cancelled":
				err = database.CancelScriptEvent(ctx, event.RunID, event.LeaseToken)
			case "failed":
				err = database.FailScriptEvent(ctx, event.RunID, event.LeaseToken, "fixture", "presentation failed")
			case "expired":
				_, err = database.db.ExecContext(ctx, `UPDATE script_event_runs SET lease_expires_at=now()-interval '1 second' WHERE id=$1`, event.RunID)
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err = database.CompleteScriptEvent(ctx, event.RunID, event.LeaseToken, event.State.Revision, effects); !errors.Is(err, ErrScriptEventEnded) {
				t.Fatalf("terminal completion=%v", err)
			}
			if current := load(); !reflect.DeepEqual(current, before) {
				t.Fatal("terminal run changed state")
			}
			if _, err = database.SaveDialogueState(ctx, accountID, characterID, *before.NativeDialogue); err != nil {
				t.Fatalf("terminal lease still blocks save: %v", err)
			}
		})
	}
	before = load()
	readOnly := start()
	if _, err := database.CompleteScriptEvent(ctx, readOnly.RunID, readOnly.LeaseToken, readOnly.State.Revision, nil); err != nil {
		t.Fatal(err)
	}
	if current := load(); !reflect.DeepEqual(current, before) {
		t.Fatal("read-only event wrote native snapshot")
	}
	passed := start()
	if _, err := database.PassScriptEvent(ctx, passed.RunID, passed.LeaseToken, passed.State.Revision, []ScriptEffect{bankEffect(1, "2:832", "0")}); err != nil {
		t.Fatal(err)
	}
	after = load()
	if after.NativeDialogue.Revision != before.NativeDialogue.Revision+1 || after.NativeDialogue.State.Banks.Bank2[104] != 2 || after.Yen != before.Yen {
		t.Fatal("pass-trigger native settlement failed")
	}
	// First settlement can persist the mode-specific baseline even when no prior
	// browser dialogue save ever created a character_dialogue_state row.
	fresh, err := database.CreateCharacter(ctx, accountID, fmt.Sprintf("Native%d", time.Now().UnixNano()), "ryo", "D000", 0, 0, 0, 0, 20)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := database.db.ExecContext(ctx, `DELETE FROM characters WHERE id=$1`, fresh.ID); err != nil {
			t.Error(err)
		}
	}()
	freshEvent, err := database.StartPublishedScriptEvent(ctx, accountID, fresh.ID, selector)
	if err != nil || freshEvent.State.NativeDialogue == nil || freshEvent.State.NativeDialogue.Revision != 0 || freshEvent.State.NativeDialogue.State.Banks.Bank2[0] != 0 {
		t.Fatalf("fresh Story baseline=%#v err=%v", freshEvent.State, err)
	}
	if _, err = database.CompleteScriptEvent(ctx, freshEvent.RunID, freshEvent.LeaseToken, freshEvent.State.Revision, effects); err != nil {
		t.Fatal(err)
	}
	freshSnapshot, err := database.DialogueState(ctx, accountID, fresh.ID)
	if err != nil || freshSnapshot.Revision != 1 || freshSnapshot.State.Banks.Bank2[104] != 1 {
		t.Fatalf("first native save=%#v err=%v", freshSnapshot, err)
	}
}
