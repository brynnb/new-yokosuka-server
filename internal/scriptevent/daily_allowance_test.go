package scriptevent

import (
	"strconv"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestDailyAllowanceUsesPersonalCalendarAndAcknowledgedAtomicSettlement(t *testing.T) {
	ctx, compiled, compiler := compileHarborStory(t, "daily-allowance")
	day := float64(time.Date(1986, 12, 4, 0, 0, 0, 0, time.UTC).Unix() / 86400)
	for _, scenario := range []string{"next-day", "legacy-no-day", "cancel", "already-paid", "future-receipt", "missing-first", "not-opened", "wrong-bounds", "free-roam"} {
		t.Run(scenario, func(t *testing.T) {
			mode := store.StoryMode
			if scenario == "free-roam" {
				mode = store.FreeRoamMode
			}
			progress := map[string]float64{"story.s1.allowance.last-paid-day": day - 1}
			switch scenario {
			case "legacy-no-day":
				delete(progress, "story.s1.allowance.last-paid-day")
			case "already-paid":
				progress["story.s1.allowance.last-paid-day"] = day
			case "future-receipt":
				progress["story.s1.allowance.last-paid-day"] = day + 1
			}
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines,
				State: store.CharacterScriptState{PlayMode: mode, OpeningCompleted: scenario != "not-opened", Yen: 2000, Progress: progress, Flags: map[string]bool{"story.s1.first-allowance.completed": scenario != "missing-first"}}}}
			bridge, err := scriptruntime.NewBridge(compiler)
			if err != nil {
				t.Fatal(err)
			}
			engine, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "JOMO"}, WorldFacts{GameDate: &CalendarDate{Year: 1986, Month: 12, Day: 4}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.jomo.daily-allowance": scenario != "wrong-bounds"}}})
			if err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "already-paid", "future-receipt", "missing-first", "not-opened", "wrong-bounds", "free-roam":
				if y.RuntimeEvent.Type != "declined" || len(repo.completed) != 0 {
					t.Fatal("unearned allowance", y, repo.completed)
				}
				return
			}
			if y.RuntimeEvent.Type != "line" || len(repo.completed) != 0 {
				t.Fatal("allowance settled before acknowledgement", y, repo.completed)
			}
			input := scriptruntime.Continue()
			if scenario == "cancel" {
				input = scriptruntime.Cancel()
			}
			y, err = engine.Advance(ctx, 1, 2, 91, input)
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "cancel" {
				if len(repo.completed) != 0 {
					t.Fatal("cancelled allowance settled", repo.completed)
				}
				return
			}
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != 2 {
				t.Fatal("unexpected allowance effects", y, repo.completed)
			}
			want := map[string]bool{"set_progress:story.s1.allowance.last-paid-day": true, "grant_yen:500": true}
			for _, effect := range repo.completed {
				delete(want, effect.Name+":"+*effect.Arguments[0].Value)
				if effect.Name == "set_progress" {
					got, parseErr := strconv.ParseFloat(*effect.Arguments[1].Value, 64)
					if parseErr != nil || got != day {
						t.Fatal("incorrect personal day receipt", effect, parseErr)
					}
				}
			}
			if len(want) != 0 {
				t.Fatal("missing expected allowance effects", want, repo.completed)
			}
		})
	}
}
