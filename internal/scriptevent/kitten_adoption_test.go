package scriptevent

import (
	"strings"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestKittenAdoptionPreservesChosenNameOrDefaultsToTama(t *testing.T) {
	ctx, compiled, compiler := compileHarborStory(t, "kitten-adoption")
	day := float64(time.Date(1986, 12, 10, 0, 0, 0, 0, time.UTC).Unix() / 86400)
	for _, scenario := range []string{"mimi", "chibi", "tama", "unnamed", "rejected", "old-save", "cancel", "same-day", "wrong-hours", "wrong-bounds", "missing-roof", "missing-job", "free-roam", "already-complete"} {
		t.Run(scenario, func(t *testing.T) {
			flags := map[string]bool{"story.s1.first-kitten.completed": true, "story.s1.kitten-healed.completed": true, "story.s1.kitten-roof.completed": scenario != "missing-roof", "story.s1.goro-job-lead.completed": scenario != "missing-job", "story.s1.kitten-adopted.completed": scenario == "already-complete"}
			if scenario == "mimi" || scenario == "chibi" || scenario == "tama" {
				flags["story.s1.kitten-name."+scenario] = true
				flags["story.s1.kitten-name.completed"] = true
			}
			if scenario == "rejected" {
				flags["story.s1.kitten-name.sasuke-rejected"] = true
				flags["story.s1.kitten-name.completed"] = true
			}
			mode := store.StoryMode
			if scenario == "free-roam" {
				mode = store.FreeRoamMode
			}
			progress := map[string]float64{"story.s1.kitten-roof.day": day}
			if scenario == "old-save" {
				delete(progress, "story.s1.kitten-roof.day")
			}
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: store.CharacterScriptState{PlayMode: mode, OpeningCompleted: true, Flags: flags, Progress: progress}}}
			bridge, err := scriptruntime.NewBridge(compiler)
			if err != nil {
				t.Fatal(err)
			}
			engine, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			hour, date := 12.0, 11
			if scenario == "wrong-hours" {
				hour = 20
			}
			if scenario == "same-day" {
				date = 10
			}
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "talk", Area: "JU00", Actor: "MEGM"}, WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: date}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.ju00.first-kitten.shrine": scenario != "wrong-bounds"}}})
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "same-day" || scenario == "wrong-hours" || scenario == "wrong-bounds" || scenario == "missing-roof" || scenario == "missing-job" || scenario == "free-roam" || scenario == "already-complete" {
				if y.RuntimeEvent.Type != "declined" || len(repo.completed) != 0 {
					t.Fatal("ineligible adoption", y)
				}
				return
			}
			want := scenario
			if want != "mimi" && want != "chibi" {
				want = "tama"
			}
			heard := false
			for i := 0; i < 30 && y.RuntimeEvent.Type != "complete"; i++ {
				if y.Line != nil && y.Line.Text != nil && strings.Contains(strings.ToLower(*y.Line.Text), want) {
					heard = true
				}
				input := scriptruntime.Continue()
				if scenario == "cancel" && heard {
					input = scriptruntime.Cancel()
				}
				y, err = engine.Advance(ctx, 1, 2, 91, input)
				if err != nil {
					t.Fatal(err)
				}
				if scenario == "cancel" && heard {
					if len(repo.completed) != 0 {
						t.Fatal("cancelled adoption settled", repo.completed)
					}
					return
				}
			}
			if !heard || y.RuntimeEvent.Type != "complete" {
				t.Fatal("missing chosen dialogue or completion", want, y)
			}
			settled := map[string]bool{}
			for _, effect := range repo.completed {
				if effect.Name != "set_flag" {
					t.Fatal("unexpected adoption effect", effect)
				}
				settled[*effect.Arguments[0].Value] = true
			}
			if !settled["story.s1.kitten-adopted.completed"] {
				t.Fatal("adoption not saved", settled)
			}
			if !flags["story.s1.kitten-name.mimi"] && !flags["story.s1.kitten-name.chibi"] && !flags["story.s1.kitten-name.tama"] && (!settled["story.s1.kitten-name.tama"] || !settled["story.s1.kitten-name.completed"]) {
				t.Fatal("missing default name", settled)
			}
		})
	}
}
