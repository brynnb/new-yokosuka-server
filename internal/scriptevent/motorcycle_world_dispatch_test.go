package scriptevent

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

type motorcycleWorldCandidate struct {
	priority int
	record   store.PublishedScriptEvent
}

// This repository models the store's priority-DESC/version-ID ordering from
// actual published metadata. It does not exercise SQL. Bounds, guard evaluation,
// candidate pass-through, options and activity dispatch all use the real engine.
type motorcycleWorldRepository struct {
	memoryRepository
	candidates []motorcycleWorldCandidate
	started    []string
	passedRuns []int64
}

func (r *motorcycleWorldRepository) StartPublishedScriptEventExcluding(_ context.Context, accountID, characterID int64, selector scriptcontent.TriggerSelector, excluded []int64) (store.PublishedScriptEvent, error) {
	if selector != (scriptcontent.TriggerSelector{Kind: "enter", Area: "NBIK"}) {
		return store.PublishedScriptEvent{}, store.ErrNotFound
	}
	for _, candidate := range r.candidates {
		skip := false
		for _, id := range excluded {
			if id == candidate.record.VersionID {
				skip = true
			}
		}
		if skip {
			continue
		}
		record := candidate.record
		record.AccountID, record.CharacterID, record.Trigger = accountID, characterID, selector
		record.State = cloneState(r.record.State)
		r.started = append(r.started, record.ScriptSlug)
		return record, nil
	}
	return store.PublishedScriptEvent{}, store.ErrNotFound
}

func (r *motorcycleWorldRepository) PassScriptEvent(ctx context.Context, runID int64, token string, revision int64, effects []store.ScriptEffect) (int64, error) {
	r.passedRuns = append(r.passedRuns, runID)
	return r.memoryRepository.PassScriptEvent(ctx, runID, token, revision, effects)
}

func TestMotorcycleWorldDispatchUsesRealYarnAndAuthoritativeBounds(t *testing.T) {
	data, err := os.ReadFile("../officialscript/early_investigation.generated.json")
	if err != nil {
		t.Fatal(err)
	}
	var imports []store.OfficialYarnImport
	if err := json.Unmarshal(data, &imports); err != nil {
		t.Fatal(err)
	}
	var candidates []motorcycleWorldCandidate
	var compilerPath string
	// Deliberately supply ride first: the catalog's priorities must put home
	// first, reproducing the competing candidate that blocked the earned ride.
	for i, slug := range []string{"story-s1-nozomi-ride", "story-s1-nozomi-home"} {
		var published *store.OfficialYarnImport
		for j := range imports {
			if imports[j].Slug == slug {
				published = &imports[j]
				break
			}
		}
		if published == nil || len(published.Triggers) != 1 {
			t.Fatalf("missing unique published trigger for %s", slug)
		}
		trigger := published.Triggers[0]
		if trigger.Kind != "enter" || trigger.Area != "NBIK" || trigger.Actor != "" {
			t.Fatalf("unexpected trigger for %s: %#v", slug, trigger)
		}
		_, compiled, path := compileHarborStory(t, strings.TrimPrefix(slug, "story-s1-"))
		compilerPath = path
		candidates = append(candidates, motorcycleWorldCandidate{priority: trigger.Priority, record: store.PublishedScriptEvent{
			RunID: int64(91 + i), VersionID: int64(34 + i), ScriptSlug: slug, LeaseToken: "lease",
			EntryNode: trigger.NodeID, Program: compiled.Program, Lines: compiled.Lines,
		}})
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].priority == candidates[j].priority {
			return candidates[i].record.VersionID < candidates[j].record.VersionID
		}
		return candidates[i].priority > candidates[j].priority
	})
	if candidates[0].record.ScriptSlug != "story-s1-nozomi-home" || candidates[0].priority <= candidates[1].priority {
		t.Fatalf("catalog no longer reproduces home-before-ride dispatch: %#v", candidates)
	}
	for _, tc := range []struct {
		name, world, region, wantSlug string
		flags                         map[string]bool
		wantStarted                   []string
		wantPasses                    int
	}{
		{"borrowed ride passes off-world home", "nbik", "s1.nbik.nozomi-ride", "story-s1-nozomi-ride",
			map[string]bool{"story.s1.nozomi-motorcycle.completed": true},
			[]string{"story-s1-nozomi-home", "story-s1-nozomi-ride"}, 1},
		{"earned home uses its own world", "nbik-home", "s1.nbik.nozomi-home", "story-s1-nozomi-home",
			map[string]bool{"story.s1.nozomi-motorcycle.completed": true, "story.s1.nozomi-ride.completed": true, "story.s1.nozomi-rescue.completed": true},
			[]string{"story-s1-nozomi-home"}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var region *storyRegion
			for i := range storyRegions {
				if storyRegions[i].ID == tc.region {
					region = &storyRegions[i]
					break
				}
			}
			if region == nil || region.WorldID != tc.world {
				t.Fatalf("missing expected world region %s", tc.region)
			}
			position := [3]float64{}
			for i := range position {
				position[i] = (region.Min[i] + region.Max[i]) / 2
			}
			state := store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Revision: 7, Yen: 22836, Flags: tc.flags, Progress: map[string]float64{}, Inventory: map[string]int{"phoenix_mirror": 1}}
			before := cloneState(state)
			repository := &motorcycleWorldRepository{memoryRepository: memoryRepository{record: store.PublishedScriptEvent{State: state}}, candidates: candidates}
			bridge, err := scriptruntime.NewBridge(compilerPath)
			if err != nil {
				t.Fatal(err)
			}
			engine, err := New(repository, bridge)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			hour := 0.25
			facts := WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: 16}, ActorBounds: AuthoritativeActorBounds(tc.world, "NBIK", "AKIR", position[0], position[1], position[2], 0)}
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "NBIK"}, facts)
			if err != nil {
				t.Fatalf("real candidate dispatch with authoritative %s bounds failed: %v", tc.world, err)
			}
			runID := y.RunID
			defer func() { _, _ = engine.Advance(ctx, 1, 2, runID, scriptruntime.Cancel()) }()
			if y.ScriptSlug != tc.wantSlug || !reflect.DeepEqual(repository.started, tc.wantStarted) || len(repository.passedRuns) != tc.wantPasses {
				t.Fatalf("wrong selected candidate: yield=%#v started=%v passed=%v", y, repository.started, repository.passedRuns)
			}
			if tc.wantPasses == 1 && repository.passedRuns[0] != candidates[0].record.RunID {
				t.Fatal("home candidate did not pass through")
			}
			if tc.world == "nbik" {
				if y.RuntimeEvent.Type != "options" || len(y.Options) != 2 {
					t.Fatalf("missing actual ride choice: %#v", y)
				}
				for i, text := range []string{"Start the motorcycle ride", "Return to Naoyuki"} {
					if y.Options[i].Line.Text == nil || *y.Options[i].Line.Text != text || !y.Options[i].IsAvailable {
						t.Fatalf("wrong compiled ride option: %#v", y.Options[i])
					}
				}
				y, err = engine.Advance(ctx, 1, 2, runID, scriptruntime.Select(y.Options[0].ID))
				if err != nil || y.Challenge == nil || y.Challenge.Driving == nil || y.Challenge.ID != "s1.nbik.nozomi-ride" {
					t.Fatalf("choice did not reach real driving prompt: %#v, %v", y, err)
				}
			} else if y.RuntimeEvent.Name != "start_activity" || len(y.RuntimeEvent.Arguments) != 1 || y.RuntimeEvent.Arguments[0].Value == nil || *y.RuntimeEvent.Arguments[0].Value != "s1.nbik.nozomi-home.scene" {
				t.Fatalf("wrong home activity: %#v", y)
			}
			if len(repository.completed) != 0 || len(repository.passed) != 0 || repository.failed != "" || !reflect.DeepEqual(repository.record.State, before) {
				t.Fatalf("dispatch changed earned state or effects: completed=%v passed=%v failed=%q state=%#v", repository.completed, repository.passed, repository.failed, repository.record.State)
			}
			if _, err := engine.Advance(ctx, 1, 2, runID, scriptruntime.Cancel()); err != nil {
				t.Fatal(err)
			}
			if !repository.cancelled || len(repository.completed) != 0 || len(repository.passed) != 0 || len(engine.active) != 0 || !reflect.DeepEqual(repository.record.State, before) {
				t.Fatal("cancellation retained activity or awarded progress")
			}
		})
	}
}
