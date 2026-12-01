package scriptevent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestParseLeadingPassGuardsOfficialCatalog(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "officialscript", "early_investigation.generated.json"))
	if err != nil {
		t.Fatalf("read official script catalog: %v", err)
	}
	var scripts []struct {
		Slug       string                  `json:"Slug"`
		SourceText string                  `json:"SourceText"`
		Triggers   []scriptcontent.Trigger `json:"Triggers"`
	}
	if err := json.Unmarshal(raw, &scripts); err != nil {
		t.Fatalf("decode official script catalog: %v", err)
	}
	mfsyTotal, mfsyParsed := 0, 0
	allTotal, allParsed := 0, 0
	for _, script := range scripts {
		for _, trigger := range script.Triggers {
			allTotal++
			guards := parseLeadingPassGuards(script.SourceText, trigger.NodeID)
			if len(guards) > 0 {
				allParsed++
			}
			if trigger.Area == "MFSY" && trigger.Kind == "enter" {
				mfsyTotal++
				if len(guards) == 0 {
					t.Errorf("MFSY enter script %q (%s) failed to parse any leading pass guard", script.Slug, trigger.NodeID)
				} else {
					mfsyParsed++
				}
			}
		}
	}
	if mfsyTotal == 0 || mfsyParsed != mfsyTotal {
		t.Fatalf("MFSY enter guards parsed=%d/%d", mfsyParsed, mfsyTotal)
	}
	if allParsed < 200 {
		t.Fatalf("expected broad official catalog guard coverage, got %d/%d", allParsed, allTotal)
	}
}

func TestEvaluateLeadingPassGuardsSemanticsAndSoundness(t *testing.T) {
	hour := 14.5
	date := CalendarDate{Year: 1986, Month: 12, Day: 10}
	baseState := store.CharacterScriptState{
		PlayMode:         store.StoryMode,
		OpeningCompleted: true,
		Scene:            "MFSY",
		Flags: map[string]bool{
			"story.s1.yada-dismissal.completed": true,
		},
		Progress:  map[string]float64{"story.s1.test.count": 2},
		Inventory: map[string]int{"mysterious_key": 1},
	}
	baseFacts := WorldFacts{
		GameHour: &hour,
		GameDate: &date,
		ActorBounds: map[string]map[string]bool{
			"AKIR": {"s1.mfsy.tom-lesson": false, "s1.mfsy.other": true},
		},
	}

	t.Run("skips when pure guard matches", func(t *testing.T) {
		src := "title: Start\n---\n<<if play_mode() != \"story\" || !opening_completed() || !flag_set(\"story.s1.yada-dismissal.completed\") || flag_set(\"story.s1.tom-lesson.completed\") || (game_hour() < 11.5 || game_hour() >= 24) || !actor_in_bounds(\"AKIR\", \"s1.mfsy.tom-lesson\")>>\n    <<pass_trigger>>\n<<endif>>\n-> Talk\n    <<complete>>\n===\n"
		guards := parseLeadingPassGuards(src, "Start")
		if len(guards) != 1 {
			t.Fatalf("got %d guards, want 1", len(guards))
		}
		if !evaluateLeadingPassGuards(guards, baseState, baseFacts) {
			t.Fatal("expected guard to skip when actor_in_bounds is false")
		}
		matchingFacts := cloneFacts(baseFacts)
		matchingFacts.ActorBounds["AKIR"]["s1.mfsy.tom-lesson"] = true
		if evaluateLeadingPassGuards(guards, baseState, matchingFacts) {
			t.Fatal("expected guard NOT to skip when all preconditions are satisfied")
		}
	})

	t.Run("never skips side-effecting arming latch", func(t *testing.T) {
		src := "title: Start\n---\n<<if !flag_set(\"armed\")>>\n    <<set_flag \"armed\">>\n    <<pass_trigger>>\n<<endif>>\n-> Ring\n    <<complete>>\n===\n"
		guards := parseLeadingPassGuards(src, "Start")
		if len(guards) != 0 {
			t.Fatalf("expected 0 pure guards for side-effecting block, got %d", len(guards))
		}
	})

	t.Run("never skips random_integer or elseif", func(t *testing.T) {
		randSrc := "title: Start\n---\n<<if random_integer(1, 2) == 1>>\n    <<pass_trigger>>\n<<endif>>\n===\n"
		if len(parseLeadingPassGuards(randSrc, "Start")) != 0 {
			t.Fatal("random_integer must never be pre-filtered")
		}
		elseifSrc := "title: Start\n---\n<<if flag_set(\"a\")>>\n    <<pass_trigger>>\n<<elseif flag_set(\"b\")>>\n    <<complete>>\n<<endif>>\n===\n"
		if len(parseLeadingPassGuards(elseifSrc, "Start")) != 0 {
			t.Fatal("elseif block must never be pre-filtered")
		}
	})

	t.Run("falls back to Yarn on missing WorldFacts error", func(t *testing.T) {
		src := "title: Start\n---\n<<if !actor_in_bounds(\"AKIR\", \"s1.mfsy.missing\")>>\n    <<pass_trigger>>\n<<endif>>\n===\n"
		guards := parseLeadingPassGuards(src, "Start")
		if len(guards) != 1 {
			t.Fatalf("got %d guards, want 1", len(guards))
		}
		if evaluateLeadingPassGuards(guards, baseState, baseFacts) {
			t.Fatal("missing bounds must return false so Yarn runtime handles the error")
		}
	})

	t.Run("evaluates arithmetic and multiple consecutive guards", func(t *testing.T) {
		src := "title: Start\n---\n<<if !has_item(\"mysterious_key\", 1)>>\n    <<pass_trigger>>\n<<endif>>\n<<if progress_value(\"story.s1.test.count\") + 1 == 3>>\n    <<pass_trigger>>\n<<endif>>\n===\n"
		guards := parseLeadingPassGuards(src, "Start")
		if len(guards) != 2 {
			t.Fatalf("got %d guards, want 2", len(guards))
		}
		if !evaluateLeadingPassGuards(guards, baseState, baseFacts) {
			t.Fatal("expected second guard to match and skip")
		}
	})
}

type prefilterStubRepo struct {
	memoryRepository
	candidates []store.TriggerCandidateMeta
	state      store.CharacterScriptState
}

func (r *prefilterStubRepo) StartPublishedScriptEventFiltered(
	_ context.Context,
	accountID, characterID int64,
	selector scriptcontent.TriggerSelector,
	excluded []int64,
	shouldSkip store.TriggerCandidateFilter,
) (store.PublishedScriptEvent, store.TriggerCandidateMeta, store.CharacterScriptState, bool, error) {
	excl := map[int64]bool{}
	for _, id := range excluded {
		excl[id] = true
	}
	var lastSkipped store.TriggerCandidateMeta
	skippedAny := false
	for _, c := range r.candidates {
		if excl[c.VersionID] {
			continue
		}
		if shouldSkip != nil && shouldSkip(c, r.state) {
			lastSkipped = c
			skippedAny = true
			continue
		}
		return store.PublishedScriptEvent{
			RunID: 42, LeaseToken: "tok", AccountID: accountID, CharacterID: characterID,
			ScriptID: c.ScriptID, ScriptSlug: c.Slug, VersionID: c.VersionID, EntryNode: c.EntryNode,
			Trigger: selector, Program: []byte("prog"), State: cloneState(r.state),
		}, store.TriggerCandidateMeta{}, store.CharacterScriptState{}, false, nil
	}
	if skippedAny {
		return store.PublishedScriptEvent{}, lastSkipped, cloneState(r.state), true, nil
	}
	return store.PublishedScriptEvent{}, store.TriggerCandidateMeta{}, store.CharacterScriptState{}, false, store.ErrNotFound
}

func TestEnginePrefilterSkipsNonMatchingCandidatesWithoutStartingRuntime(t *testing.T) {
	candidates := make([]store.TriggerCandidateMeta, 0, 63)
	for i := 1; i <= 63; i++ {
		candidates = append(candidates, store.TriggerCandidateMeta{
			ScriptID:   int64(i),
			VersionID:  int64(100 + i),
			Slug:       "mfsy-candidate",
			EntryNode:  "Start",
			SourceText: "title: Start\n---\n<<if !flag_set(\"ready\")>>\n    <<pass_trigger>>\n<<endif>>\n-> Hello\n    <<complete>>\n===\n",
		})
	}
	repo := &prefilterStubRepo{
		candidates: candidates,
		state: store.CharacterScriptState{
			PlayMode:         store.StoryMode,
			OpeningCompleted: true,
			Scene:            "MFSY",
			Flags:            map[string]bool{},
			Progress:         map[string]float64{},
			Inventory:        map[string]int{},
		},
	}
	starts := 0
	engine, err := newEngine(repo, func(scriptruntime.StartRequest) (RuntimeSession, error) {
		starts++
		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	yield, err := engine.Start(context.Background(), 1, 1, scriptcontent.TriggerSelector{Kind: "enter", Area: "MFSY"}, WorldFacts{})
	if err != nil {
		t.Fatalf("engine.Start failed: %v", err)
	}
	if starts != 0 {
		t.Fatalf("expected 0 runtime starts when all 63 candidates pre-filtered, got %d", starts)
	}
	if yield.RuntimeEvent.Type != "declined" || yield.RuntimeEvent.Name != "pass_trigger" {
		t.Fatalf("unexpected yield: %+v", yield.RuntimeEvent)
	}
}
