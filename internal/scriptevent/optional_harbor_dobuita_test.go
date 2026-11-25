package scriptevent

import (
	"slices"
	"strings"
	"testing"

	"github.com/brynnb/new-yokosuka-server/internal/dialoguestate"
	"github.com/brynnb/new-yokosuka-server/internal/scriptcontent"
	"github.com/brynnb/new-yokosuka-server/internal/scriptruntime"
	"github.com/brynnb/new-yokosuka-server/internal/store"
)

func TestOptionalEncounterOutcomes(t *testing.T) {
	const phone = "story.s1.master-chen-phone.completed"
	const guard = "story.s1.old-district-day-gate.completed"
	const pending = "story.s1.encounter-recovery.pending"
	type scenario struct {
		name         string
		hour         float64
		flags, bits  []string
		progress     map[string]float64
		choice       int
		inputs       []string
		decline      bool
		cancelAt     string
		skipActivity string
		effects      []string
	}
	const refusal = "story.s1.warehouse-eight-refusal.completed"
	const refusalDay = "story.s1.warehouse-eight-refusal.day"
	goroEffects := []string{"travel_story/s1.harbor.warehouse-eight-guard-entry", "set_native_value/2:192", "set_native_value/2:240", "set_flag/story.s1.goro-guard-distraction.completed"}
	lunchEffects := []string{"set_native_value/2:798", "set_native_value/2:799", "set_flag/story.s1.hisaka-report.completed", "set_flag/story.s1.hisaka-lunches.completed"}
	chapters := []struct {
		slug, area, bounds string
		cases              []scenario
	}{
		{"goro-guard-distraction", "MFSY", "s1.mfsy.goro-guard-distraction", []scenario{
			{name: "no refusal", hour: 12, decline: true},
			{name: "guard refused but no return home", hour: 12, bits: []string{"230"}, decline: true},
			{name: "wake flag alone", hour: 12, bits: []string{"813"}, decline: true},
			{name: "same day after refusal", hour: 20, flags: []string{refusal}, progress: map[string]float64{refusalDay: 6181}, decline: true},
			{name: "next day after refusal", hour: 12, flags: []string{refusal}, progress: map[string]float64{refusalDay: 6180}, effects: goroEffects},
			{name: "undated existing refusal", hour: 12, flags: []string{refusal}, effects: goroEffects},
			{name: "native refusal and wake", hour: 12, bits: []string{"230", "813"}, effects: goroEffects},
			{name: "already inside", hour: 12, bits: []string{"230", "813", "240"}, decline: true},
			{name: "old rear window save", hour: 12, flags: []string{refusal, "story.s1.warehouse-eight-window.completed"}, decline: true},
			{name: "invoice already heard", hour: 12, flags: []string{refusal, "story.s1.warehouse-eight-overheard.completed"}, decline: true},
			{name: "completed distraction", hour: 12, flags: []string{refusal, "story.s1.goro-guard-distraction.completed"}, decline: true},
			{name: "not now", hour: 12, bits: []string{"230", "813"}, choice: 1},
			{name: "cancel before introduction", hour: 12, bits: []string{"230", "813"}, cancelAt: "s1.mfsy.goro-guard-intro.start"},
			{name: "cancel during distraction", hour: 12, bits: []string{"230", "813"}, cancelAt: "s1.mfsy.goro-guard-distraction.scene"},
		}},
		{"fuku-translated-letter", "JOMO", "s1.jomo.fuku-translated-letter", []scenario{
			{name: "without letter translation", hour: 12, bits: []string{"155"}, decline: true},
			{name: "without gate encounter", hour: 12, bits: []string{"180"}, decline: true},
			{name: "old telephone receipt", hour: 12, bits: []string{"155", "180"}, flags: []string{phone}, decline: true},
			{name: "original phone closes window", hour: 12, bits: []string{"155", "180", "190"}, decline: true},
			{name: "original receipt prevents replay", hour: 12, bits: []string{"155", "180", "751"}, decline: true},
			{name: "decline at home", hour: 12, bits: []string{"155", "180"}, choice: 1},
			{name: "cancel in film", hour: 12, bits: []string{"155", "180"}, cancelAt: "s1.jomo.fuku-translated-letter.scene"},
			{name: "earned original milestones", hour: 12, bits: []string{"155", "180"}, effects: []string{"set_native_value/2:751", "set_flag/story.s1.fuku-translated-letter.completed"}},
			{name: "existing named receipts", hour: 12, flags: []string{"story.s1.xia-letter-translation.completed", "story.s1.fuku-letter-gate.completed"}, effects: []string{"set_native_value/2:751", "set_flag/story.s1.fuku-translated-letter.completed"}},
		}},
		{"fuku-after-jimmy", "JOMO", "s1.jomo.fuku-after-jimmy", []scenario{
			{name: "before interrogation", hour: 20, decline: true},
			{name: "after first Goro lead", hour: 20, flags: []string{"story.s1.jimmy-interrogation.completed", "story.s1.goro-job-lead.completed"}, decline: true},
			{name: "decline at home", hour: 20, flags: []string{"story.s1.jimmy-interrogation.completed"}, choice: 1},
			{name: "cancel in film", hour: 20, flags: []string{"story.s1.jimmy-interrogation.completed"}, cancelAt: "s1.jomo.fuku-after-jimmy.scene"},
			{name: "18:59", hour: 18.99, bits: []string{"400"}, decline: true},
			{name: "original Goro lock", hour: 19, bits: []string{"400", "410"}, decline: true},
			{name: "prior home visit", hour: 19, bits: []string{"400", "780"}, decline: true},
			{name: "19:00 on original flags", hour: 19, bits: []string{"400"}, effects: []string{"set_native_value/2:780", "set_flag/story.s1.fuku-after-jimmy.completed"}},
			{name: "return home", hour: 20, flags: []string{"story.s1.jimmy-interrogation.completed"}, effects: []string{"set_native_value/2:780", "set_flag/story.s1.fuku-after-jimmy.completed"}},
		}},
		{"hisaka-request", "MFSY", "s1.mfsy.hisaka-request", []scenario{
			{name: "before guard", hour: 12, decline: true},
			{name: "already declined", hour: 12, bits: []string{"245", "600"}, decline: true},
			{name: "already accepted", hour: 12, bits: []string{"245", "248"}, decline: true},
			{name: "after Chen", hour: 12, flags: []string{guard, "story.s1.master-chen.completed"}, decline: true},
			{name: "late", hour: 19.1, flags: []string{guard}, decline: true},
			{name: "cancel accepted response", hour: 12, flags: []string{guard}, cancelAt: "s1.mfsy.hisaka-accept.scene"},
			{name: "old guard save", hour: 12, flags: []string{guard}, effects: []string{"set_native_value/2:248", "set_flag/story.s1.hisaka-request.accepted", "set_flag/story.s1.hisaka-request.completed"}},
			{name: "native guard save", hour: 19, bits: []string{"245"}, choice: 1, effects: []string{"set_native_value/2:600", "set_flag/story.s1.hisaka-request.declined", "set_flag/story.s1.hisaka-request.completed"}},
		}},
		{"hisaka-report", "MFSY", "s1.mfsy.hisaka-report", []scenario{
			{name: "pending alley", hour: 12, decline: true},
			{name: "after knockout", hour: 12, bits: []string{"249", "824"}, decline: true},
			{name: "cancel before handing back report", hour: 12, bits: []string{"249"}, cancelAt: "s1.mfsy.hisaka-lunch.return.finish"},
			{name: "old shortened report resumes at delivery", hour: 12, bits: []string{"249", "799"}, flags: []string{"story.s1.hisaka-report.completed"}, skipActivity: "s1.mfsy.hisaka-report.scene", effects: lunchEffects},
			{name: "already delivered", hour: 12, bits: []string{"249", "798", "799"}, decline: true},
			{name: "chapter expired", hour: 12, bits: []string{"249", "260"}, decline: true},
			{name: "successful alley", hour: 12, bits: []string{"249"}, effects: lunchEffects},
		}},
		{"mai-alley", "MFSY", "s1.mfsy.mai-alley", []scenario{
			{name: "direct win", hour: 12, bits: []string{"248"}, inputs: []string{"first:success", "second:success", "final:success"}, effects: []string{"set_native_value/2:183", "set_native_value/2:249", "set_flag/story.s1.mai-alley.completed"}},
			{name: "first miss and last chance victory", hour: 12, bits: []string{"248"}, inputs: []string{"first:failure", "second:failure", "second-retry:success", "final:failure", "final-retry:failure", "final-last:success"}, effects: []string{"set_native_value/2:183", "set_native_value/2:249", "set_flag/story.s1.mai-alley.completed"}},
			{name: "first final retry victory", hour: 12, bits: []string{"248"}, inputs: []string{"first:success", "second:success", "final:failure", "final-retry:success"}, effects: []string{"set_native_value/2:183", "set_native_value/2:249", "set_flag/story.s1.mai-alley.completed"}},
			{name: "razor knockout", hour: 12, bits: []string{"248"}, inputs: []string{"first:success", "second:failure", "second-retry:failure"}, effects: []string{"set_native_value/2:249", "set_native_value/2:824", "set_flag/story.s1.encounter-recovery.pending", "travel_story/s1.home.encounter-bedside", "set_flag/story.s1.mai-alley.completed"}},
			{name: "final knockout", hour: 12, bits: []string{"248"}, inputs: []string{"first:failure", "second:success", "final:failure", "final-retry:failure", "final-last:failure"}, effects: []string{"set_native_value/2:249", "set_native_value/2:824", "set_flag/story.s1.encounter-recovery.pending", "travel_story/s1.home.encounter-bedside", "set_flag/story.s1.mai-alley.completed"}},
			{name: "not accepted", hour: 12, decline: true},
			{name: "completed", hour: 12, bits: []string{"248", "249"}, decline: true},
			{name: "declined", hour: 12, bits: []string{"248", "600"}, decline: true},
			{name: "after Chen", hour: 12, bits: []string{"248", "260"}, decline: true},
			{name: "at 2330", hour: 23.5, bits: []string{"248"}, decline: true},
			{name: "cancel after first miss", hour: 12, bits: []string{"248"}, inputs: []string{"first:failure"}, cancelAt: "s1.mfsy.mai-alley.first-miss.start"},
			{name: "cancel at second knockout", hour: 12, bits: []string{"248"}, inputs: []string{"first:success", "second:failure", "second-retry:failure"}, cancelAt: "s1.mfsy.mai-alley.lose-razor.finish"},
		}},
		{"dobuita-drunkard", "D000", "s1.d000.drunkard", []scenario{
			{name: "before warehouse", hour: 20, decline: true},
			{name: "daytime", hour: 18.99, flags: []string{phone}, decline: true},
			{name: "native won", hour: 20, flags: []string{phone}, bits: []string{"199"}, decline: true},
			{name: "native inactive phase", hour: 20, flags: []string{phone}, bits: []string{"280"}, decline: true},
			{name: "evade", hour: 20, flags: []string{phone}, inputs: []string{"front:success", "rear:success"}, effects: []string{"set_native_value/2:199", "set_flag/story.s1.dobuita-drunkard.completed"}},
			{name: "grapple retry at 2330", hour: 23.5, flags: []string{phone}, bits: []string{"280", "285"}, inputs: []string{"front:failure", "grapple:failure", "grapple:success", "rear:success"}, effects: []string{"set_native_value/2:199", "set_flag/story.s1.dobuita-drunkard.completed"}},
			{name: "reshuffle grapple speech", hour: 20, flags: []string{phone}, inputs: []string{"front:failure", "grapple:failure", "grapple:failure", "grapple:success", "rear:success"}, effects: []string{"set_native_value/2:199", "set_flag/story.s1.dobuita-drunkard.completed"}},
			{name: "curfew at 2331", hour: 23 + 31.0/60, flags: []string{phone}, inputs: []string{"front:failure", "grapple:failure"}, effects: []string{"travel_story/s1.home.drunkard-curfew"}},
			{name: "knockout", hour: 20, flags: []string{phone}, inputs: []string{"front:success", "rear:failure"}, effects: []string{"set_flag/" + pending, "travel_story/s1.home.encounter-bedside"}},
			{name: "cancel rear miss", hour: 20, flags: []string{phone}, inputs: []string{"front:success", "rear:failure"}, cancelAt: "s1.d000.drunkard.rear-miss.start"},
		}},
		{"encounter-home-recovery", "JOMO", "s1.jomo.encounter-recovery", []scenario{
			{name: "unearned", hour: 20, decline: true},
			{name: "arcade is independent", hour: 20, flags: []string{"story.s1.chai-recovery.pending"}, decline: true},
			{name: "cancel", hour: 21, flags: []string{pending}, cancelAt: "s1.jomo.chai-home-recovery.scene"},
			{name: "morning", hour: 20, flags: []string{pending}, effects: []string{"set_story_clock/1986-12-05T08:30:00Z", "clear_flag/" + pending}},
		}},
	}
	for _, ch := range chapters {
		t.Run(ch.slug, func(t *testing.T) {
			ctx, compiled, compiler := compileHarborStory(t, ch.slug)
			bridge, err := scriptruntime.NewBridge(compiler)
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range ch.cases {
				t.Run(c.name, func(t *testing.T) {
					snapshot := dialoguestate.NewStory()
					for _, key := range c.bits {
						address, err := dialoguestate.ParseValueAddress("2:" + key)
						if err != nil {
							t.Fatal(err)
						}
						if err = address.Write(&snapshot, 1); err != nil {
							t.Fatal(err)
						}
					}
					flags := map[string]bool{}
					for _, flag := range c.flags {
						flags[flag] = true
					}
					state := store.CharacterScriptState{PlayMode: store.StoryMode, OpeningCompleted: true, Flags: flags, Progress: c.progress, NativeDialogue: &snapshot}
					repo := &memoryRepository{record: store.PublishedScriptEvent{RunID: 91, LeaseToken: "lease", VersionID: 34, EntryNode: "Start", Program: compiled.Program, Lines: compiled.Lines, State: state}}
					engine, err := New(repo, bridge)
					if err != nil {
						t.Fatal(err)
					}
					facts := WorldFacts{GameHour: &c.hour, GameDate: &CalendarDate{Year: 1986, Month: 12, Day: 4}, ActorBounds: map[string]map[string]bool{"AKIR": {ch.bounds: true}}}
					y, err := engine.Start(ctx, 1, 2, scriptcontent.TriggerSelector{Kind: "enter", Area: ch.area}, facts)
					if err != nil {
						t.Fatal(err)
					}
					if c.decline {
						if y.RuntimeEvent.Type != "declined" || len(repo.completed) != 0 {
							t.Fatalf("ineligible route started: %v", y.RuntimeEvent)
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
					next := 0
					var grappleSpeech []string
					for step := 0; y.RuntimeEvent.Type != "complete"; step++ {
						if step > 160 || len(repo.completed) != 0 {
							t.Fatalf("event failed to reach one atomic completion: %v", y.RuntimeEvent)
						}
						if c.skipActivity != "" && len(y.RuntimeEvent.Arguments) > 0 && y.RuntimeEvent.Arguments[0].Value != nil && *y.RuntimeEvent.Arguments[0].Value == c.skipActivity {
							t.Fatalf("unexpected repeated activity %s", c.skipActivity)
						}
						if len(y.RuntimeEvent.Arguments) > 0 && y.RuntimeEvent.Arguments[0].Value != nil && c.cancelAt != "" && *y.RuntimeEvent.Arguments[0].Value == c.cancelAt {
							advance(scriptruntime.Cancel())
							if len(repo.completed) != 0 || !repo.cancelled {
								t.Fatal("cancellation saved event")
							}
							return
						}
						if y.Line != nil {
							for _, tag := range y.Line.Metadata {
								if slices.Contains([]string{"voice:E1005B003", "voice:E1005B004", "voice:E1005B005", "voice:E1005B006"}, tag) {
									grappleSpeech = append(grappleSpeech, tag)
								}
							}
						}
						if y.Challenge != nil {
							if next >= len(c.inputs) {
								t.Fatalf("unexpected challenge %s", y.Challenge.ID)
							}
							token := y.Challenge.Token
							advance(scriptruntime.Input{Type: "challengeReady", ChallengeToken: token})
							outcome := "success"
							if c.inputs[next] == y.Challenge.ID[strings.LastIndexByte(y.Challenge.ID, '.')+1:]+":failure" {
								outcome = "failure"
							}
							if c.inputs[next] != y.Challenge.ID[strings.LastIndexByte(y.Challenge.ID, '.')+1:]+":"+outcome {
								t.Fatalf("wrong challenge order: %s vs %s", y.Challenge.ID, c.inputs[next])
							}
							next++
							advance(scriptruntime.Input{Type: "challengeResult", ChallengeToken: token, ChallengeOutcome: outcome})
							continue
						}
						if y.RuntimeEvent.Type == "options" {
							advance(scriptruntime.Select(y.Options[c.choice].ID))
							continue
						}
						advance(scriptruntime.Continue())
					}
					attempts := 0
					for _, input := range c.inputs {
						if strings.HasPrefix(input, "grapple:") {
							attempts++
						}
					}
					if len(grappleSpeech) != 2*attempts {
						t.Fatalf("grapple voices %v, attempts %d", grappleSpeech, attempts)
					}
					for i, tag := range grappleSpeech {
						start := i / 4 * 4
						if slices.Contains(grappleSpeech[start:i], tag) || (start > 0 && i-start < 2 && tag == grappleSpeech[start-1]) {
							t.Fatalf("native grapple reselection: %v", grappleSpeech)
						}
					}
					var got []string
					for _, e := range repo.completed {
						got = append(got, e.Name+"/"+*e.Arguments[0].Value)
					}
					if c.cancelAt != "" || next != len(c.inputs) || !slices.Equal(got, c.effects) {
						t.Fatalf("settlement %v; expected %v", got, c.effects)
					}
				})
			}
		})
	}
}
