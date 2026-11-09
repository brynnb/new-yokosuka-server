package scriptevent

import (
	"reflect"
	"strings"
	"testing"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestIwaoFarewellLetterUsesOriginalVoicesAndRepeatablePersonalReceipt(t *testing.T) {
	ctx, compiled, compiler := compileHarborStory(t, "iwao-farewell-letter")
	for _, scenario := range []string{"first-read", "repeat", "cancel", "wrong-bounds", "not-opened", "free-roam"} {
		t.Run(scenario, func(t *testing.T) {
			mode := store.StoryMode
			if scenario == "free-roam" {
				mode = store.FreeRoamMode
			}
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines,
				State: store.CharacterScriptState{PlayMode: mode, OpeningCompleted: scenario != "not-opened", Flags: map[string]bool{"story.s1.iwao-farewell-letter.read": scenario == "repeat"}}}}
			bridge, err := scriptruntime.NewBridge(compiler)
			if err != nil {
				t.Fatal(err)
			}
			engine, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "use", Area: "JOMO", Object: "TEGA"}, WorldFacts{ActorBounds: map[string]map[string]bool{"AKIR": {"s1.jomo.iwao-farewell-letter": scenario != "wrong-bounds"}}})
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "wrong-bounds" || scenario == "not-opened" || scenario == "free-roam" {
				if y.RuntimeEvent.Type != "declined" || len(repo.completed) != 0 {
					t.Fatal("ineligible reading", y, repo.completed)
				}
				return
			}
			voices := []string{}
			for step := 0; step < 10 && y.RuntimeEvent.Type != "complete"; step++ {
				if y.Line == nil {
					t.Fatal("missing original line", y)
				}
				for _, tag := range y.Line.Metadata {
					if strings.HasPrefix(tag, "voice:") {
						voices = append(voices, strings.TrimPrefix(tag, "voice:"))
					}
				}
				input := scriptruntime.Continue()
				if scenario == "cancel" && len(voices) == 2 {
					input = scriptruntime.Cancel()
				}
				y, err = engine.Advance(ctx, 1, 2, 91, input)
				if err != nil {
					t.Fatal(err)
				}
				if scenario == "cancel" && len(voices) == 2 {
					if len(repo.completed) != 0 {
						t.Fatal("cancelled reading settled", repo.completed)
					}
					return
				}
			}
			want := []string{"01LETB006", "01LETB001", "01LETB002", "01LETB003", "01LETB004", "01LETB005"}
			if y.RuntimeEvent.Type != "complete" || !reflect.DeepEqual(voices, want) {
				t.Fatal("wrong native farewell sequence", voices, y)
			}
			if len(repo.completed) != 1 || repo.completed[0].Name != "set_flag" || *repo.completed[0].Arguments[0].Value != "story.s1.iwao-farewell-letter.read" {
				t.Fatal("unexpected reading effects", repo.completed)
			}
		})
	}
}
