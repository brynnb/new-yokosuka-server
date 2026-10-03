package scriptevent

import (
	"context"
	"errors"
	"testing"

	"github.com/brynnb/new-yokosuka-server/internal/dialoguestate"
	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

type settlementRepository struct {
	*memoryRepository
	commitError error
	nextError   error
	beforeNext  func()
}

func (r *settlementRepository) CompleteScriptEvent(ctx context.Context, runID int64, token string, revision int64, effects []store.ScriptEffect) (int64, error) {
	if r.commitError != nil {
		return 0, r.commitError
	}
	return r.memoryRepository.CompleteScriptEvent(ctx, runID, token, revision, effects)
}

func (r *settlementRepository) StartPublishedScriptEventExcluding(ctx context.Context, accountID, characterID int64, selector scriptcontent.TriggerSelector, excluded []int64) (store.PublishedScriptEvent, error) {
	if len(excluded) != 0 {
		if r.beforeNext != nil {
			r.beforeNext()
		}
		if r.nextError != nil {
			return store.PublishedScriptEvent{}, r.nextError
		}
	}
	return r.memoryRepository.StartPublishedScriptEventExcluding(ctx, accountID, characterID, selector, excluded)
}

func TestSettlementNotifiesOnlyDurableEffectsAndSurvivesCandidateFailure(t *testing.T) {
	for _, outcome := range []string{"complete", "pass_then_fail", "cancel", "runtime_failure", "commit_failure", "read_only"} {
		t.Run(outcome, func(t *testing.T) {
			snapshot := dialoguestate.NewStory()
			snapshot.Revision = 3
			repository := &settlementRepository{memoryRepository: &memoryRepository{record: store.PublishedScriptEvent{
				RunID: 11, VersionID: 12, ModeRevision: 7,
				State: store.CharacterScriptState{Revision: 4, NativeDialogue: &snapshot},
			}}}
			events := []scriptruntime.Event{{Type: "command", Name: "set_native_value", Arguments: []scriptcontent.CompiledArgument{
				staticString("2:832"), {Type: "number", IsStatic: true, Value: stringPointer("1")},
			}}}
			switch outcome {
			case "read_only":
				events = nil
			case "commit_failure":
				repository.commitError = errors.New("database rejected commit")
			}
			switch outcome {
			case "cancel":
				events = append(events, scriptruntime.Event{Type: "cancelled"})
			case "runtime_failure":
				events = append(events, scriptruntime.Event{Type: "error"})
			case "pass_then_fail":
				repository.nextError = errors.New("next candidate unavailable")
				events = append(events, scriptruntime.Event{Type: "command", Name: "pass_trigger"})
			default:
				events = append(events, scriptruntime.Event{Type: "command", Name: "complete"}, scriptruntime.Event{Type: "complete"})
			}
			for i := range events {
				events[i].Sequence = i + 1
			}
			engine, err := newEngine(repository, func(scriptruntime.StartRequest) (RuntimeSession, error) {
				return &previewSession{events: events}, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			notifications := 0
			engine.SetCommitObserver(func(receipt Settlement) {
				notifications++
				if len(repository.completed)+len(repository.passed) != 1 {
					t.Fatal("notification preceded durable commit")
				}
				if receipt.AccountID != 1 || receipt.CharacterID != 2 || receipt.ModeRevision != 7 || receipt.RunID != 11 ||
					receipt.State.Revision != 5 || receipt.State.NativeDialogue.Revision != 4 || receipt.State.NativeDialogue.State.Banks.Bank2[104] != 1 {
					t.Fatalf("incorrect recipient or saved state: %#v", receipt)
				}
				// An observer must not be able to rewrite the active event/terminal receipt.
				receipt.State.NativeDialogue.State.Banks.Bank2[104] = 0
				engine.SetCommitObserver(nil) // Observer runs outside the engine map lock.
			})
			repository.beforeNext = func() {
				if notifications != 1 {
					t.Fatal("next candidate started before the settled gate was published")
				}
			}
			yield, err := engine.Start(context.Background(), 1, 2, scriptcontent.TriggerSelector{Kind: "talk", Area: "JOMO", Actor: "INE_"}, WorldFacts{})
			wantError := outcome == "runtime_failure" || outcome == "commit_failure" || outcome == "pass_then_fail"
			if (err != nil) != wantError {
				t.Fatalf("error=%v wantError=%v", err, wantError)
			}
			wantNotifications := 0
			if outcome == "complete" || outcome == "pass_then_fail" {
				wantNotifications = 1
			}
			if notifications != wantNotifications {
				t.Fatalf("notifications=%d want=%d", notifications, wantNotifications)
			}
			if outcome == "complete" && yield.State.NativeDialogue.State.Banks.Bank2[104] != 1 {
				t.Fatal("observer mutated the terminal receipt")
			}
			if snapshot.State.Banks.Bank2[104] != 0 || snapshot.Revision != 3 {
				t.Fatal("settlement mutated the original input")
			}
		})
	}
}
