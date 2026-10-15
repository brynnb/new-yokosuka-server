package scriptevent

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

type observedDelivery struct {
	began, ended bool
	view         DeliveryView
}

func (d *observedDelivery) BeginDelivery(_, _, _ int64, _ string, definition DeliveryDefinition, _ time.Time) (DeliveryView, error) {
	d.began = true
	d.view.Required = definition.Count
	return d.view, nil
}
func (d *observedDelivery) PollDelivery(_, _, _ int64, _ string, _ time.Time) (DeliveryView, error) {
	return d.view, nil
}
func (d *observedDelivery) EndDelivery(_, _, _ int64, _ string) { d.ended = true }

func TestForkliftTrainingUsesObservedDeliveriesAndAtomicYarnSettlement(t *testing.T) {
	compilerPath := os.Getenv("NEW_YOKOSUKA_YARN_COMPILER")
	if compilerPath == "" {
		t.Skip("Yarn compiler required")
	}
	data, err := os.ReadFile("../officialscript/early_investigation.generated.json")
	if err != nil {
		t.Fatal(err)
	}
	var records []store.OfficialYarnImport
	if err = json.Unmarshal(data, &records); err != nil {
		t.Fatal(err)
	}
	var source string
	for _, r := range records {
		if r.Slug == "story-s1-forklift-training" {
			source = r.SourceText
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	compiler, err := scriptcontent.NewProcessCompiler(compilerPath)
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := compiler.Compile(ctx, "training.yarn", source)
	if err != nil || !compiled.Valid {
		t.Fatal(err, compiled.Diagnostics)
	}
	for _, ending := range []string{"success", "cancel-loading", "cancel-driving", "failure-retry", "missing-hiring"} {
		t.Run(ending, func(t *testing.T) {
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Yen: 9636, Flags: map[string]bool{"story.s1.harbor-job-hiring.completed": ending != "missing-hiring"}, Progress: map[string]float64{}}}}
			bridge, err := scriptruntime.NewBridge(compilerPath)
			if err != nil {
				t.Fatal(err)
			}
			engine, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			service := &observedDelivery{}
			engine.SetDeliveryService(service)
			hour := 14.5
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "MFSY"}, WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: 25}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.mfsy.forklift-training": true}}})
			if err != nil {
				t.Fatal(err)
			}
			if ending == "missing-hiring" {
				if y.RuntimeEvent.Type != "declined" || service.began {
					t.Fatal("ineligible training began")
				}
				return
			}
			advance := func(input scriptruntime.Input) {
				t.Helper()
				y, err = engine.Advance(ctx, 1, 2, 91, input)
				if err != nil {
					t.Fatal(err)
				}
			}
			advance(scriptruntime.Select(y.Options[0].ID))
			token := y.Challenge.Token
			if service.began || y.Challenge.Ready || y.Challenge.Delivery == nil {
				t.Fatal("preparation started physical clock")
			}
			if ending == "cancel-loading" {
				advance(scriptruntime.Cancel())
				if len(repo.completed) > 0 {
					t.Fatal("loading cancellation settled")
				}
				return
			}
			advance(scriptruntime.Input{Type: "challengeReady", ChallengeToken: "ffffffffffffffffffffffffffffffff"})
			if service.began {
				t.Fatal("stale ready started training")
			}
			advance(scriptruntime.Input{Type: "challengeReady", ChallengeToken: token})
			if !service.began || !y.Challenge.Ready {
				t.Fatal("ready did not start delivery lease")
			}
			advance(scriptruntime.Continue())
			advance(scriptruntime.Input{Type: "challengeInput", ChallengeToken: token, Button: "A"})
			if len(repo.completed) > 0 || y.Challenge == nil {
				t.Fatal("client acknowledgement won training")
			}
			if ending == "cancel-driving" {
				advance(scriptruntime.Cancel())
				if !service.ended || len(repo.completed) > 0 {
					t.Fatal("driving cancellation leaked or settled")
				}
				return
			}
			if ending == "failure-retry" {
				service.view.Result = "failure"
				advance(scriptruntime.Input{Type: "challengePoll", ChallengeToken: token})
				if !service.ended || len(repo.completed) > 0 || y.RuntimeEvent.Type != "options" {
					t.Fatal("failure awarded training", y)
				}
				service.began = false
				service.ended = false
				service.view = DeliveryView{}
				advance(scriptruntime.Select(y.Options[0].ID))
				if y.Challenge.Token == token {
					t.Fatal("retry reused attempt")
				}
				advance(scriptruntime.Cancel())
				return
			}
			service.view.Delivered = 2
			advance(scriptruntime.Input{Type: "challengePoll", ChallengeToken: token})
			if len(repo.completed) > 0 || y.Challenge == nil {
				t.Fatal("partial delivery count won")
			}
			service.view.Delivered = 3
			service.view.Result = "success"
			advance(scriptruntime.Input{Type: "challengePoll", ChallengeToken: token})
			if !service.ended || y.RuntimeEvent.Type != "complete" || len(repo.completed) != 4 {
				t.Fatal("delivery did not settle flags/day/time together", y, repo.completed)
			}
			for _, effect := range repo.completed {
				if effect.Name == "set_story_clock" && *effect.Arguments[0].Value != "1986-12-25T17:00:00Z" {
					t.Fatal("wrong training day/time", effect)
				}
				if effect.Name != "set_flag" && effect.Name != "set_progress" && effect.Name != "set_story_clock" {
					t.Fatal("unexpected training reward", effect)
				}
			}
		})
	}
}

func TestWorkdayBatchesRequireQuotaAndEndingAcknowledgement(t *testing.T) {
	for _, day := range []string{"one", "two", "three"} {
		for _, batch := range []string{"morning", "afternoon"} {
			t.Run(day+"/"+batch, func(t *testing.T) { testPaidWorkdayBatch(t, batch, day) })
		}
	}
	t.Run("four/morning", func(t *testing.T) { testPaidWorkdayBatch(t, "morning", "four") })
	t.Run("four/afternoon", func(t *testing.T) { testPaidWorkdayBatch(t, "afternoon", "four") })
	t.Run("five/morning", func(t *testing.T) { testPaidWorkdayBatch(t, "morning", "five") })
	t.Run("five/afternoon", func(t *testing.T) { testPaidWorkdayBatch(t, "afternoon", "five") })
}

func testPaidWorkdayBatch(t *testing.T, batch, day string) {
	t.Helper()
	chapter := "workday-" + day
	ctx, compiled, compilerPath := compileHarborStory(t, chapter+"-"+batch)
	quota, dateDay := 5, 26
	if day == "two" {
		quota, dateDay = 4, 27
	} else if day == "three" {
		quota, dateDay = 4, 28
	} else if day == "four" {
		quota, dateDay = 4, 29
	} else if day == "five" {
		quota, dateDay = 5, 30
	}
	endings := []string{"success", "cancel-ending", "cancel-driving", "missing-prerequisite", "late-hour"}
	if day != "one" && batch == "morning" {
		endings = append(endings, "cancel-lunch")
	}
	if day == "three" && batch == "afternoon" {
		endings = append(endings, "missing-photo")
	}
	if day == "four" && batch == "afternoon" {
		endings = append(endings, "missing-trap")
	}
	if day == "five" && batch == "afternoon" {
		endings = append(endings, "missing-sailors")
	}
	for _, ending := range endings {
		t.Run(ending, func(t *testing.T) {
			repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines,
				State: store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Yen: 9636, Flags: map[string]bool{"story.s1." + chapter + "-race.completed": ending != "missing-prerequisite", "story.s1." + chapter + "-morning.completed": batch == "afternoon" && ending != "missing-prerequisite", "story.s1.mark-lunch-rescue.completed": ending != "missing-prerequisite", "story.s1.nozomi-photos.completed": day == "three" && batch == "afternoon" && ending != "missing-photo", "story.s1.goro-trap.completed": day == "four" && batch == "afternoon" && ending != "missing-trap"}, Progress: map[string]float64{}}}}
			repo.record.State.Flags["story.s1.sailor-chase.completed"] = day == "five" && batch == "afternoon" && ending != "missing-sailors"
			bridge, err := scriptruntime.NewBridge(compilerPath)
			if err != nil {
				t.Fatal(err)
			}
			engine, err := New(repo, bridge)
			if err != nil {
				t.Fatal(err)
			}
			service := &observedDelivery{}
			engine.SetDeliveryService(service)
			hour := 9.5
			if batch == "afternoon" {
				hour = 14.5
			}
			if ending == "late-hour" {
				hour = 12
				if batch == "afternoon" {
					hour = 17
				}
			}
			y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: "MFSY"}, WorldFacts{GameHour: &hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: dateDay}, ActorBounds: map[string]map[string]bool{"AKIR": {"s1.mfsy." + chapter + "-" + batch: true}}})
			if err != nil {
				t.Fatal(err)
			}
			advance := func(input scriptruntime.Input) {
				t.Helper()
				y, err = engine.Advance(ctx, 1, 2, 91, input)
				if err != nil {
					t.Fatal(err)
				}
			}
			if ending == "missing-prerequisite" || ending == "missing-photo" || ending == "missing-trap" || ending == "missing-sailors" || ending == "late-hour" {
				if y.RuntimeEvent.Type != "declined" || service.began {
					t.Fatal("unearned or late batch began", y)
				}
				return
			}
			if y.RuntimeEvent.Type != "line" {
				t.Fatal("missing dispatch instructions", y)
			}
			advance(scriptruntime.Continue())
			advance(scriptruntime.Select(y.Options[0].ID))
			token := y.Challenge.Token
			advance(scriptruntime.Input{Type: "challengeReady", ChallengeToken: token})
			if !service.began || service.view.Required != quota {
				t.Fatal("wrong delivery lease", service)
			}
			service.view.Delivered = quota - 1
			advance(scriptruntime.Input{Type: "challengePoll", ChallengeToken: token})
			if y.Challenge == nil || len(repo.completed) > 0 {
				t.Fatal("partial batch settled")
			}
			if ending == "cancel-driving" {
				advance(scriptruntime.Cancel())
				if !service.ended || len(repo.completed) > 0 {
					t.Fatal("cancelled batch leaked or settled")
				}
				return
			}
			service.view.Delivered = quota
			service.view.Result = "success"
			advance(scriptruntime.Input{Type: "challengePoll", ChallengeToken: token})
			if !service.ended || y.RuntimeEvent.Type != "line" || len(repo.completed) > 0 {
				t.Fatal("cargo success bypassed ending acknowledgement", y, repo.completed)
			}
			if ending == "cancel-ending" {
				advance(scriptruntime.Cancel())
				if len(repo.completed) > 0 {
					t.Fatal("cancelled ending settled")
				}
				return
			}
			advance(scriptruntime.Continue())
			if day != "one" && batch == "morning" {
				if y.RuntimeEvent.Name != "start_activity" || *y.RuntimeEvent.Arguments[0].Value != "s1.mfsy.workday-lunch.scene" || len(repo.completed) > 0 {
					t.Fatal("batch bypassed original lunch", y)
				}
				if ending == "cancel-lunch" {
					advance(scriptruntime.Cancel())
					if len(repo.completed) > 0 {
						t.Fatal("cancelled lunch saved the batch or noon")
					}
					return
				}
				advance(scriptruntime.Continue())
			}
			count := 3
			if batch == "afternoon" && (day == "one" || day == "two") {
				count = 2
			}
			if y.RuntimeEvent.Type != "complete" || len(repo.completed) != count {
				t.Fatal("batch did not settle together", y, repo.completed)
			}
			for _, effect := range repo.completed {
				switch effect.Name {
				case "set_story_clock":
					hour := 12
					if (day == "three" || day == "four" || day == "five") && batch == "afternoon" {
						hour = 17
					}
					if *effect.Arguments[0].Value != time.Date(1986, 12, dateDay, hour, 0, 0, 0, time.UTC).Format(time.RFC3339) {
						t.Fatal("wrong lunch time", effect)
					}
				case "set_flag":
					note := "notebook.s1." + chapter + "-morning"
					if day != "one" {
						note = "notebook.s1." + chapter + "-lunch"
					}
					if batch == "afternoon" {
						note = "notebook.s1." + chapter + "-quota"
					}
					if key := *effect.Arguments[0].Value; key != "story.s1."+chapter+"-"+batch+".completed" && key != note {
						t.Fatal("wrong batch flag", effect)
					}
				default:
					t.Fatal("batch awarded wages or unrelated effects", effect)
				}
			}
		})
	}
}
